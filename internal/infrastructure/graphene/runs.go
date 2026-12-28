package graphene

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"connectrpc.com/connect"
	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

// Pipeline ids of the product pipelines (one image, four binaries).
const (
	// PipelinePackRun is the package interpreter (design §11).
	PipelinePackRun        = "stroppy-pack-run"
	PipelineProviderVerify = "stroppy-provider-verify"
	PipelineQuotas         = "stroppy-quotas"
	PipelineProviderConfig = "stroppy-provider-config"
)

// StartRun starts a run of a pipeline in the namespace of ctx.
func (c *Client) StartRun(ctx context.Context, runID, pipeline string, params any, labels map[string]string) error {
	return c.startRun(ctx, runID, pipeline, "", params, labels)
}

// StartPackRun uses the pinned interpreter image, never the active image.
func (c *Client) StartPackRun(ctx context.Context, runID, image string, params any, labels map[string]string) error {
	return c.startRun(ctx, runID, PipelinePackRun, image, params, labels)
}

func (c *Client) startRun(ctx context.Context, runID, pipeline, image string, params any,
	labels map[string]string,
) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	_, err = c.Runs.StartRun(ctx, connect.NewRequest(&managementv1.StartRunRequest{
		RunId: runID, Pipeline: pipeline, Image: image, Params: raw, Labels: labels,
	}))
	if err != nil {
		if code := connect.CodeOf(err); code == connect.CodeInvalidArgument {
			err = errors.Join(run.ErrStartRejected, err)
		} else if code == connect.CodeAlreadyExists {
			err = errors.Join(run.ErrStartConflict, err)
		}
		return fmt.Errorf("graphene: start %s/%s: %w", pipeline, runID, err)
	}
	return nil
}

// PackPipelineImage reads the content-addressed image of the published interpreter.
func (c *Client) PackPipelineImage(ctx context.Context) (string, error) {
	res, err := c.Resources.Get(ctx, connect.NewRequest(&managementv1.GetRequest{Ref: "pipeline/" + PipelinePackRun}))
	if IsNotFound(err) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("graphene: read pack interpreter: %w", err)
	}

	var state struct {
		Image string `json:"image"`
	}
	if err := json.Unmarshal(res.Msg.GetResource().GetState(), &state); err != nil {
		return "", fmt.Errorf("graphene: decode pack interpreter: %w", err)
	}

	return state.Image, nil
}

// errDeleting is a record on its way out: neither there nor gone.
var errDeleting = errors.New("the record is still being deleted")

// HasRunSecret reads only the presence of the name, never its value. The
// record outlives its value: a deleted one is still answered for, and a new
// value written while the old one is being deleted would go with it.
func (c *Client) HasRunSecret(ctx context.Context, name string) (bool, error) {
	res, err := c.Resources.Get(ctx, connect.NewRequest(&managementv1.GetRequest{Ref: "secret/" + name}))
	if IsNotFound(err) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("graphene: check run secret: %w", err)
	}

	switch phase := res.Msg.GetResource().GetPhase(); phase {
	case "deleted":
		return false, nil
	case "deleting":
		return false, fmt.Errorf("graphene: run secret %s: %w", name, errDeleting)
	default:
		return true, nil
	}
}

// RunClose is how a run ended: the result it left and, when it did not
// complete, the failure. A failed run still carries what it collected —
// the pipeline puts the partial result into the failure's details.
func (c *Client) RunClose(ctx context.Context, runID string) (result json.RawMessage, failure string, err error) {
	resp, err := c.Runs.RunResult(ctx, connect.NewRequest(&managementv1.RunResultRequest{RunId: runID}))
	if err != nil {
		return nil, "", fmt.Errorf("graphene: result of %s: %w", runID, err)
	}
	return resp.Msg.GetResult(), resp.Msg.GetError(), nil
}

// RunResult blocks until the run finishes and decodes its result. A run
// that did not complete is an error here: its partial result is RunClose's.
func (c *Client) RunResult(ctx context.Context, runID string, out any) error {
	raw, failure, err := c.RunClose(ctx, runID)
	if err != nil {
		return err
	}
	if failure != "" {
		return fmt.Errorf("graphene: run %s did not complete: %s", runID, failure)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("graphene: result of %s: decode: %w", runID, err)
	}
	return nil
}

// RunOnce starts a run and waits for its result — the probe pipelines.
func (c *Client) RunOnce(ctx context.Context, runID, pipeline string, params, out any, labels map[string]string) error {
	if err := c.StartRun(ctx, runID, pipeline, params, labels); err != nil {
		return err
	}
	return c.RunResult(ctx, runID, out)
}

// RunStatus is the current status string of a run.
func (c *Client) RunStatus(ctx context.Context, runID string) (string, error) {
	resp, err := c.Runs.GetRun(ctx, connect.NewRequest(&managementv1.GetRunRequest{RunId: runID}))
	if err != nil {
		if IsNotFound(err) {
			err = errors.Join(run.ErrRemoteNotFound, err)
		}
		return "", fmt.Errorf("graphene: get %s: %w", runID, err)
	}
	return resp.Msg.GetStatus(), nil
}

// Refused is the first resource the run waits for that the cloud refuses for
// now. The step says it in its note, "<kind>/<name>: <phase>, <refusal>"; a
// resource that is only being created has no refusal there.
func (c *Client) Refused(ctx context.Context, runID string) (run.PendingActivity, bool, error) {
	resp, err := c.Runs.RunStatus(ctx, connect.NewRequest(&managementv1.RunStatusRequest{RunId: runID}))
	if err != nil {
		return run.PendingActivity{}, false, fmt.Errorf("graphene: status of %s: %w", runID, err)
	}

	for _, step := range resp.Msg.GetPending() {
		resource, progress, _ := strings.Cut(step.GetHeartbeatDetail(), ": ")
		if _, refusal, refused := strings.Cut(progress, ", "); refused {
			return run.PendingActivity{
				Activity: path.Base(resource), Attempt: int(step.GetAttempt()), LastFailure: refusal,
			}, true, nil
		}
	}

	return run.PendingActivity{}, false, nil
}

// CancelRun asks for a graceful cancel.
func (c *Client) CancelRun(ctx context.Context, runID string) error {
	_, err := c.Runs.CancelRun(ctx, connect.NewRequest(&managementv1.CancelRunRequest{RunId: runID}))
	if err != nil && !IsNotFound(err) {
		return fmt.Errorf("graphene: cancel %s: %w", runID, err)
	}
	return nil
}

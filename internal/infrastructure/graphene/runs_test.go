package graphene

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"github.com/graphene-ci/graphene/pkg/proto/management/v1/managementv1connect"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

type recoveryRunsAPI struct {
	managementv1connect.RunsAPIClient
	err error
}

func (g recoveryRunsAPI) GetRun(context.Context, *connect.Request[managementv1.GetRunRequest]) (*connect.Response[managementv1.GetRunResponse], error) {
	return nil, g.err
}

func (g recoveryRunsAPI) StartRun(context.Context, *connect.Request[managementv1.StartRunRequest]) (*connect.Response[managementv1.StartRunResponse], error) {
	return nil, g.err
}

func TestRunRecoveryErrorMeaning(t *testing.T) {
	for _, code := range []connect.Code{connect.CodeNotFound, connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeCanceled, connect.CodePermissionDenied, connect.CodeInvalidArgument, connect.CodeAlreadyExists, connect.CodeInternal, connect.CodeUnknown} {
		t.Run(code.String(), func(t *testing.T) {
			c := &Client{Runs: recoveryRunsAPI{err: connect.NewError(code, errors.New("injected"))}}
			_, err := c.RunStatus(context.Background(), "r")
			if errors.Is(err, run.ErrRemoteNotFound) != (code == connect.CodeNotFound) || connect.CodeOf(err) != code {
				t.Fatalf("status lost its meaning: %v", err)
			}
			err = c.StartRun(context.Background(), "r", PipelinePackRun, map[string]any{}, nil)
			rejected, conflict := code == connect.CodeInvalidArgument, code == connect.CodeAlreadyExists
			if errors.Is(err, run.ErrStartRejected) != rejected || errors.Is(err, run.ErrStartConflict) != conflict || connect.CodeOf(err) != code {
				t.Fatalf("submission outcome misclassified: %v", err)
			}
		})
	}
}

type secretResources struct {
	managementv1connect.ResourcesAPIClient
	phase string
	err   error
}

func (r secretResources) Get(context.Context, *connect.Request[managementv1.GetRequest]) (
	*connect.Response[managementv1.GetResponse], error,
) {
	if r.err != nil {
		return nil, r.err
	}

	return connect.NewResponse(&managementv1.GetResponse{Resource: &managementv1.Resource{Phase: r.phase}}), nil
}

// Graphene keeps answering for a deleted record: a run back from the queue
// must not take its forgotten registry token for a live one.
func TestHasRunSecretReadsTheRecordsPhase(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		record secretResources
		has    bool
		fails  bool
	}{
		{name: "live", record: secretResources{phase: "ready"}, has: true},
		{name: "never written", record: secretResources{err: connect.NewError(connect.CodeNotFound, errors.New("no record"))}},
		{name: "deleted", record: secretResources{phase: "deleted"}},
		{name: "being deleted", record: secretResources{phase: "deleting"}, fails: true},
		{name: "unavailable", record: secretResources{err: connect.NewError(connect.CodeUnavailable, errors.New("down"))}, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			has, err := (&Client{Resources: tc.record}).HasRunSecret(t.Context(), "token")
			if has != tc.has || (err != nil) != tc.fails {
				t.Errorf("HasRunSecret = (%v, %v), want (%v, failure %v)", has, err, tc.has, tc.fails)
			}
		})
	}
}

type pendingRunsAPI struct {
	managementv1connect.RunsAPIClient
	notes []string
}

func (g pendingRunsAPI) RunStatus(context.Context, *connect.Request[managementv1.RunStatusRequest]) (
	*connect.Response[managementv1.RunStatusResponse], error,
) {
	out := &managementv1.RunStatusResponse{Status: "running"}
	for _, note := range g.notes {
		out.Pending = append(out.Pending, &managementv1.PendingActivity{ActivityType: "declare", Attempt: 1, HeartbeatDetail: note})
	}

	return connect.NewResponse(out), nil
}

// The refused resource is found among the steps that only wait.
func TestRefusedReadsTheStepsNote(t *testing.T) {
	t.Parallel()

	const kind = "k8s.compute.yandex-cloud.jet.crossplane.io.v1alpha1.Instance/"

	const refusal = "LastAsyncOperation=False (ApplyFailure: rpc error: code = ResourceExhausted, not enough resources in zone)"

	waiting := []string{"", kind + "db-1: creating", "doing something else"}

	_, found, err := (&Client{Runs: pendingRunsAPI{notes: waiting}}).Refused(context.Background(), "r")
	require.NoError(t, err)
	require.False(t, found)

	refused, found, err := (&Client{Runs: pendingRunsAPI{notes: append(waiting, kind+"db-2: creating, "+refusal)}}).Refused(context.Background(), "r")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, run.PendingActivity{Activity: "db-2", Attempt: 1, LastFailure: refusal}, refused)
}

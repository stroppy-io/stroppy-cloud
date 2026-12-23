package api

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/examples"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packlibrary"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func exampleOf(example examples.Example) (oas.Example, error) {
	out := oas.Example{
		ID:   oas.ExampleId(example.ID),
		Use:  oas.ExampleUse(example.Use),
		Test: example.Test,
	}

	if len(example.Inputs) > 0 {
		inputs := make(oas.ExampleInputs, len(example.Inputs))

		for key, value := range example.Inputs {
			raw, err := json.Marshal(value)
			if err != nil {
				return oas.Example{}, errs.Wrap(errs.CodeInternal, "encode the inputs of example "+example.ID, err)
			}

			inputs[key] = raw
		}

		out.Inputs = oas.NewOptExampleInputs(inputs)
	}

	return out, nil
}

// exampleByID finds an example of the gallery.
func exampleByID(id string) (examples.Example, error) {
	example, ok := examples.Get(id)
	if !ok {
		return examples.Example{}, errs.NotFound("example")
	}

	return example, nil
}

// ListExamples — the gallery (public catalog).
func (h *Handler) ListExamples(ctx context.Context, params oas.ListExamplesParams) (*oas.ListExamplesOK, error) {
	if !h.publicConfig(ctx).Examples {
		return nil, errs.NotFound("examples")
	}

	list := examples.List(params.Test.Or(""))
	out := &oas.ListExamplesOK{Data: make([]oas.Example, 0, len(list))}
	for _, e := range list {
		item, err := exampleOf(e)
		if err != nil {
			return nil, err
		}

		out.Data = append(out.Data, item)
	}

	return out, nil
}

// CloneExample — the example saved as a preset of the tenant, under the
// name the client gives: the example's title in its language.
func (h *Handler) CloneExample(ctx context.Context, body *oas.ExampleClone, params oas.CloneExampleParams) (
	*oas.Preset, error,
) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	example, err := exampleByID(params.ExampleId)
	if err != nil {
		return nil, err
	}

	entry, err := h.deps.PackLibrary.WritePreset(ctx, actor, packlibrary.Preset{
		TenantID: tenant.ID, Name: body.Name,
		Definition: packrun.Request{
			Test: example.Test, Inputs: maps.Clone(example.Inputs),
			Binding: spec.Binding{Machines: maps.Clone(example.Machines)},
		},
	})
	if err != nil {
		return nil, err
	}

	out := new(oas.Preset)

	return out, packPageWire(out, presetOf(entry))
}

// QuickRunExample — the example launched as it is; nothing is saved.
func (h *Handler) QuickRunExample(ctx context.Context, body *oas.ExampleRun, params oas.QuickRunExampleParams) (
	*oas.PackRunReceipt, error,
) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	example, err := exampleByID(params.ExampleId)
	if err != nil {
		return nil, err
	}

	request := packrun.Request{
		Test: example.Test, Inputs: maps.Clone(example.Inputs), Binding: spec.Binding{Machines: maps.Clone(example.Machines)},
	}
	if profile, ok := body.ProviderProfileID.Get(); ok {
		request.ProfileID = &profile
	}

	launched, err := h.deps.Runs.LaunchPackWith(ctx, actor, tenant.ID, request,
		run.PackLaunchOptions{}, params.IdempotencyKey.Or(""))
	if err != nil {
		return nil, err
	}

	receipt := packRunReceiptOf(&launched)

	return &receipt, nil
}

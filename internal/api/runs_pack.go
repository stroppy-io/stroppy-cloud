package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func (h *Handler) CreateRun(ctx context.Context, body *oas.PackRunInput, params oas.CreateRunParams) (
	*oas.PackRunReceipt, error,
) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	input, err := packRunRequestOf(body)
	if err != nil {
		return nil, err
	}

	r, err := h.deps.Runs.LaunchPack(ctx, actor, tenant.ID, input, params.IdempotencyKey.Or(""))
	if err != nil {
		return nil, err
	}

	receipt := packRunReceiptOf(&r)

	return &receipt, nil
}

func (h *Handler) ValidateRun(ctx context.Context, body *oas.PackRunInput, p oas.ValidateRunParams) (
	*oas.PackRunValidation, error,
) {
	actor, tenant, err := h.tenantOf(ctx, p.Slug)
	if err != nil {
		return nil, err
	}

	input, err := packRunRequestOf(body)
	if err != nil {
		return nil, err
	}

	v, err := h.deps.Runs.ValidatePack(ctx, actor, tenant.ID, input)
	if err != nil {
		return nil, err
	}

	out := packRunValidationOf(v)

	return &out, nil
}

func packRunRequestOf(body *oas.PackRunInput) (packrun.Request, error) {
	out := packrun.Request{Test: body.Test}
	if profile, ok := body.ProviderProfileID.Get(); ok {
		out.ProfileID = &profile
	}

	if provided, ok := body.Inputs.Get(); ok {
		out.Inputs = make(map[string]any, len(provided))
		for name, raw := range provided {
			var value any

			d := json.NewDecoder(bytes.NewReader(raw))
			d.UseNumber()

			if err := d.Decode(&value); err != nil {
				return packrun.Request{}, fmt.Errorf("decode pack input: %w", err)
			}

			out.Inputs[name] = value
		}
	}

	if binding, ok := body.Bind.Get(); ok {
		if stands, hasStands := binding.Stands.Get(); hasStands {
			out.Binding.Stands = make(map[string]spec.StandBinding, len(stands))
			for role, stand := range stands {
				out.Binding.Stands[role] = spec.StandBinding{
					Stand: stand.Stand, Machines: stand.Machines,
					Select: stand.Select.Or(nil), Reuse: stand.Reuse.Or(false),
				}
			}
		}

		if external, hasExternal := binding.External.Get(); hasExternal {
			out.Binding.External = make(map[string]spec.ExternalBinding, len(external))
			for key, resource := range external {
				out.Binding.External[key] = spec.ExternalBinding{Endpoint: resource.Endpoint, Secret: resource.Secret.Or("")}
			}
		}
	}

	return out, nil
}

func packRunReceiptOf(r *run.Run) oas.PackRunReceipt {
	out := oas.PackRunReceipt{ID: r.ID, ClosureSHA256: r.Snapshot.Pack.ClosureSHA256}
	if r.Snapshot.Pack.InitialQueuePosition > 0 {
		out.QueuePosition.SetTo(r.Snapshot.Pack.InitialQueuePosition)
	}

	return out
}

func packCPUShortfalls(warnings []bind.CPUShortfall) []oas.PackCPUShortfall {
	if len(warnings) == 0 {
		return nil
	}

	out := make([]oas.PackCPUShortfall, 0, len(warnings))
	for _, warning := range warnings {
		out = append(out, oas.PackCPUShortfall{
			Role: warning.Role, Machine: warning.Machine, ActualVcpu: warning.ActualVCPU, NominalVcpu: warning.NominalVCPU,
		})
	}

	return out
}

func packTopologyOf(plan *bind.Plan) oas.PackRunTopology {
	topology := oas.PackRunTopology{
		Roles:    make([]oas.PackRunTopologyRolesItem, 0, len(plan.Roles)),
		Services: plan.Services, Resources: plan.Resources, Links: make([]oas.PackRunTopologyLinksItem, 0, len(plan.Links)),
		Warnings: packCPUShortfalls(plan.Warnings),
	}
	for _, role := range plan.Roles {
		topology.Roles = append(topology.Roles, oas.PackRunTopologyRolesItem{
			Key: role.Key, Size: role.Size,
			Count: role.Count, Created: role.Created,
		})
	}

	for _, link := range plan.Links {
		topology.Links = append(topology.Links, oas.PackRunTopologyLinksItem{From: link.From, To: link.To})
	}

	return topology
}

func packSpecOf(snapshot *run.PackSnapshot) oas.PackRunSpec {
	out := oas.PackRunSpec{
		Inputs: oas.PackRunSpecInputs(snapshot.VisibleInputs), ExternalResources: snapshot.ExternalResources,
	}
	if snapshot.Topology != nil {
		out.Topology.SetTo(packTopologyOf(snapshot.Topology))
	}

	if len(snapshot.Stands) > 0 {
		stands := make(oas.PackRunSpecStands, len(snapshot.Stands))
		for role, binding := range snapshot.Stands {
			item := oas.PackRunSpecStandsItem{
				Stand: binding.Stand, Machines: binding.Machines, Reuse: oas.NewOptBool(binding.Reuse),
			}
			if len(binding.Select) > 0 {
				item.Select.SetTo(oas.PackRunSpecStandsItemSelect(binding.Select))
			}

			stands[role] = item
		}

		out.Stands.SetTo(stands)
	}

	return out
}

func packRunValidationOf(validation run.PackValidation) oas.PackRunValidation {
	plan := &validation.Plan

	out := oas.PackRunValidation{
		Test: validation.Test, ClosureSHA256: validation.ClosureSHA256, Topology: packTopologyOf(plan),
		Quotas: *quotaReportOf(provider.Profile{Quotas: validation.Quotas}),
	}
	if plan.ExpectedMS > 0 {
		out.ExpectedMs.SetTo(plan.ExpectedMS)
	}

	return out
}

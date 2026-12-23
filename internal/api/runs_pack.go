package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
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

	launched, err := h.deps.Runs.LaunchPackWith(ctx, actor, tenant.ID, input,
		run.PackLaunchOptions{Note: body.Note.Or("")}, params.IdempotencyKey.Or(""))
	if err != nil {
		return nil, err
	}

	receipt := packRunReceiptOf(&launched)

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

// RunRoles — the roles the stand of a launch's test asks it to give a
// machine, on its inputs: what the launch form fills.
func (h *Handler) RunRoles(ctx context.Context, body *oas.PackRunInput, p oas.RunRolesParams) (
	*oas.PackRunRoles, error,
) {
	actor, tenant, err := h.tenantOf(ctx, p.Slug)
	if err != nil {
		return nil, err
	}

	input, err := packRunRequestOf(body)
	if err != nil {
		return nil, err
	}

	roles, err := h.deps.Runs.PackRoles(ctx, actor, tenant.ID, input)
	if err != nil {
		return nil, err
	}

	return &oas.PackRunRoles{Roles: packRoleNeeds(roles)}, nil
}

// packRoleNeeds are the roles as the contract shows them.
func packRoleNeeds(roles []bind.RoleNeed) []oas.PackRunRolesRolesItem {
	out := make([]oas.PackRunRolesRolesItem, 0, len(roles))
	for _, role := range roles {
		item := oas.PackRunRolesRolesItem{
			Key: role.Key, Count: role.Count, Generator: role.Generator,
			Disks: make([]oas.PackRunRolesRolesItemDisksItem, 0, len(role.Disks)),
		}

		for _, disk := range role.Disks {
			need := oas.PackRunRolesRolesItemDisksItem{Key: disk.Key}
			if disk.NeedGB > 0 {
				need.NeedGB.SetTo(disk.NeedGB)
			}

			if disk.Class != "" {
				need.Class.SetTo(disk.Class)
			}

			item.Disks = append(item.Disks, need)
		}

		out = append(out, item)
	}

	return out
}

func packRunRequestOf(body *oas.PackRunInput) (packrun.Request, error) {
	out := packrun.Request{Test: body.Test}

	if bound, ok := body.RunTimeout.Get(); ok {
		parsed, err := time.ParseDuration(bound)
		if err != nil {
			return packrun.Request{}, errs.Invalid("run_timeout: " + err.Error()).Because("run_timeout_invalid")
		}

		out.RunTimeout = spec.Duration(parsed)
	}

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
		if machines, hasMachines := binding.Machines.Get(); hasMachines {
			out.Binding.Machines = make(map[string]spec.MachineBinding, len(machines))
			for role, machine := range machines {
				out.Binding.Machines[role] = machineOrderOf(machine)
			}
		}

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

// machineOrderOf is the machine a launch orders for a role, as the
// pipeline reads it.
func machineOrderOf(machine oas.PackMachineOrder) spec.MachineBinding {
	out := spec.MachineBinding{VCPU: machine.Vcpu, RAMGB: machine.RAMGB, Platform: machine.Platform.Or("")}
	if disks, ok := machine.Disks.Get(); ok {
		out.Disks = map[string]float64(disks)
	}

	return out
}

// packMachineOrder is a role's machine as the contract shows it.
func packMachineOrder(machine spec.MachineBinding) oas.PackMachineOrder {
	out := oas.PackMachineOrder{Vcpu: machine.VCPU, RAMGB: machine.RAMGB}
	if machine.Platform != "" {
		out.Platform.SetTo(machine.Platform)
	}

	if len(machine.Disks) > 0 {
		out.Disks.SetTo(oas.PackMachineOrderDisks(machine.Disks))
	}

	return out
}

func packTopologyOf(plan *bind.Plan) oas.PackRunTopology {
	topology := oas.PackRunTopology{
		Roles:      make([]oas.PackRunTopologyRolesItem, 0, len(plan.Roles)),
		Components: make([]oas.PackRunTopologyComponentsItem, 0, len(plan.Components)),
		Resources:  plan.Resources,
		Links:      make([]oas.PackRunTopologyLinksItem, 0, len(plan.Links)),
	}

	for _, role := range plan.Roles {
		topology.Roles = append(topology.Roles, topologyRoleOf(role))
	}

	for _, component := range plan.Components {
		topology.Components = append(topology.Components, oas.PackRunTopologyComponentsItem{
			Key: component.Key, Machines: component.Machines, Image: optString(component.Image), Ports: component.Ports,
			Scrape: optString(component.Scrape), Within: optString(component.Within), Platform: optTrue(component.Platform),
		})
	}

	for _, link := range plan.Links {
		item := oas.PackRunTopologyLinksItem{
			From: link.From, To: link.To,
			Protocol: optString(link.Protocol), Label: optString(link.Label), Local: optTrue(link.Local),
		}
		if link.Port != 0 {
			item.Port.SetTo(link.Port)
		}

		topology.Links = append(topology.Links, item)
	}

	return topology
}

func topologyRoleOf(role bind.RolePlan) oas.PackRunTopologyRolesItem {
	item := oas.PackRunTopologyRolesItem{
		Key: role.Key, Count: role.Count, Created: role.Created, Platform: optString(role.Platform),
		Machines: role.Machines, Load: optTrue(role.Load),
	}
	if role.VCPU > 0 {
		item.Vcpu.SetTo(role.VCPU)
		item.RAMGB.SetTo(role.RAMGB)
	}

	for _, disk := range role.Disks {
		item.Disks = append(item.Disks, oas.PackRunTopologyRolesItemDisksItem{
			Key: disk.Key, GB: disk.GB, Type: optString(disk.Type),
		})
	}

	return item
}

func packSpecOf(snapshot *run.PackSnapshot) oas.PackRunSpec {
	out := oas.PackRunSpec{
		Inputs: oas.PackRunSpecInputs(snapshot.VisibleInputs), ExternalResources: snapshot.ExternalResources,
	}
	if snapshot.Topology != nil {
		out.Topology.SetTo(packTopologyOf(snapshot.Topology))
	}

	if snapshot.PresetID != nil {
		out.PresetID = oas.NewOptUUID(*snapshot.PresetID)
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

	if len(snapshot.RoleMachines) > 0 {
		machines := make(oas.PackRunSpecMachines, len(snapshot.RoleMachines))
		for role, machine := range snapshot.RoleMachines {
			machines[role] = packMachineOrder(machine)
		}

		out.Machines.SetTo(machines)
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

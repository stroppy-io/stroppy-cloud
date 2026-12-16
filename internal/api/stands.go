package api

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/paging"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/stands"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// standPageLimit is how many stands a page lists by default.
const standPageLimit = 50

// ListStands — the tenant's stands.
func (h *Handler) ListStands(ctx context.Context, params oas.ListStandsParams) (*oas.ListStandsOK, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	offset, err := cursorOffset(params.Cursor)
	if err != nil {
		return nil, err
	}

	limit := paging.Of(params.Limit.Or(standPageLimit), paging.Default)

	list, err := h.deps.Stands.List(ctx, actor, tenant.ID)
	if err != nil {
		return nil, err
	}

	if v, ok := params.State.Get(); ok {
		kept := list[:0]
		for i := range list {
			if list[i].State == stands.State(v) {
				kept = append(kept, list[i])
			}
		}

		list = kept
	}

	sortStands(list, params.Sort.Or(oas.ListStandsSortCreatedAt), params.Order.Or(oas.OrderDesc) == oas.OrderAsc)
	list, meta := page(list, offset, limit)

	out := &oas.ListStandsOK{Data: make([]oas.Stand, 0, len(list)), Meta: meta}
	for i := range list {
		out.Data = append(out.Data, standOf(list[i]))
	}

	return out, nil
}

// sortStands orders the listing in place; ascending reverses the default.
func sortStands(list []stands.Stand, by oas.ListStandsSort, asc bool) {
	less := func(a, b stands.Stand) bool { return a.Name < b.Name }

	switch by {
	case oas.ListStandsSortName:
	case oas.ListStandsSortState:
		less = func(a, b stands.Stand) bool { return a.State < b.State }
	case oas.ListStandsSortOrigin:
		less = func(a, b stands.Stand) bool { return a.Origin < b.Origin }
	case oas.ListStandsSortKeepUntil:
		less = func(a, b stands.Stand) bool { return before(a.KeepUntil, b.KeepUntil) }
	default:
		less = func(a, b stands.Stand) bool { return a.CreatedAt.Before(b.CreatedAt) }
	}

	sort.SliceStable(list, func(i, j int) bool {
		if asc {
			return less(list[i], list[j])
		}

		return less(list[j], list[i])
	})
}

// before tells which deadline comes first; none is never.
func before(first, later *time.Time) bool {
	if first == nil {
		return false
	}

	if later == nil {
		return true
	}

	return first.Before(*later)
}

// CreateStand — an empty named stand.
func (h *Handler) CreateStand(
	ctx context.Context, req *oas.StandWrite, params oas.CreateStandParams,
) (*oas.Stand, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	stand, err := h.deps.Stands.Create(ctx, actor, tenant.ID, writeOf(req.Name, req.Labels))
	if err != nil {
		return nil, err
	}

	out := standOf(stand)

	return &out, nil
}

// GetStand — one stand with its machines.
func (h *Handler) GetStand(ctx context.Context, params oas.GetStandParams) (*oas.Stand, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	stand, machines, err := h.deps.Stands.Get(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := standOf(stand)
	out.Machines = machinesOf(machines)

	return &out, nil
}

// PatchStand — rename or relabel.
func (h *Handler) PatchStand(
	ctx context.Context, req *oas.StandPatch, params oas.PatchStandParams,
) (*oas.Stand, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	write := stands.Write{}
	if name, ok := req.Name.Get(); ok {
		write.Name = name
	}

	if labels, ok := req.Labels.Get(); ok {
		write.Labels = labels
	}

	stand, err := h.deps.Stands.Patch(ctx, actor, tenant.ID, params.ID, write)
	if err != nil {
		return nil, err
	}

	out := standOf(stand)

	return &out, nil
}

// DeleteStand — tear down.
func (h *Handler) DeleteStand(ctx context.Context, params oas.DeleteStandParams) error {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return err
	}

	return h.deps.Stands.Delete(ctx, actor, tenant.ID, params.ID)
}

// ReleaseStand — the lease ends; an absent body keeps the dirt.
func (h *Handler) ReleaseStand(
	ctx context.Context, req oas.OptStandRelease, params oas.ReleaseStandParams,
) (*oas.Stand, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	forget := false
	if v, ok := req.Get(); ok {
		forget = v.Forget
	}

	stand, err := h.deps.Stands.Release(ctx, actor, tenant.ID, params.ID, forget)
	if err != nil {
		return nil, err
	}

	out := standOf(stand)

	return &out, nil
}

// AddStandMachines — machines over ssh.
func (h *Handler) AddStandMachines(
	ctx context.Context, req *oas.StandMachines, params oas.AddStandMachinesParams,
) (*oas.StandRun, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	machines := make([]stands.SSHMachine, 0, len(req.Machines))
	for _, m := range req.Machines {
		m := m
		machines = append(machines, spec.SSHMachine{
			Name: m.Name, Address: m.Address, User: m.User, KeySecret: m.KeySecret,
			HostKey: m.HostKey.Or(""), TrustFirstHostKey: m.TrustFirstHostKey.Or(false), DataDir: m.DataDir.Or(""),
		})
	}

	runID, err := h.deps.StandRuns.Enroll(ctx, actor, tenant.ID, params.ID, machines, params.IdempotencyKey.Or(""))
	if err != nil {
		return nil, err
	}

	return &oas.StandRun{RunID: runID}, nil
}

// DeployStand — a test's stand without a run.
func (h *Handler) DeployStand(
	ctx context.Context, req *oas.StandDeploy, params oas.DeployStandParams,
) (*oas.StandRun, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	deploy := stands.Deploy{Test: req.Test, Inputs: inputsOf(req.Inputs)}
	if profile, ok := req.ProfileID.Get(); ok {
		deploy.ProfileID = &profile
	}

	runID, err := h.deps.StandRuns.Deploy(ctx, actor, tenant.ID, params.ID, deploy, params.IdempotencyKey.Or(""))
	if err != nil {
		return nil, err
	}

	return &oas.StandRun{RunID: runID}, nil
}

// inputsOf is the inputs as the run reads them.
func inputsOf(raw oas.OptStandDeployInputs) map[string]any {
	inputs, ok := raw.Get()
	if !ok {
		return nil
	}

	// The wire's map is raw JSON values; the run reads plain values.
	encoded, err := json.Marshal(inputs)
	if err != nil {
		return nil
	}

	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil
	}

	return out
}

// writeOf is a write's labels as the service takes them.
func writeOf(name string, labels oas.OptStandWriteLabels) stands.Write {
	w := stands.Write{Name: name}
	if v, ok := labels.Get(); ok {
		w.Labels = v
	}

	return w
}

// standOf is the wire form of a stand without its machines: only the answer
// about one stand asks Graphene for them (machinesOf).
func standOf(stand stands.Stand) oas.Stand {
	out := oas.Stand{
		ID: stand.ID, Name: stand.Name, Origin: oas.StandOrigin(stand.Origin), State: oas.StandState(stand.State),
		Labels: oas.StandLabels(stand.Labels), CreatedAt: stand.CreatedAt,
	}
	if len(stand.Labels) == 0 {
		out.Labels = oas.StandLabels{}
	}

	out.FromRun = optUUID(stand.FromRun)
	out.LeasedTo = optUUID(stand.LeasedTo)

	out.DirtyBy = optUUID(stand.DirtyBy)
	if stand.KeepUntil != nil {
		out.KeepUntil = oas.NewOptDateTime(*stand.KeepUntil)
	}

	return out
}

// machinesOf is a stand's machines on the wire; an empty stand is an empty
// list, never an absent one.
func machinesOf(machines []stands.Machine) []oas.StandMachine {
	out := make([]oas.StandMachine, 0, len(machines))
	for _, kept := range machines {
		machine := oas.StandMachine{
			Name: kept.Name, Labels: oas.StandMachineLabels(kept.Labels), Agent: kept.Agent,
			Services: []oas.StandService{},
		}
		if len(kept.Labels) == 0 {
			machine.Labels = oas.StandMachineLabels{}
		}

		if kept.IP != "" {
			machine.IP = oas.NewOptString(kept.IP)
		}

		if kept.DataDir != "" {
			machine.DataDir = oas.NewOptString(kept.DataDir)
		}

		if kept.Facts != nil {
			machine.Facts = oas.NewOptPackMachineFacts(factsOf(kept.Facts))
		}

		if kept.Calib != nil {
			machine.Calib = oas.NewOptPackCalib(calibOf(kept.Calib))
		}

		for _, service := range kept.Services {
			machine.Services = append(machine.Services, oas.StandService{
				Name: service.Name, Key: service.Key, Image: service.Image, Ports: service.Ports,
			})
		}

		out = append(out, machine)
	}

	return out
}

// factsOf is the identity on the wire.
func factsOf(f *spec.MachineFacts) oas.PackMachineFacts {
	return oas.PackMachineFacts{
		Model: f.Model, Vendor: f.Vendor, Sockets: f.Sockets, CoresPerSocket: f.CoresPerSocket,
		ThreadsPerCore: f.ThreadsPerCore, NumaNodes: f.NUMANodes, Vcpu: f.VCPU, RAMGB: f.RAMGB,
		Kernel: f.Kernel, SystemVendor: f.SystemVendor, Virtualized: f.Virtualized,
	}
}

// calibOf is the calibration on the wire.
func calibOf(calib *spec.Calib) oas.PackCalib {
	out := oas.PackCalib{
		Version: calib.Version, CPUSt: calib.CPUST, CPUMt: calib.CPUMT, MemGbps: calib.MemGBps,
		DiskIops: calib.DiskIOPS, DiskMbps: calib.DiskMBps,
		Steal: calib.StealPct, Index: calib.Index, MeasuredAt: calib.MeasuredAt,
	}
	if calib.EffectiveClass != "" {
		out.EffectiveClass = oas.NewOptString(calib.EffectiveClass)
	}

	if calib.Cached {
		out.Cached = oas.NewOptBool(true)
	}

	return out
}

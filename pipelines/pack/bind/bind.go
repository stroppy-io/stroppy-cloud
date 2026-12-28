// Package bind binds a test's stand to machines (design §8): every role to
// as many machines as it counts on the inputs, and the st record the code
// reads. A package names no machine: the launch gives every role either the
// machine to create (vCPU, RAM, platform, disk sizes) or a stand's machines,
// which are what their facts say.
package bind

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Errors of a binding.
var (
	// ErrStandNotBound is a role the binding tied to an existing stand: the
	// platform cannot honor it until stands are leased (1.6).
	ErrStandNotBound = errors.New("an existing stand")
	// ErrTooManyMachines is a stand past the run's machine cap.
	ErrTooManyMachines = errors.New("too many machines")
	// ErrMachine is a role whose machine the launch did not give rightly.
	ErrMachine = errors.New("a role's machine")
)

// Profile is the launch profile the stand and st read as env.
type Profile struct {
	RunID       string
	Provider    string
	Name        string
	Region      string
	DiskClasses map[string]string
}

// Machine is one bound machine: what to create and its value in the st
// record (the ip fills in once the machine runs).
type Machine struct {
	Role  *abi.Role
	Index int
	Name  string
	// CPU and RAMGB are the machine the launch orders, or a brought
	// machine's facts (zero: unknown).
	CPU   int
	RAMGB float64
	// Platform is the provider's family the launch asked for; empty: the
	// provider's default.
	Platform string
	Disks    map[string]float64
	// Ordered are the disk sizes the launch itself names: they are created
	// as named, and only a disk it leaves out is grown to the machine's ceiling.
	Ordered map[string]float64
	// Value is the machine as the code sees it in st.
	Value *decl.Machine
	// Brought is the stand's record this machine runs on (nil: created).
	Brought *spec.BroughtMachine
	// Reuse is the role's: its services attach to what the stand keeps.
	Reuse bool
}

// Bound is the stand bound to machines.
type Bound struct {
	Stand  *abi.Stand
	Inputs starlark.Value
	Env    starlark.Value
	// St is the record the code reads: st.<role>, st.<service>, st.env.
	St starlark.Value
	// Roles are the machines by role key, in declaration order; All every
	// machine in that order.
	Roles map[string][]*Machine
	All   []*Machine
	// External is what the binding gives instead of creating.
	External map[string]spec.ExternalBinding
	// Reuse are the services the run attaches to instead of starting.
	Reuse []Reuse
	// Refusals are the platform's, found while binding: a disk the launch
	// sized below what the workload takes.
	Refusals []spec.Refusal
}

// ErrSpecMismatch is a reuse whose service differs from what the stand
// keeps (design §9): the image or the ports.
var ErrSpecMismatch = errors.New("spec_mismatch")

// Reuse is a service the run attaches to instead of starting: the stand
// keeps one of the same key, image and ports on the machine.
type Reuse struct {
	Service *abi.Service
	Name    string
	Machine string
}

// Bind evaluates stand(i, env) and binds every role to machines: created
// ones, or the machines of a stand the binding names — by name, or the
// first count whose labels match; one stand machine may serve several
// roles. A binding to a stand the run did not bring, or to a machine the
// stand does not have, is refused here; so is a stand over the machine
// cap, and a reuse whose services differ from the stand's. Every role not
// bound to a stand takes the machine the launch orders for it.
func Bind(
	thread *starlark.Thread, test *abi.Test, inputs starlark.Value, profile Profile,
	stands map[string]spec.BroughtStand, binding spec.Binding, maxMachines int,
) (*Bound, error) {
	given := RoleMachines(binding, stands)

	env, err := decl.Env(profile.Provider, profile.Name, profile.Region, profile.RunID, profile.DiskClasses,
		func(role string) decl.RoleMachine { return given[role] })
	if err != nil {
		return nil, err
	}

	decls, err := starlark.Call(thread, test.Stand, starlark.Tuple{inputs, env}, nil)
	if err != nil {
		return nil, fmt.Errorf("stand: %w", err)
	}

	stand, err := decl.StandOf(decls)
	if err != nil {
		return nil, err
	}

	bound := &Bound{
		Stand: stand, Inputs: inputs, Env: env,
		Roles: map[string][]*Machine{}, External: binding.External,
	}

	if err := bindRoles(thread, bound, profile.Provider, binding, stands); err != nil {
		return nil, err
	}

	if err := reuse(bound); err != nil {
		return nil, fmt.Errorf("stand: %w", err)
	}

	if len(bound.All) > maxMachines {
		return nil, refused(spec.BindTooManyMachines,
			map[string]string{paramCount: strconv.Itoa(len(bound.All)), paramMax: strconv.Itoa(maxMachines)},
			fmt.Errorf("%w: %d over %d", ErrTooManyMachines, len(bound.All), maxMachines))
	}

	if err := checkStandMounts(stand, bound); err != nil {
		return nil, fmt.Errorf("stand: %w", err)
	}

	if err := checkPorts(bound); err != nil {
		return nil, fmt.Errorf("stand: %w", err)
	}

	for _, job := range stand.Jobs {
		if err := checkMounts(bound, "job", job.Key, job.On, job.Mounts); err != nil {
			return nil, fmt.Errorf("stand: %w", err)
		}
	}

	bound.RefreshStand()

	return bound, nil
}

// bindRoles binds every role of the stand: to the stand's machines its
// binding names, else to the machine the launch orders.
func bindRoles(
	thread *starlark.Thread, bound *Bound, cloud string, binding spec.Binding, stands map[string]spec.BroughtStand,
) error {
	for _, role := range bound.Stand.Roles {
		bindingOf := binding.Stands[role.Key]

		brought, err := bring(bindingOf, stands, role, thread, bound.Inputs)
		if err != nil {
			return fmt.Errorf("stand: role %q: %w", role.Key, err)
		}

		count := len(brought)
		if count == 0 {
			if count, err = decl.RoleCount(thread, role, bound.Inputs); err != nil {
				return fmt.Errorf("stand: role %q: %w", role.Key, err)
			}

			// A role counted to no machines (no replicas) orders nothing.
			if count == 0 {
				bound.Roles[role.Key] = nil

				continue
			}
		}

		ordered, err := machineOf(cloud, binding, role.Key)
		if err != nil {
			return fmt.Errorf("stand: %w", err)
		}

		machines, refusals, err := bindRole(thread, role, bound.Inputs, count, ordered, brought, bindingOf.Reuse)
		if err != nil {
			return fmt.Errorf("stand: %w", err)
		}

		bound.Refusals = append(bound.Refusals, refusals...)
		bound.Roles[role.Key] = machines
		bound.All = append(bound.All, machines...)
	}

	return nil
}

// bring is what a role's binding takes from a stand: the machines it names,
// or the first count whose labels match; nothing for an unbound role.
func bring(
	binding spec.StandBinding, stands map[string]spec.BroughtStand, role *abi.Role,
	thread *starlark.Thread, inputs starlark.Value,
) ([]spec.BroughtMachine, error) {
	if binding.Stand == "" {
		return nil, nil
	}

	stand, found := stands[binding.Stand]
	if !found {
		return nil, refused(spec.BindStandNotBrought, map[string]string{paramStand: binding.Stand},
			fmt.Errorf("%w: stand %q is not one the run brings", ErrStandNotBound, binding.Stand))
	}

	if len(binding.Machines) == 0 && len(binding.Select) == 0 {
		return nil, refused(spec.BindStandUnnamed, map[string]string{paramStand: binding.Stand},
			fmt.Errorf("%w: stand %q: name machines or labels", ErrStandNotBound, binding.Stand))
	}

	count, err := decl.RoleCount(thread, role, inputs)
	if err != nil {
		return nil, err
	}

	if len(binding.Machines) > 0 {
		if len(binding.Machines) != count {
			return nil, refused(spec.BindStandCount,
				map[string]string{
					paramStand: binding.Stand, paramNamed: strconv.Itoa(len(binding.Machines)), paramCount: strconv.Itoa(count),
				},
				fmt.Errorf("%w: stand %q: %d machines named, the role counts %d",
					ErrStandNotBound, binding.Stand, len(binding.Machines), count))
		}

		machines := make([]spec.BroughtMachine, 0, count)

		for _, name := range binding.Machines {
			machine, onStand := stand.Machine(name)
			if !onStand {
				return nil, refused(spec.BindStandMachine,
					map[string]string{paramStand: binding.Stand, paramMachine: name},
					fmt.Errorf("%w: machine %q is not on stand %q", ErrStandNotBound, name, binding.Stand))
			}

			machines = append(machines, machine)
		}

		return machines, nil
	}

	matching := make([]spec.BroughtMachine, 0, len(stand.Machines))
	for _, machine := range stand.Machines {
		if labelsMatch(machine.Labels, binding.Select) {
			matching = append(matching, machine)
		}
	}

	slices.SortFunc(matching, func(a, b spec.BroughtMachine) int { return strings.Compare(a.Name, b.Name) })

	if len(matching) < count {
		return nil, refused(spec.BindStandLabels,
			map[string]string{
				paramStand: binding.Stand, paramFound: strconv.Itoa(len(matching)), paramCount: strconv.Itoa(count),
			},
			fmt.Errorf("%w: stand %q has %d machines matching %v, the role counts %d",
				ErrStandNotBound, binding.Stand, len(matching), binding.Select, count))
	}

	return matching[:count], nil
}

// labelsMatch tells a machine's labels carry every label of a selector.
func labelsMatch(labels, wanted map[string]string) bool {
	for key, value := range wanted {
		if labels[key] != value {
			return false
		}
	}

	return true
}

// reuse compares the services declared on brought machines of roles with
// reuse with what the stand keeps there: the same key, image and ports
// attach; a difference is the spec_mismatch refusal; a service the stand
// does not keep is started as usual.
func reuse(bound *Bound) error {
	for _, service := range bound.Stand.Services {
		for _, machine := range resolve(service.On, bound) {
			if machine.Brought == nil || !machine.Reuse {
				continue
			}

			kept, found := keeps(machine.Brought, service.Key)
			if !found {
				continue
			}

			if kept.Image != service.Image || !slices.Equal(sorted(kept.Ports), sorted(service.Ports)) {
				return fmt.Errorf("%w: service %q on %s: the stand keeps %q %v, the package declares %q %v",
					ErrSpecMismatch, service.Key, machine.Name, kept.Image, kept.Ports, service.Image, service.Ports)
			}

			bound.Reuse = append(bound.Reuse, Reuse{Service: service, Name: kept.Name, Machine: machine.Name})
		}
	}

	return nil
}

// keeps is the service of a key a machine of the stand keeps.
func keeps(machine *spec.BroughtMachine, key string) (spec.BroughtService, bool) {
	for _, service := range machine.Services {
		if service.Key == key {
			return service, true
		}
	}

	return spec.BroughtService{}, false
}

func sorted(ports []int) []int {
	out := slices.Clone(ports)
	slices.Sort(out)

	return out
}

// resolve is what a selector addresses: every machine, a role's, the first
// one, the rest, or one by index.
func resolve(selector *abi.Selector, bound *Bound) []*Machine {
	machines := bound.All
	if selector != nil && selector.Role != nil {
		machines = bound.Roles[selector.Role.Key]
	}

	return decl.Select(machines, selector)
}

// RefreshStand rebuilds the Starlark record after the provider has filled
// machine addresses. The role and service views contain Starlark strings,
// not live pointers into the provider's machine records.
func (bound *Bound) RefreshStand() {
	byRole := make(map[string][]starlark.Value, len(bound.Roles))
	all := make([]starlark.Value, 0, len(bound.All))

	for _, m := range bound.All {
		v := decl.MachineValue(m.Value, m.Role, m.Role.Disks)
		byRole[m.Role.Key] = append(byRole[m.Role.Key], v)
		all = append(all, v)
	}

	bound.St = builtins.NewObject(
		abi.TSt, "", decl.StandFields(bound.Stand, byRole, all, bound.Env), nil, bound, abi.Position{},
	)
}

// RoleMachines are the machines the launch gives its roles, as the stand
// reads them in env.machine: the one it orders, or the least of the stand's
// machines it binds (by name, or every machine its labels match); zero
// where a fact is unknown.
func RoleMachines(binding spec.Binding, stands map[string]spec.BroughtStand) map[string]decl.RoleMachine {
	out := make(map[string]decl.RoleMachine, len(binding.Machines)+len(binding.Stands))
	for role, machine := range binding.Machines {
		out[role] = decl.RoleMachine{VCPU: machine.VCPU, RAMGB: machine.RAMGB}
	}

	for role, standBinding := range binding.Stands {
		stand := stands[standBinding.Stand]

		var picked []spec.BroughtMachine

		for _, machine := range stand.Machines {
			named := slices.Contains(standBinding.Machines, machine.Name)
			if named || (len(standBinding.Machines) == 0 && labelsMatch(machine.Labels, standBinding.Select)) {
				picked = append(picked, machine)
			}
		}

		out[role] = leastFacts(picked)
	}

	return out
}

// leastFacts is the least vCPU and RAM of the machines; zero when one has
// no facts or there are none.
func leastFacts(machines []spec.BroughtMachine) decl.RoleMachine {
	var least decl.RoleMachine

	for i, machine := range machines {
		if machine.Facts == nil {
			return decl.RoleMachine{}
		}

		if i == 0 || machine.Facts.VCPU < least.VCPU {
			least.VCPU = machine.Facts.VCPU
		}

		if i == 0 || machine.Facts.RAMGB < least.RAMGB {
			least.RAMGB = machine.Facts.RAMGB
		}
	}

	return least
}

// machineOf is the machine the launch orders for a role it does not bind to
// a stand: refused when it gives none or one with no vCPU or RAM, and when
// it gives one beside a stand's machines or of a vCPU count the cloud does
// not make. None (zero) for a stand's role.
func machineOf(cloud string, binding spec.Binding, role string) (spec.MachineBinding, error) {
	machine, given := binding.Machines[role]
	_, onStand := binding.Stands[role]
	params := map[string]string{paramRole: role}

	switch {
	case onStand && given:
		return spec.MachineBinding{}, refused(spec.BindMachineAndStand, params,
			fmt.Errorf("%w: role %q: a machine and a stand", ErrMachine, role))
	case onStand:
		return spec.MachineBinding{}, nil
	case !given:
		return spec.MachineBinding{}, refused(spec.BindMachineNotGiven, params,
			fmt.Errorf("%w: role %q: the launch gives no machine", ErrMachine, role))
	case machine.VCPU <= 0 || machine.RAMGB <= 0:
		return spec.MachineBinding{}, refused(spec.BindMachineInvalid, params,
			fmt.Errorf("%w: role %q: %d vCPU, %g GB", ErrMachine, role, machine.VCPU, machine.RAMGB))
	}

	return machine, vcpuRefused(cloud, role, machine)
}

// vcpuRefused refuses a machine of a vCPU count its family does not come in:
// the cloud would refuse to create it and the run would wait for it in vain.
func vcpuRefused(cloud, role string, machine spec.MachineBinding) error {
	made := provider.Builtin()[cloud]
	family := cmp.Or(machine.Platform, made.Platform)

	counts, known := made.VCPUs[family]
	if !known || slices.Contains(counts, machine.VCPU) {
		return nil
	}

	allowed := strings.Trim(strings.ReplaceAll(fmt.Sprint(counts), " ", ", "), "[]")

	return refused(spec.BindMachineVCPU, map[string]string{
		paramRole: role, paramFamily: family, paramVCPU: strconv.Itoa(machine.VCPU), paramAllowed: allowed,
	}, fmt.Errorf("%w: role %q: %s has no machine of %d vCPU, only %s", ErrMachine, role, family, machine.VCPU, allowed))
}

// bindRole is a role's count machines — as many as it counts on the inputs, each
// the machine the launch orders with its disks' sizes — and their st values.
// A bound role (brought machines) runs on the stand's machines instead, each
// what its facts say. A disk the launch sizes below what the workload takes
// is the platform's refusal; a disk with no need takes only the launch's size.
func bindRole(
	thread *starlark.Thread, role *abi.Role, inputs starlark.Value, count int, ordered spec.MachineBinding,
	brought []spec.BroughtMachine, reuse bool,
) ([]*Machine, []spec.Refusal, error) {
	disks, refusals, err := roleDisks(thread, role, inputs, ordered, len(brought) > 0)
	if err != nil {
		return nil, nil, err
	}

	machines := make([]*Machine, 0, count)

	for index := 1; index <= count; index++ {
		bound := &Machine{Role: role, Index: index, Name: fmt.Sprintf("%s-%d", role.Key, index), Reuse: reuse}

		if len(brought) == 0 {
			bound.CPU, bound.RAMGB, bound.Platform = ordered.VCPU, ordered.RAMGB, ordered.Platform
			bound.Disks, bound.Ordered = maps.Clone(disks), ordered.Disks
		} else {
			stand := &brought[index-1]
			bound.Name, bound.Brought, bound.Disks = stand.Name, stand, maps.Clone(disks)

			if stand.Facts != nil {
				bound.CPU, bound.RAMGB = stand.Facts.VCPU, stand.Facts.RAMGB
			}
		}

		bound.Value = &decl.Machine{Name: bound.Name, CPU: bound.CPU, RAMGB: bound.RAMGB, DiskGB: bound.Disks}
		if bound.Brought != nil {
			bound.Value.IP = bound.Brought.IP
		}

		machines = append(machines, bound)
	}

	return machines, refusals, nil
}

// roleDisks is the size of every disk of a role: on a created machine the
// launch's size, else the workload's need; on a brought machine, which has
// no disk of the platform, the need, where it keeps its data under data_dir.
func roleDisks(
	thread *starlark.Thread, role *abi.Role, inputs starlark.Value, ordered spec.MachineBinding, brought bool,
) (map[string]float64, []spec.Refusal, error) {
	if brought {
		disks, err := decl.DiskNeeds(thread, role, inputs)

		return disks, nil, err
	}

	disks, refusals, err := decl.DiskSizes(thread, role, inputs, ordered.Disks)
	if errors.Is(err, decl.ErrDiskNotSized) {
		params := map[string]string{paramRole: role.Key, paramDisk: decl.UnsizedDisk(err)}

		return nil, nil, refused(spec.BindDiskNotSized, params, err)
	}

	return disks, refusals, err
}

// ErrMount is a mount the stand cannot give: the disk is not the role's, or
// a machine of the role was brought without a data directory from its owner.
var ErrMount = errors.New("mount refused")

// checkMounts refuses a service's or a job's mounts before anything is
// created: each names a disk of the role it runs on, and every brought
// machine of that role has a data directory its owner gave the platform —
// the platform owns the host side of a mount, and on a brought machine
// that directory is the only place it may keep it.
func checkMounts(bound *Bound, what, key string, selector *abi.Selector, mounts map[string]string) error {
	if len(mounts) == 0 || selector == nil || selector.Role == nil {
		return nil
	}

	disks := map[string]bool{}
	for _, disk := range selector.Role.Disks {
		disks[disk.Key] = true
	}

	for _, target := range slices.Sorted(maps.Keys(mounts)) {
		diskKey, _, _ := strings.Cut(mounts[target], "/")
		if !disks[diskKey] {
			return fmt.Errorf("%w: %s %q mounts %q: role %q has no disk %q",
				ErrMount, what, key, target, selector.Role.Key, diskKey)
		}
	}

	for _, machine := range bound.Roles[selector.Role.Key] {
		if machine.Brought != nil && machine.Brought.DataDir == "" {
			return fmt.Errorf("%w: %s %q mounts a disk and machine %q of role %q was brought without a data directory",
				ErrMount, what, key, machine.Name, selector.Role.Key)
		}
	}

	return nil
}

// ErrMountOverlap is two mounts of one role where one lies under the other:
// a container writing the upper directory could redirect the lower one's
// path. Mounts are leaves; the same leaf may be shared.
var ErrMountOverlap = errors.New("mounts overlap")

// checkStandMounts refuses what the stand's mounts cannot be given: a disk
// that is not the role's, a mount on a brought machine, mounts that nest.
func checkStandMounts(stand *abi.Stand, bound *Bound) error {
	if err := checkMountOverlap(stand, bound); err != nil {
		return err
	}

	for _, svc := range stand.Services {
		if err := checkMounts(bound, "service", svc.Key, svc.On, svc.Mounts); err != nil {
			return err
		}
	}

	for _, job := range stand.Jobs {
		if err := checkMounts(bound, "job", job.Key, job.On, job.Mounts); err != nil {
			return err
		}
	}

	return nil
}

// checkMountOverlap refuses mounts of one role that nest — among the
// services and jobs of the stand, and against the mounts of the services a
// stand keeps, whose containers still write there.
func checkMountOverlap(stand *abi.Stand, bound *Bound) error {
	for role, sources := range mountSources(stand, bound) {
		keys := slices.Sorted(maps.Keys(sources))
		for i, a := range keys {
			for _, b := range keys[i+1:] {
				if strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") {
					return fmt.Errorf("%w: role %q: %q and %q", ErrMountOverlap, role, a, b)
				}
			}
		}
	}

	return nil
}

// mountSources is every mount source by role: the stand's services and
// jobs, and the services a brought machine keeps.
func mountSources(stand *abi.Stand, bound *Bound) map[string]map[string]bool {
	byRole := map[string]map[string]bool{}

	note := func(role, source string) {
		if byRole[role] == nil {
			byRole[role] = map[string]bool{}
		}

		byRole[role][source] = true
	}

	for _, svc := range stand.Services {
		if svc.On != nil && svc.On.Role != nil {
			for _, source := range svc.Mounts {
				note(svc.On.Role.Key, source)
			}
		}
	}

	for _, job := range stand.Jobs {
		if job.On != nil && job.On.Role != nil {
			for _, source := range job.Mounts {
				note(job.On.Role.Key, source)
			}
		}
	}

	for role, machines := range bound.Roles {
		for _, machine := range machines {
			if machine.Brought == nil {
				continue
			}

			for _, svc := range machine.Brought.Services {
				for _, source := range svc.Mounts {
					note(role, source)
				}
			}
		}
	}

	return byRole
}

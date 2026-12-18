// Package bind binds a test's stand to machines (design §8): every role to
// as many machines as it counts on the inputs, each with the shape its
// nominal class means, and the st record the code reads. The interpreter
// creates what the binding does not give; a role bound to an existing
// stand is refused until stands are leased (1.6).
package bind

import (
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
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Errors of a binding.
var (
	// ErrStandNotBound is a role the binding tied to an existing stand: the
	// platform cannot honor it until stands are leased (1.6).
	ErrStandNotBound = errors.New("an existing stand")
	// ErrTooManyMachines is a stand past the run's machine cap.
	ErrTooManyMachines = errors.New("too many machines")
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
	// Size is the nominal class key; Mem the memory profile.
	Size  string
	CPU   int
	RAMGB float64
	Disks map[string]float64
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
	// Warnings are what the binding noted: a brought machine below its
	// role's class. Reuse the services the run attaches to instead of starting.
	Warnings []CPUShortfall
	Reuse    []Reuse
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
// cap, and a reuse whose services differ from the stand's. A brought
// machine below its role's nominal class is a warning: the run goes on.
func Bind(
	thread *starlark.Thread, test *abi.Test, inputs starlark.Value, profile Profile,
	lineup spec.Lineup, stands map[string]spec.BroughtStand, binding spec.Binding, maxMachines int,
) (*Bound, error) {
	env, err := decl.EnvWithLineup(
		profile.Provider, profile.Name, profile.Region, profile.RunID, profile.DiskClasses, lineup,
	)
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

	for _, role := range stand.Roles {
		bindingOf := binding.Stands[role.Key]

		brought, err := bring(bindingOf, stands, role, thread, inputs)
		if err != nil {
			return nil, fmt.Errorf("stand: role %q: %w", role.Key, err)
		}

		machines, refusals, err := bindRole(thread, role, inputs, lineup, brought, bindingOf.Reuse)
		if err != nil {
			return nil, fmt.Errorf("stand: %w", err)
		}

		bound.Refusals = append(bound.Refusals, refusals...)
		bound.Roles[role.Key] = machines
		bound.All = append(bound.All, machines...)

		for _, machine := range machines {
			bound.Warnings = append(bound.Warnings, belowNominal(role, machine)...)
		}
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

// belowNominal warns of a brought machine with fewer vCPU than its role's
// class: the run goes on (design §8).
func belowNominal(role *abi.Role, machine *Machine) []CPUShortfall {
	if machine.Brought == nil || machine.Brought.Facts == nil ||
		machine.Brought.Facts.VCPU <= 0 || machine.Brought.Facts.VCPU >= machine.CPU {
		return nil
	}

	return []CPUShortfall{{
		Role: role.Key, Machine: machine.Name, ActualVCPU: machine.Brought.Facts.VCPU, NominalVCPU: machine.CPU,
	}}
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

// bindRole is a role's machines — as many as it counts on the inputs, each
// with its class's shape and its disks' sizes — and their st values. A
// bound role runs on the stand's machines instead. A disk sized below what
// the workload takes is the platform's refusal, on the launch's own input.
func bindRole(
	thread *starlark.Thread, role *abi.Role, inputs starlark.Value, lineup spec.Lineup,
	brought []spec.BroughtMachine, reuse bool,
) ([]*Machine, []spec.Refusal, error) {
	cpu, ramGB, err := Shape(role, lineup)
	if err != nil {
		return nil, nil, fmt.Errorf("role %q: %w", role.Key, err)
	}

	count := len(brought)
	if count == 0 {
		if count, err = decl.RoleCount(thread, role, inputs); err != nil {
			return nil, nil, err
		}
	}

	var refusals []spec.Refusal

	machines := make([]*Machine, 0, count)

	for index := 1; index <= count; index++ {
		name := fmt.Sprintf("%s-%d", role.Key, index)
		if len(brought) > 0 {
			name = brought[index-1].Name
		}

		machine := &decl.Machine{
			Name: name, CPU: cpu, RAMGB: ramGB,
			DiskGB: map[string]float64{},
		}

		// A disk's sizes are the same on every machine of the role: its need
		// is refused once.
		if index == 1 {
			refusals = append(refusals, decl.DiskRefusals(thread, role, inputs)...)
		}

		for _, disk := range role.Disks {
			sizeGB, err := decl.DiskGB(thread, disk.GB, inputs)
			if err != nil {
				return nil, nil, fmt.Errorf("role %q: disk %q: %w", role.Key, disk.Key, err)
			}

			machine.DiskGB[disk.Key] = sizeGB
		}

		bound := &Machine{
			Role: role, Index: index, Name: machine.Name, Size: role.Size,
			CPU: cpu, RAMGB: ramGB, Disks: machine.DiskGB, Value: machine, Reuse: reuse,
		}
		if len(brought) > 0 {
			machine.IP = brought[index-1].IP
			bound.Brought = &brought[index-1]
		}

		machines = append(machines, bound)
	}

	return machines, refusals, nil
}

// Shape is a role's machine: vCPU and RAM for its nominal class and memory
// profile on the run's ladder.
func Shape(role *abi.Role, lineup spec.Lineup) (int, float64, error) {
	vcpu, ramGB, err := lineup.Shape(role.Size, role.Mem)
	if err != nil {
		return 0, 0, fmt.Errorf("role %q: %w", role.Key, err)
	}

	return vcpu, ramGB, nil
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

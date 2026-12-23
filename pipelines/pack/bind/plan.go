package bind

import (
	"errors"
	"fmt"
	"math"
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

// Plan is the bounded executor's preview. Machines is demand, not topology:
// it excludes every borrowed machine and is used by the admission queue.
type Plan struct {
	Machines   []spec.Machine   `json:"machines,omitempty"`
	ManagedYDB *spec.ManagedYDB `json:"managed_ydb,omitempty"`
	Roles      []RolePlan       `json:"roles"`
	// Components are what runs on the machines, by the names links use.
	Components []ComponentPlan `json:"components"`
	Resources  []string        `json:"resources"`
	Links      []LinkPlan      `json:"links"`
	ExpectedMS int64           `json:"expected_ms,omitempty"`
	Refusals   []spec.Refusal  `json:"refusals,omitempty"`
	// System is what the test has under test, the main part first.
	System []decl.SystemPart `json:"system,omitempty"`
}

// RolePlan is a role's machines: how many, how many are created, and the
// machine the launch orders for them (zero for a stand's).
type RolePlan struct {
	Key      string  `json:"key"`
	Count    int     `json:"count"`
	Created  int     `json:"created"`
	VCPU     int     `json:"vcpu,omitempty"`
	RAMGB    float64 `json:"ram_gb,omitempty"`
	Platform string  `json:"platform,omitempty"`
	// Machines are the role's machines by name, in order.
	Machines []string   `json:"machines,omitempty"`
	Disks    []DiskPlan `json:"disks,omitempty"`
	// Load marks the role the load comes from.
	Load bool `json:"load,omitempty"`
}

// DiskPlan is a disk ordered for every created machine of a role.
type DiskPlan struct {
	Key string `json:"key"`
	GB  int    `json:"gb"`
	// Type is the provider's name of the disk type.
	Type string `json:"type,omitempty"`
}

// ComponentPlan is a service, a process inside one, or the platform's own
// container, with the machines it runs on.
type ComponentPlan struct {
	Key      string   `json:"key"`
	Machines []string `json:"machines"`
	Image    string   `json:"image,omitempty"`
	Ports    []int    `json:"ports,omitempty"`
	// Scrape is the metrics endpoint the agent reads.
	Scrape string `json:"scrape,omitempty"`
	// Within is the service whose container runs a process.
	Within string `json:"within,omitempty"`
	// Platform marks what the platform puts on every machine.
	Platform bool `json:"platform,omitempty"`
}

type LinkPlan struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Protocol string `json:"protocol,omitempty"`
	Port     int    `json:"port,omitempty"`
	Label    string `json:"label,omitempty"`
	Local    bool   `json:"local,omitempty"`
}

func ProfileOf(input *spec.PackRun) Profile {
	return Profile{
		RunID: input.RunID, Provider: string(input.Provider.Kind), Name: input.Profile,
		Region: input.Machines.Zone, DiskClasses: input.Machines.DiskClasses,
	}
}

const (
	standardDiskClass = "ssd"
	maxDiskGB         = 256 * 1024
)

var (
	errDiskClass = errors.New("unknown disk class")
	errDiskType  = errors.New("unknown Yandex disk type")
	errDiskSize  = errors.New("invalid disk size")
)

// Preview executes the same binding and can_start as the runtime, without
// provisioning or calling the workload.
func Preview(thread *starlark.Thread, test *abi.Test, inputs starlark.Value, input *spec.PackRun) (Plan, error) {
	bound, err := Bind(thread, test, inputs, ProfileOf(input), input.Stands, input.Binding, input.Limits.MaxMachines)
	if err != nil {
		return Plan{}, err
	}

	if err := CheckContainerRequirements(input, bound); err != nil {
		return Plan{}, err
	}

	machines, err := NewMachines(input, bound)
	if err != nil {
		return Plan{}, err
	}

	bound.RefreshStand()

	refusals, err := Refusals(thread, test, bound)
	if err != nil {
		return Plan{}, err
	}

	expected, err := expectedMS(thread, test, inputs)
	if err != nil {
		return Plan{}, err
	}

	managed, err := ManagedYDB(input, bound)
	if err != nil {
		return Plan{}, err
	}

	system, err := decl.SystemOf(thread, test, inputs)
	if err != nil {
		return Plan{}, err
	}

	plan := planOf(bound, machines, refusals, expected)
	plan.System = system
	plan.ManagedYDB = managed

	return plan, nil
}

func planOf(bound *Bound, created []spec.Machine, refusals []spec.Refusal, ms int64) Plan {
	plan := Plan{
		Machines: created, Roles: []RolePlan{}, Components: []ComponentPlan{}, Resources: []string{}, Links: []LinkPlan{},
		Refusals: refusals, ExpectedMS: ms,
	}
	for _, role := range bound.Stand.Roles {
		machines := bound.Roles[role.Key]

		summary := RolePlan{Key: role.Key, Count: len(machines), Load: role.Load}
		for _, machine := range machines {
			summary.Machines = append(summary.Machines, machine.Name)

			if machine.Brought == nil {
				summary.Created++
				summary.VCPU, summary.RAMGB, summary.Platform = machine.CPU, machine.RAMGB, machine.Platform
				summary.Disks = disksOf(created, machine.Name)
			}
		}

		plan.Roles = append(plan.Roles, summary)
	}

	plan.Components = componentsOf(bound)

	for _, resource := range bound.Stand.Resources {
		plan.Resources = append(plan.Resources, resource.Key)
	}

	for _, link := range bound.Stand.Links {
		plan.Links = append(plan.Links, LinkPlan{
			From: link.From.Name(), To: link.To.Name(), Protocol: link.Protocol, Port: link.Port,
			Label: link.Label, Local: link.Local,
		})
	}

	return plan
}

// disksOf are the disks ordered for a machine: the provider's type and the
// size it is allocated by, not the need the role declared.
func disksOf(created []spec.Machine, name string) []DiskPlan {
	index := slices.IndexFunc(created, func(m spec.Machine) bool { return m.Name == name })
	if index < 0 {
		return nil
	}

	out := make([]DiskPlan, 0, len(created[index].Disks))
	for _, disk := range created[index].Disks {
		out = append(out, DiskPlan{Key: disk.Name, GB: disk.GB, Type: disk.Type})
	}

	return out
}

// componentsOf are the stand's services in order, each with the processes
// links tell apart in it, then the exporter the platform puts everywhere.
func componentsOf(bound *Bound) []ComponentPlan {
	out := make([]ComponentPlan, 0, len(bound.Stand.Services)+1)

	for _, svc := range bound.Stand.Services {
		whole := ComponentPlan{
			Key: svc.Key, Machines: namesOf(resolve(svc.On, bound)), Image: svc.Image,
			Ports: slices.Clone(svc.Ports), Scrape: svc.Scrape,
		}
		first := len(out)
		out = append(out, whole)

		for _, process := range processesOf(bound.Stand.Links, svc.Key) {
			part := ComponentPlan{
				Key: process.Key, Machines: whole.Machines, Image: svc.Image, Ports: []int{process.Port}, Within: svc.Key,
			}
			whole.Ports = slices.DeleteFunc(whole.Ports, func(port int) bool { return port == process.Port })

			// The metrics are the process's when it is the one answering there.
			if strings.HasPrefix(svc.Scrape, ":"+strconv.Itoa(process.Port)+"/") {
				part.Scrape, whole.Scrape = svc.Scrape, ""
			}

			out = append(out, part)
		}

		out[first] = whole
	}

	return append(out, ComponentPlan{
		Key: spec.NodeExporterKey, Machines: namesOf(bound.All), Image: spec.NodeExporterImage,
		Ports: []int{spec.NodeExporterPort}, Scrape: "/metrics", Platform: true,
	})
}

func namesOf(machines []*Machine) []string {
	out := make([]string, 0, len(machines))
	for _, machine := range machines {
		out = append(out, machine.Name)
	}

	return out
}

// processesOf are the processes of a service the links name, once each.
func processesOf(links []*abi.Link, service string) []*abi.Process {
	var out []*abi.Process

	for _, link := range links {
		for _, end := range []abi.Named{link.From, link.To} {
			if end.Process == nil || end.Process.Service != service {
				continue
			}

			if !slices.ContainsFunc(out, func(known *abi.Process) bool { return known.Key == end.Process.Key }) {
				out = append(out, end.Process)
			}
		}
	}

	return out
}

func Refusals(thread *starlark.Thread, test *abi.Test, bound *Bound) ([]spec.Refusal, error) {
	// The platform's come first: they were found before any was declared.
	out := append([]spec.Refusal{}, bound.Refusals...)
	if test.CanStart == nil {
		return out, nil
	}

	var refusals []decl.Refusal

	restore := decl.WithRefusals(thread, &refusals)
	defer restore()

	if _, err := starlark.Call(thread, test.CanStart, starlark.Tuple{bound.Inputs, bound.St}, nil); err != nil {
		return nil, fmt.Errorf("can_start: %w", err)
	}

	for _, refusal := range refusals {
		row := spec.Refusal{Key: refusal.Decl.Key, Params: refusal.Params}
		if refusal.Decl.Field != nil {
			row.Field = refusal.Decl.Field.Key
		}

		out = append(out, row)
	}

	return out, nil
}

func expectedMS(thread *starlark.Thread, test *abi.Test, inputs starlark.Value) (int64, error) {
	var totalMS int64

	for _, step := range test.Steps {
		expected := step.Expected
		if expected == nil || builtins.IsNone(expected) {
			continue
		}

		if d, ok := builtins.AsDuration(expected); ok {
			totalMS += d.Milliseconds()

			continue
		}

		got, err := starlark.Call(thread, expected, starlark.Tuple{inputs}, nil)
		if err != nil {
			return 0, fmt.Errorf("step %q expected: %w", step.Key, err)
		}

		if d, ok := builtins.AsDuration(got); ok {
			totalMS += d.Milliseconds()
		}
	}

	return totalMS, nil
}

// NewMachines is the physical demand used by preview and provision. The
// binding retains the logical budgets and any machines the run borrows.
func NewMachines(input *spec.PackRun, bound *Bound) ([]spec.Machine, error) {
	var machines []spec.Machine

	for _, machine := range bound.All {
		if machine.Brought != nil {
			continue
		}

		m, err := machineSpec(input, machine)
		if err != nil {
			return nil, err
		}

		machines = append(machines, m)
	}

	return machines, nil
}

func machineSpec(input *spec.PackRun, machine *Machine) (spec.Machine, error) {
	kinds := make([]string, len(machine.Role.Disks))
	nonreplicated := 0

	for index, disk := range machine.Role.Disks {
		kind, err := diskKind(input, disk.Cls)
		if err != nil {
			return spec.Machine{}, fmt.Errorf("machine %q disk %q: %w", machine.Name, disk.Key, err)
		}

		kinds[index] = kind
		if kind == spec.YandexDiskNonreplicated {
			nonreplicated++
		}
	}

	disks := make([]spec.Disk, 0, len(machine.Role.Disks))
	for index, disk := range machine.Role.Disks {
		floor := 0
		if _, named := machine.Ordered[disk.Key]; !named && kinds[index] == spec.YandexDiskNonreplicated {
			floor = ceilingBlocks(machine.CPU, nonreplicated) * spec.YandexDiskAllocation(kinds[index]).StepGB
		}

		gb, err := diskSize(input, kinds[index], machine.Disks[disk.Key], floor)
		if err != nil {
			return spec.Machine{}, fmt.Errorf("machine %q disk %q: %w", machine.Name, disk.Key, err)
		}

		disks = append(disks, spec.Disk{Name: disk.Key, GB: gb, Type: kinds[index], Mount: disk.Mount, Filesystem: disk.FS})
	}

	zone := input.Machines.Zone
	if machine.Role.ZoneSpread > 1 {
		if input.Provider.Kind != spec.ProviderYandex {
			return spec.Machine{}, fmt.Errorf(
				"role %q: zone spreading requires Yandex: %w", machine.Role.Key, spec.ErrYandexPlacement,
			)
		}

		zones, err := spec.YandexPlacement(input.Provider.Settings, zone, machine.Role.ZoneSpread)
		if err != nil {
			return spec.Machine{}, fmt.Errorf("place role %q: %w", machine.Role.Key, err)
		}

		zone = zones[(machine.Index-1)%len(zones)]
	}

	machine.Value.Zone = zone

	platform := machine.Platform
	if supported, ok := provider.Builtin()[string(input.Provider.Kind)]; ok && platform == "" {
		platform = supported.Platform
	}

	return spec.Machine{
		Name: machine.Name, Role: machine.Role.Key, CPU: machine.CPU, MemoryGB: int(machine.RAMGB),
		Image: input.Machines.Image, Location: zone, InstanceType: platform,
		Disks: disks, Labels: machine.Role.Labels,
	}, nil
}

// diskKind is the provider's disk type of a role's disk class. On YC a
// database disk (class ssd) is nonreplicated unless the installation maps
// the class otherwise: engines are measured on disks of one kind.
func diskKind(input *spec.PackRun, class string) (string, error) {
	kind := input.Machines.DiskType
	if input.Provider.Kind != spec.ProviderYandex {
		if class != "" {
			kind = class
		}

		return kind, nil
	}

	if class != "" {
		mapped, found := input.Machines.DiskClasses[class]
		switch {
		case found:
			kind = mapped
		case class == standardDiskClass:
			kind = spec.YandexDiskNonreplicated
		default:
			return "", fmt.Errorf("%w: %q", errDiskClass, class)
		}
	}

	if spec.YandexDiskAllocation(kind).StepGB == 0 {
		return "", fmt.Errorf("%w: %q", errDiskType, kind)
	}

	return kind, nil
}

// diskSize is the size a disk of the kind is created with: what the role
// asks for, at least `floorGB`, in the provider's allocation steps.
func diskSize(input *spec.PackRun, kind string, requestedGB float64, floorGB int) (int, error) {
	if input.Provider.Kind != spec.ProviderYandex {
		return int(requestedGB), nil
	}

	if !(requestedGB > 0 && requestedGB <= maxDiskGB) {
		return 0, fmt.Errorf("%w: %g GiB, want more than zero and at most %d GiB", errDiskSize, requestedGB, maxDiskGB)
	}

	allocation := spec.YandexDiskAllocation(kind)
	whole := max(allocation.MinGB, floorGB, int(math.Ceil(requestedGB)))

	size := ((whole + allocation.StepGB - 1) / allocation.StepGB) * allocation.StepGB
	if size > maxDiskGB {
		return 0, fmt.Errorf("%w: %g GiB rounds to %d GiB, above %d GiB", errDiskSize, requestedGB, size, maxDiskGB)
	}

	return size, nil
}

// ceilingBlocks is how many allocation blocks each of a machine's `disks`
// nonreplicated disks takes so that together they write at the machine's
// own ceiling: a nonreplicated disk writes per block, the VM per vCPU up to
// its limit. A small test's disk is then no slower than a large one's on
// the same machine class, and engines compare on the machine, not on how
// much data their test loads.
func ceilingBlocks(cpu, disks int) int {
	ceilingMB := min(cpu*spec.YandexVMWriteMBPerVCPU, spec.YandexVMWriteMBMax)
	blocks := (ceilingMB + spec.YandexNonreplicatedBlockWriteMB - 1) / spec.YandexNonreplicatedBlockWriteMB

	return max(1, (blocks+max(1, disks)-1)/max(1, disks))
}

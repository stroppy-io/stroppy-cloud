package decl

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"go.starlark.net/starlark"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// The values a bound stand is made of: machines, the groups of roles,
// services and jobs, the st record and the inputs record. The @testing
// module builds them on fixture machines and the pipeline interpreter on
// real ones; the Starlark side is the same.

// Machine is a bound machine: the payload of a st machine object.
type Machine struct {
	Name     string
	IP       string
	PublicIP string
	Zone     string
	// CPU and RAMGB are what the machine has.
	CPU   int
	RAMGB float64
	// DiskGB is each declared disk's size by key.
	DiskGB map[string]float64
	// Hardware holds what else the machine reports (calibration is 1.5).
	Hardware map[string]starlark.Value
}

// Words that repeat across the stand's pickers, its values and its plain form.
const (
	pickerAll   = "all"
	pickerFirst = "first"
	pickerAt    = "at"
	pickerRest  = "rest"
	fieldName   = "name"
	fieldMount  = "mount"
	fieldCmd    = "cmd"
	fieldArgs   = "args"
	fieldDir    = "dir"
	fieldImage  = "image"
	fieldEnv    = "env"
)

// Errors of the stand values.
var (
	errDiskKey    = errors.New("disk: one key")
	errPortNumber = errors.New("port: one number")
	errFirstEmpty = errors.New("first: no machine")
	errNoDisk     = errors.New("has no disk")
	errWantInt    = errors.New("want int")
)

// MachineOf reads a machine object's machine.
func MachineOf(value starlark.Value) (*Machine, bool) {
	o, found := builtins.AsObject(value, abi.TMachine)
	if !found {
		return nil, false
	}

	machine, found := o.Payload().(*Machine)

	return machine, found
}

// MachineValue builds the Starlark machine: name, ip, public_ip, role,
// hardware, disk(key).
func MachineValue(machine *Machine, role *abi.Role, disks []*abi.DiskDecl) starlark.Value {
	hardware := starlark.StringDict{
		"cpu": starlark.MakeInt(machine.CPU), attrRAMGB: starlark.Float(machine.RAMGB),
		"calib": starlark.NewDict(0),
	}

	var views []starlark.Value

	for _, dict := range disks {
		if gb, found := machine.DiskGB[dict.Key]; found {
			views = append(views, diskView(dict, gb))
		}
	}

	hardware["disks"] = starlark.NewList(views)
	for key, value := range machine.Hardware {
		hardware[key] = value
	}

	fields := starlark.StringDict{
		fieldName: starlark.String(machine.Name), "ip": starlark.String(machine.IP),
		"zone": starlark.String(machine.Zone), "public_ip": starlark.String(machine.PublicIP),
		kindRole: starlark.String(roleKey(role)),
	}
	hwObject := builtins.NewObject(abi.THardware, "", hardware, nil, nil, abi.Position{})
	self := builtins.NewObject(abi.TMachine, "", fields, starlark.StringDict{"hardware": hwObject},
		machine, abi.Position{})
	self.SetAttrs(starlark.StringDict{"disk": machineDisk(machine, disks)})

	return self
}

// machineDisk is machine.disk(key): the view of one of the machine's disks.
func machineDisk(machine *Machine, disks []*abi.DiskDecl) starlark.Value {
	return starlark.NewBuiltin("disk", func(
		_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple,
	) (starlark.Value, error) {
		if len(args) != 1 {
			return nil, errDiskKey
		}

		key, _ := starlark.AsString(args[0])
		for _, dict := range disks {
			if dict.Key == key {
				return diskView(dict, machine.DiskGB[key]), nil
			}
		}

		return nil, fmt.Errorf("machine %s %w %q", machine.Name, errNoDisk, key)
	})
}

func diskView(dict *abi.DiskDecl, gb float64) starlark.Value {
	return builtins.NewObject(abi.TDiskView, "",
		starlark.StringDict{
			"gb": starlark.Float(gb), "cls": starlark.String(dict.Cls),
			fieldMount: starlark.String(dict.Mount),
		},
		nil, nil, abi.Position{})
}

func roleKey(role *abi.Role) string {
	if role == nil {
		return ""
	}

	return role.Key
}

// InputsRecord is the inputs record over the defaults and the overrides.
func InputsRecord(test *abi.Test, overrides map[string]starlark.Value) (starlark.Value, error) {
	def, err := Defaults(test)
	if err != nil {
		return nil, err
	}

	for key, value := range overrides {
		plain, err := builtins.GoValue(value)
		if err != nil {
			return nil, fmt.Errorf("input %q: %w", key, err)
		}

		def[key] = plain
	}

	return validateRecord(test, def)
}

// InputsFrom is the inputs record over the defaults and plain values (the
// launch form's JSON).
func InputsFrom(test *abi.Test, values map[string]any) (starlark.Value, error) {
	def, err := Defaults(test)
	if err != nil {
		return nil, err
	}

	for key, value := range values {
		def[key] = value
	}

	return validateRecord(test, def)
}

// InputValidationError preserves the form's field findings across package loading.
type InputValidationError struct{ Report *schemapb.ValidationResult }

func (v *InputValidationError) Error() string {
	first := v.Report.GetErrors()[0]

	return fmt.Sprintf("inputs: %s at %s", first.GetMessage(), first.GetPath())
}

// validateRecord validates the plain inputs against the schema and makes
// the record.
func validateRecord(test *abi.Test, def map[string]any) (starlark.Value, error) {
	baked, validation, err := Validate(test, def)
	if err != nil {
		return nil, err
	}

	if len(validation.GetErrors()) > 0 {
		return nil, &InputValidationError{Report: validation}
	}

	rec, err := Record(test, baked)
	if err != nil {
		return nil, err
	}

	return builtins.NewObject(abi.TInputs, "", rec, nil, nil, abi.Position{}), nil
}

// StandFields is the st record: a field per role, service and job (all(),
// first(), rest(), count, instances), plus env, machines and links.
func StandFields(
	stand *abi.Stand, byRole map[string][]starlark.Value, machines []starlark.Value, env starlark.Value,
) starlark.StringDict {
	fields := starlark.StringDict{}

	for _, role := range stand.Roles {
		fields[role.Key] = roleValue(role, byRole[role.Key])
	}

	for _, s := range stand.Services {
		fields[s.Key] = groupValue(abi.TService, s.Key, SelectMachines(byRole, s.On), serviceFields(s))
	}

	for _, j := range stand.Jobs {
		fields[j.Key] = groupValue(abi.TJob, j.Key, SelectMachines(byRole, j.On), jobFields(j))
	}

	for _, resource := range stand.Resources {
		fields[resource.Key] = resource.Value
	}

	fields["env"] = env
	fields["machines"] = starlark.NewList(machines)

	links := make([]starlark.Value, 0, len(stand.Links))
	for _, l := range stand.Links {
		links = append(links, builtins.NewObject(abi.TLink, "",
			starlark.StringDict{"from": starlark.String(l.From.Key), "to": starlark.String(l.To.Key)}, nil, l, abi.Position{}))
	}

	fields["links"] = starlark.NewList(links)

	return fields
}

// DiskGB is a disk's size: a number, or a function of the inputs.
func DiskGB(thread *starlark.Thread, value, inputs starlark.Value) (float64, error) {
	if n, found := builtins.Number(value); found {
		return n, nil
	}

	res, err := starlark.Call(thread, value, starlark.Tuple{inputs}, nil)
	if err != nil {
		return 0, fmt.Errorf("disk gb: %w", err)
	}

	n, found := builtins.Number(res)
	if !found {
		return 0, fmt.Errorf("disk gb: got %s, %w", res.Type(), errWantNumber)
	}

	return n, nil
}

// SelectMachines picks the machines a selector addresses.
func SelectMachines(byRole map[string][]starlark.Value, sel *abi.Selector) []starlark.Value {
	return Select(byRole[sel.Role.Key], sel)
}

// Select preserves declaration order. A bare role or all() uses Index -1;
// a fixed index is zero-based and never falls back to the first machine.
func Select[T any](machines []T, sel *abi.Selector) []T {
	switch {
	case sel == nil:
		return machines
	case sel.First:
		return machines[:min(1, len(machines))]
	case sel.Rest:
		return machines[min(1, len(machines)):]
	case sel.Index == -1:
		return machines
	case sel.Index >= 0 && sel.Index < len(machines):
		return machines[sel.Index : sel.Index+1]
	default:
		return nil
	}
}

var errMachineIndex = errors.New("machine index out of range")

func indexedPicker(pick func(*starlark.Thread, int) (starlark.Value, error)) starlark.Value {
	return starlark.NewBuiltin(pickerAt, func(
		thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple,
	) (starlark.Value, error) {
		var index int
		if err := starlark.UnpackArgs(pickerAt, args, kwargs, "index", &index); err != nil {
			return nil, fmt.Errorf("machine index: %w", err)
		}

		if index < 0 {
			return nil, errMachineIndex
		}

		return pick(thread, index)
	})
}

// GroupValue is a bound role, service or job: all(), first(), rest(),
// count, and instances with ip, machine and port(n).
func GroupValue(typ, key string, machines []starlark.Value) starlark.Value {
	return groupValue(typ, key, machines, nil)
}

// roleValue is a role's group with whether it generates the load and its
// machines' least vCPU and RAM: what the launch ordered or a stand's
// machines' facts; None when a machine's is unknown, or the role has none.
func roleValue(role *abi.Role, machines []starlark.Value) starlark.Value {
	var (
		vcpu  starlark.Value = starlark.None
		ramGB starlark.Value = starlark.None
	)

	least := leastOf(machines)
	if least.CPU > 0 {
		vcpu = starlark.MakeInt(least.CPU)
	}

	if least.RAMGB > 0 {
		ramGB = starlark.Float(least.RAMGB)
	}

	return groupValue(abi.TRole, role.Key, machines, starlark.StringDict{
		"generator": starlark.Bool(role.Load), "vcpu": vcpu, attrRAMGB: ramGB,
	})
}

// leastOf is the least vCPU and RAM of the machines; zero when one is unknown.
func leastOf(machines []starlark.Value) Machine {
	var least Machine

	for i, value := range machines {
		machine, found := MachineOf(value)
		if !found {
			return Machine{}
		}

		if i == 0 || machine.CPU < least.CPU {
			least.CPU = machine.CPU
		}

		if i == 0 || machine.RAMGB < least.RAMGB {
			least.RAMGB = machine.RAMGB
		}
	}

	return least
}

// serviceFields are what a service declared, readable on the bound stand.
func serviceFields(svc *abi.Service) starlark.StringDict {
	return starlark.StringDict{
		fieldImage: starlark.String(svc.Image), "ports": intsValue(svc.Ports), fieldCmd: orNone(svc.Cmd),
		"entrypoint": strsValue(svc.Entrypoint), fieldArgs: strsValue(svc.Args), fieldEnv: orNone(svc.Env),
		"files": orNone(svc.Files), "ready": orNone(svc.Ready), "logs": starlark.String(svc.Logs),
		"scrape": starlark.String(svc.Scrape), "restart": starlark.String(svc.Restart), "mounts": strDictValue(svc.Mounts),
		"ulimits": intDictValue(svc.Ulimits), "shm_size_mb": starlark.MakeInt64(svc.ShmSizeMB),
		"security_opt": strsValue(svc.SecurityOpt), "tls": tlsValue(svc.TLS),
	}
}

// jobFields are what a job declared, readable on the bound stand.
func jobFields(j *abi.Job) starlark.StringDict {
	return starlark.StringDict{
		fieldImage: starlark.String(j.Image), fieldCmd: orNone(j.Cmd), "entrypoint": strsValue(j.Entrypoint),
		fieldArgs: strsValue(j.Args), fieldEnv: orNone(j.Env), "files": orNone(j.Files), "mounts": strDictValue(j.Mounts),
		"ulimits":     intDictValue(j.Ulimits),
		"shm_size_mb": starlark.MakeInt64(j.ShmSizeMB), "tls": tlsValue(j.TLS),
	}
}

// tlsValue is a TLS membership as the code reads it, or None.
func tlsValue(member abi.TLS) starlark.Value {
	if member.IsZero() {
		return starlark.None
	}

	return builtins.NewObject(abi.TTLS, "", starlark.StringDict{
		"group": starlark.String(member.Group), fieldDir: starlark.String(member.Dir), "user": starlark.String(member.User),
	}, nil, &member, abi.Position{})
}

func orNone(v starlark.Value) starlark.Value {
	if v == nil {
		return starlark.None
	}

	return v
}

func strsValue(items []string) starlark.Value {
	out := make([]starlark.Value, len(items))
	for i, item := range items {
		out[i] = starlark.String(item)
	}

	return starlark.NewList(out)
}

func intsValue(items []int) starlark.Value {
	out := make([]starlark.Value, len(items))
	for i, item := range items {
		out[i] = starlark.MakeInt(item)
	}

	return starlark.NewList(out)
}

func strDictValue(items map[string]string) starlark.Value {
	out := starlark.NewDict(len(items))
	for _, k := range slices.Sorted(maps.Keys(items)) {
		_ = out.SetKey(starlark.String(k), starlark.String(items[k]))
	}

	return out
}

func intDictValue(items map[string]int64) starlark.Value {
	out := starlark.NewDict(len(items))
	for _, k := range slices.Sorted(maps.Keys(items)) {
		_ = out.SetKey(starlark.String(k), starlark.MakeInt64(items[k]))
	}

	return out
}

func groupValue(typ, key string, machines []starlark.Value, declared starlark.StringDict) starlark.Value {
	isRole := typ == abi.TRole

	instances := make([]starlark.Value, 0, len(machines))
	for _, machine := range machines {
		if isRole {
			instances = append(instances, machine)

			continue
		}

		instances = append(instances, instanceValue(machine))
	}

	fields := starlark.StringDict{"key": starlark.String(key), "count": starlark.MakeInt(len(instances))}
	maps.Copy(fields, declared)
	self := builtins.NewObject(typ, key, fields, nil, nil, abi.Position{})
	all := func(vs []starlark.Value) []starlark.Value { return vs }
	head := func(vs []starlark.Value) []starlark.Value { return vs[:min(1, len(vs))] }
	tail := func(vs []starlark.Value) []starlark.Value { return vs[min(1, len(vs)):] }
	self.SetAttrs(starlark.StringDict{
		pickerAt: indexedPicker(func(_ *starlark.Thread, index int) (starlark.Value, error) {
			if index >= len(instances) {
				return nil, errMachineIndex
			}

			return instances[index], nil
		}),
		pickerAll:   namedPicker(pickerAll, instances, all),
		pickerFirst: namedPicker(pickerFirst, instances, head),
		pickerRest:  namedPicker(pickerRest, instances, tail),
	})

	return self
}

// instanceValue is a service's instance on a machine, with port(n).
func instanceValue(machine starlark.Value) starlark.Value {
	mo, _ := builtins.AsObject(machine, abi.TMachine)
	addr, _ := starlark.AsString(mo.Field("ip"))

	fields := starlark.StringDict{attrIP: starlark.String(addr), attrMachine: machine}
	inst := builtins.NewObject(abi.TInstance, "", fields, nil, nil, abi.Position{})
	inst.SetAttrs(starlark.StringDict{"port": starlark.NewBuiltin("port", func(
		_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple,
	) (starlark.Value, error) {
		if len(args) != 1 {
			return nil, errPortNumber
		}

		n, _ := builtins.Int(args.Index(0))

		return starlark.MakeInt(n), nil
	})})

	return inst
}

// namedPicker builds all()/rest() -> list and first() -> one value.
func namedPicker(name string, vs []starlark.Value, pick func([]starlark.Value) []starlark.Value) starlark.Value {
	return starlark.NewBuiltin(name, func(
		_ *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, _ []starlark.Tuple,
	) (starlark.Value, error) {
		got := pick(vs)
		if name != pickerFirst {
			return starlark.NewList(got), nil
		}

		if len(got) == 0 {
			return nil, errFirstEmpty
		}

		return got[0], nil
	})
}

// RoleCount is a role's machine count: a literal, or a function of the
// inputs evaluated to one.
func RoleCount(thread *starlark.Thread, role *abi.Role, inputs starlark.Value) (int, error) {
	if c, isInt := role.Count.(starlark.Int); isInt {
		n, _ := builtins.Int(c)

		return n, nil
	}

	value, err := starlark.Call(thread, role.Count, starlark.Tuple{inputs}, nil)
	if err != nil {
		return 0, fmt.Errorf("role %q: count: %w", role.Key, err)
	}

	n, found := builtins.Int(value)
	if !found || n < 0 {
		return 0, fmt.Errorf("role %q: count: got %s, %w", role.Key, value.Type(), errWantInt)
	}

	return n, nil
}

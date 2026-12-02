// Package testing is the @testing module of *_test.star (§19): the stand on
// fixture machines, refusals, failures, golden files and the fake ctx —
// without a cloud.
package testing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/ctx"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

// UpdateEnv rewrites golden files when set to a non-empty value.
const UpdateEnv = "STROPPY_PACK_TEST_UPDATE"

// The fixture machine's defaults and the modes golden files are written with.
const (
	fixtureCPU = 4
	fixtureRAM = 16

	dirPerm  os.FileMode = 0o755
	filePerm os.FileMode = 0o600
)

// Errors of @testing.
var (
	errDiskKey        = errors.New("disk: one key")
	errPortNumber     = errors.New("port: one number")
	errFirstEmpty     = errors.New("first: no machine")
	errWantTest       = errors.New("want a test")
	errBindRoles      = errors.New("t.bind: roles: want machine fixtures")
	errGoldenNoRoot   = errors.New("t.golden: no package root")
	errFormNotBuilt   = errors.New("form not built")
	errNoDisk         = errors.New("has no disk")
	errAt             = errors.New("at")
	errWantInt        = errors.New("want int")
	errWantMachine    = errors.New("want t.machine(...)")
	errDidNotRefuse   = errors.New("can_start did not refuse with")
	errNoCanStart     = errors.New("declares no can_start")
	errWantStand      = errors.New("want t.stand(...)")
	errWantFakeCtx    = errors.New("want t.fake_ctx(...)")
	errDidNotFail     = errors.New("run did not fail with")
	errDiffers        = errors.New("differs from the stand")
	errOutsidePackage = errors.New("is outside the package")
	errNotEqual       = errors.New("!=")
)

// Machine is a fixture machine (t.machine).
type Machine struct {
	Name     string
	IP       string
	DiskGB   map[string]float64
	Hardware map[string]starlark.Value
}

// Impls are the bodies of @testing.
func Impls() builtins.Impls {
	return builtins.Impls{
		abi.ModTesting + ".t.stand":    standBuiltin,
		abi.ModTesting + ".t.bind":     bindBuiltin,
		abi.ModTesting + ".t.machine":  machineBuiltin,
		abi.ModTesting + ".t.refused":  refusedBuiltin,
		abi.ModTesting + ".t.failed":   failedBuiltin,
		abi.ModTesting + ".t.golden":   goldenBuiltin,
		abi.ModTesting + ".t.eq":       eqBuiltin,
		abi.ModTesting + ".t.fake_ctx": fakeCtxBuiltin,
	}
}

const rootKey = "pack.testing.root"

// WithRoot tells golden where the package root is.
func WithRoot(thread *starlark.Thread, dir string) func() {
	thread.SetLocal(rootKey, dir)

	return func() { thread.SetLocal(rootKey, "") }
}

func rootOf(thread *starlark.Thread) string {
	if s, found := thread.Local(rootKey).(string); found {
		return s
	}

	return ""
}

func machineOf(value starlark.Value) (*Machine, bool) {
	o, found := builtins.AsObject(value, abi.TMachine)
	if !found {
		return nil, false
	}

	machine, found := o.Payload().(*Machine)

	return machine, found
}

func machineBuiltin(_ *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	machine := &Machine{
		Name: str(args["name"]), IP: str(args["ip"]), DiskGB: map[string]float64{}, Hardware: starlark.StringDict{},
	}
	if dict, found := args["disk_gb"].(*starlark.Dict); found {
		for _, item := range dict.Items() {
			key, _ := starlark.AsString(item[0])
			machine.DiskGB[key], _ = builtins.Number(item[1])
		}
	}

	if dict, found := args["hardware"].(*starlark.Dict); found {
		for _, item := range dict.Items() {
			key, _ := starlark.AsString(item[0])
			machine.Hardware[key] = item[1]
		}
	}

	return machineValue(machine, nil, nil), nil
}

// machineValue builds the Starlark machine: name, ip, public_ip, role,
// hardware, disk(key).
func machineValue(machine *Machine, role *abi.Role, disks []*abi.DiskDecl) starlark.Value {
	hardware := starlark.StringDict{
		"cpu": starlark.MakeInt(fixtureCPU), "ram_gb": starlark.Float(fixtureRAM), "calib": starlark.NewDict(0),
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
		"name": starlark.String(machine.Name), "ip": starlark.String(machine.IP),
		"public_ip": starlark.String(""), "role": starlark.String(keyOf(role)),
	}
	hwObject := builtins.NewObject(abi.THardware, "", hardware, nil, nil, abi.Position{})
	hardwareAttr := starlark.StringDict{"hardware": hwObject}
	self := builtins.NewObject(abi.TMachine, "", fields, hardwareAttr, machine, abi.Position{})
	self.SetAttrs(starlark.StringDict{"disk": diskBuiltin(machine, disks)})

	return self
}

// diskBuiltin is machine.disk(key): the view of one of the machine's disks.
func diskBuiltin(machine *Machine, disks []*abi.DiskDecl) starlark.Value {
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
		starlark.StringDict{"gb": starlark.Float(gb), "cls": starlark.String(dict.Cls), "mount": starlark.String(dict.Mount)},
		nil, nil, abi.Position{})
}

func keyOf(role *abi.Role) string {
	if role == nil {
		return ""
	}

	return role.Key
}

func str(value starlark.Value) string {
	s, _ := starlark.AsString(value)

	return s
}

// inputsRecord builds the i record of the test's defaults plus overrides.
func inputsRecord(test *abi.Test, overrides map[string]starlark.Value) (starlark.Value, error) {
	def, err := decl.Defaults(test)
	if err != nil {
		return nil, err
	}

	for key, value := range overrides {
		plain, err := builtins.Go(value)
		if err != nil {
			dict, isDuration := builtins.AsDuration(value)
			if !isDuration {
				return nil, fmt.Errorf("input %q: %w", key, err)
			}

			plain = dict
		}

		def[key] = plain
	}

	baked, validation, err := decl.Validate(test, def)
	if err != nil {
		return nil, err
	}

	if len(validation.GetErrors()) > 0 {
		first := validation.GetErrors()[0]

		return nil, fmt.Errorf("inputs: %s %w %s", first.GetMessage(), errAt, first.GetPath())
	}

	rec, err := decl.Record(baked)
	if err != nil {
		return nil, err
	}

	return builtins.NewObject(abi.TInputs, "", rec, nil, nil, abi.Position{}), nil
}

// Bound is the payload of an st built by t.stand/t.bind: the stand, the
// inputs it was built with and its plain form.
type Bound struct {
	Stand  *abi.Stand
	Inputs map[string]starlark.Value
	plain  map[string]any
}

// Plain is the stand's golden form.
func (bound *Bound) Plain() map[string]any { return bound.plain }

// boundResult is what bind returns: the st value and its payload.
type boundResult struct {
	stand starlark.Value
	bound *Bound
}

// bind evaluates stand and binds roles to fixtures.
func bind(
	thread *starlark.Thread, test *abi.Test, inputs map[string]starlark.Value,
	provider string, overrides map[string]*Machine,
) (*boundResult, error) {
	record, err := inputsRecord(test, inputs)
	if err != nil {
		return nil, err
	}

	if test.Schema == nil {
		return nil, fmt.Errorf("test %q: %w", test.Key, errFormNotBuilt)
	}

	env, err := decl.Env(provider, provider, "", nil)
	if err != nil {
		return nil, err
	}

	decls, err := starlark.Call(thread, test.Stand, starlark.Tuple{record, env}, nil)
	if err != nil {
		return nil, fmt.Errorf("stand: %w", err)
	}

	stand, err := decl.StandOf(decls)
	if err != nil {
		return nil, err
	}

	byRole, machines, err := bindRoles(thread, stand, record, overrides)
	if err != nil {
		return nil, err
	}

	bound := &Bound{Stand: stand, Inputs: inputs, plain: standJSON(stand, byRole)}
	value := builtins.NewObject(abi.TSt, "", standFields(stand, byRole, machines, env), nil, bound, abi.Position{})

	return &boundResult{stand: value, bound: bound}, nil
}

// bindRoles binds every role to its machines: the override fixture when
// one is given, else count generated machines. by role, and in order.
func bindRoles(
	thread *starlark.Thread, stand *abi.Stand, inputs starlark.Value, overrides map[string]*Machine,
) (map[string][]starlark.Value, []starlark.Value, error) {
	byRole := map[string][]starlark.Value{}

	var machines []starlark.Value

	addr := 1

	for _, role := range stand.Roles {
		if fixture, found := overrides[role.Key]; found {
			group := []starlark.Value{machineValue(fixture, role, role.Disks)}
			byRole[role.Key] = group
			machines = append(machines, group...)

			continue
		}

		count, err := roleCount(thread, role, inputs)
		if err != nil {
			return nil, nil, err
		}

		group := make([]starlark.Value, 0, count)
		for n := 1; n <= count; n++ {
			machine := &Machine{
				Name: fmt.Sprintf("%s-%d", role.Key, n), IP: "10.0.0." + strconv.Itoa(addr), DiskGB: map[string]float64{},
			}
			addr++

			for _, dict := range role.Disks {
				machine.DiskGB[dict.Key] = diskGB(thread, dict.GB, inputs)
			}

			group = append(group, machineValue(machine, role, role.Disks))
		}

		byRole[role.Key] = group
		machines = append(machines, group...)
	}

	return byRole, machines, nil
}

// roleCount is a role's machine count: a literal, or a function of the
// inputs evaluated to one.
func roleCount(thread *starlark.Thread, role *abi.Role, inputs starlark.Value) (int, error) {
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

// standFields is the st record: a field per role, service and job (all(),
// first(), rest(), count, instances), plus env, machines and links.
func standFields(
	stand *abi.Stand, byRole map[string][]starlark.Value, machines []starlark.Value, env starlark.Value,
) starlark.StringDict {
	fields := starlark.StringDict{}

	for _, role := range stand.Roles {
		fields[role.Key] = groupValue(abi.TRole, role.Key, byRole[role.Key])
	}

	for _, s := range stand.Services {
		fields[s.Key] = groupValue(abi.TService, s.Key, selectMachines(byRole, s.On))
	}

	for _, j := range stand.Jobs {
		fields[j.Key] = groupValue(abi.TJob, j.Key, selectMachines(byRole, j.On))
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

func diskGB(thread *starlark.Thread, value, inputs starlark.Value) float64 {
	if n, found := builtins.Number(value); found {
		return n
	}

	res, err := starlark.Call(thread, value, starlark.Tuple{inputs}, nil)
	if err != nil {
		return 0
	}

	n, _ := builtins.Number(res)

	return n
}

// selectMachines picks the machines a selector addresses.
func selectMachines(byRole map[string][]starlark.Value, sel *abi.Selector) []starlark.Value {
	machines := byRole[sel.Role.Key]
	switch {
	case sel.First:
		if len(machines) > 0 {
			return machines[:1]
		}
	case sel.Rest:
		if len(machines) > 1 {
			return machines[1:]
		}
	default:
		return machines
	}

	return nil
}

// groupValue is a bound role, service or job: all(), first(), rest(),
// count, and instances with ip, machine and port(n).
func groupValue(typ, key string, machines []starlark.Value) starlark.Value {
	isRole := typ == abi.TRole

	instances := make([]starlark.Value, 0, len(machines))
	for _, machine := range machines {
		if isRole {
			instances = append(instances, machine)

			continue
		}

		instances = append(instances, instanceValue(machine))
	}

	self := builtins.NewObject(typ, key,
		starlark.StringDict{"key": starlark.String(key), "count": starlark.MakeInt(len(instances))}, nil, nil, abi.Position{})
	all := func(vs []starlark.Value) []starlark.Value { return vs }
	head := func(vs []starlark.Value) []starlark.Value { return vs[:min(1, len(vs))] }
	tail := func(vs []starlark.Value) []starlark.Value { return vs[min(1, len(vs)):] }
	self.SetAttrs(starlark.StringDict{
		"all":   namedPicker("all", instances, all),
		"first": namedPicker("first", instances, head),
		"rest":  namedPicker("rest", instances, tail),
	})

	return self
}

// instanceValue is a service's instance on a machine, with port(n).
func instanceValue(machine starlark.Value) starlark.Value {
	mo, _ := builtins.AsObject(machine, abi.TMachine)
	addr, _ := starlark.AsString(mo.Field("ip"))

	fields := starlark.StringDict{"ip": starlark.String(addr), "machine": machine}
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
		if name != "first" {
			return starlark.NewList(got), nil
		}

		if len(got) == 0 {
			return nil, errFirstEmpty
		}

		return got[0], nil
	})
}

func standBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	test, found := decl.TestOf(args["test"])
	if !found {
		return nil, fmt.Errorf("t.stand: test: %w", errWantTest)
	}

	bound, err := bind(thread, test, dictOf(args["inputs"]), str(args["provider"]), nil)
	if err != nil {
		return nil, fmt.Errorf("t.stand: %w", err)
	}

	return bound.stand, nil
}

func bindBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	test, found := decl.TestOf(args["test"])
	if !found {
		return nil, fmt.Errorf("t.bind: test: %w", errWantTest)
	}

	roles := map[string]*Machine{}

	dict, found := args["roles"].(*starlark.Dict)
	if !found {
		return nil, errBindRoles
	}

	for _, item := range dict.Items() {
		key, _ := starlark.AsString(item[0])

		machine, isMachine := machineOf(item[1])
		if !isMachine {
			return nil, fmt.Errorf("t.bind: %s: got %s, %w", key, item[1].Type(), errWantMachine)
		}

		roles[key] = machine
	}

	bound, err := bind(thread, test, dictOf(args["inputs"]), "yandex", roles)
	if err != nil {
		return nil, fmt.Errorf("t.bind: %w", err)
	}

	return bound.stand, nil
}

func dictOf(value starlark.Value) map[string]starlark.Value {
	out := map[string]starlark.Value{}

	if dict, found := value.(*starlark.Dict); found {
		for _, item := range dict.Items() {
			key, _ := starlark.AsString(item[0])
			out[key] = item[1]
		}
	}

	return out
}

// refusedBuiltin asserts can_start(i, st) refuses with the reason.
func refusedBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	test, stand, inputs, err := testStand(thread, args)
	if err != nil {
		return nil, err
	}

	var refusals []decl.Refusal

	restore := decl.WithRefusals(thread, &refusals)
	_, err = starlark.Call(thread, test.CanStart, starlark.Tuple{inputs, stand}, nil)

	restore()

	if err != nil {
		return nil, fmt.Errorf("can_start: %w", err)
	}

	want, _ := builtins.AsObject(args["refusal"], abi.TRefusal)
	for _, role := range refusals {
		if role.Decl.Key == want.Key() {
			return starlark.None, nil
		}
	}

	got := make([]string, 0, len(refusals))
	for _, role := range refusals {
		got = append(got, role.Decl.Key)
	}

	return nil, fmt.Errorf("%w %q (refusals: %v)", errDidNotRefuse, want.Key(), got)
}

// testStand resolves the test and st arguments of t.refused into the
// test, the st value and the i the st was built with.
func testStand(
	thread *starlark.Thread, args map[string]starlark.Value,
) (*abi.Test, starlark.Value, starlark.Value, error) {
	test, found := decl.TestOf(args["test"])
	if !found {
		return nil, nil, nil, fmt.Errorf("test: %w", errWantTest)
	}

	if test.CanStart == nil {
		return nil, nil, nil, fmt.Errorf("test %q %w", test.Key, errNoCanStart)
	}

	if !builtins.IsNone(args["st"]) {
		bound, err := builtins.PayloadAs[*Bound](args["st"])
		if err != nil {
			return nil, nil, nil, fmt.Errorf("st: got %s, %w", args["st"].Type(), errWantStand)
		}

		record, err := inputsRecord(test, bound.Inputs)

		return test, args["st"], record, err
	}

	inputs := dictOf(args["inputs"])

	bound, err := bind(thread, test, inputs, "yandex", nil)
	if err != nil {
		return nil, nil, nil, err
	}

	record, err := inputsRecord(test, inputs)

	return test, bound.stand, record, err
}

// failedBuiltin runs run(ctx, i, st) against the fake and asserts fail.
func failedBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	test, found := decl.TestOf(args["test"])
	if !found {
		return nil, fmt.Errorf("t.failed: test: %w", errWantTest)
	}

	ctxObj, found := builtins.AsObject(args["ctx"], abi.TCtx)
	if !found {
		return nil, fmt.Errorf("t.failed: ctx: got %s, %w", args["ctx"].Type(), errWantFakeCtx)
	}

	fake, err := builtins.PayloadAs[*ctx.Fake](ctxObj)
	if err != nil {
		return nil, fmt.Errorf("t.failed: ctx: %w", err)
	}

	want, _ := builtins.AsObject(args["failure"], abi.TFailure)

	bound, err := bind(thread, test, fake.Inputs, "yandex", nil)
	if err != nil {
		return nil, fmt.Errorf("t.failed: %w", err)
	}

	inputs, err := inputsRecord(test, fake.Inputs)
	if err != nil {
		return nil, err
	}

	_, err = starlark.Call(thread, test.Run, starlark.Tuple{args["ctx"], inputs, bound.stand}, nil)
	// The fake's fail cancels the thread: an abort after the expected
	// failure is the run ending as the interpreter would end it. The
	// cancel is lifted so the next test of the file runs.
	thread.Uncancel()

	if err != nil && !fake.FailedWith(want.Key()) {
		return nil, fmt.Errorf("run: %w", err)
	}

	if !fake.FailedWith(want.Key()) {
		return nil, fmt.Errorf("%w %q (failures: %v)", errDidNotFail, want.Key(), fake.Failures())
	}

	return starlark.None, nil
}

// goldenBuiltin compares the bound stand with a golden file.
func goldenBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	so, found := builtins.AsObject(args["st"], abi.TSt)
	if !found {
		return nil, fmt.Errorf("t.golden: st: got %s, %w", args["st"].Type(), errWantStand)
	}

	bound, err := builtins.PayloadAs[*Bound](so)
	if err != nil {
		return nil, fmt.Errorf("t.golden: st: got %s, %w", args["st"].Type(), errWantStand)
	}

	path, _ := starlark.AsString(args["path"])

	root := rootOf(thread)
	if root == "" {
		return nil, errGoldenNoRoot
	}

	raw, err := json.MarshalIndent(bound.plain, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("t.golden: encode: %w", err)
	}

	raw = append(raw, '\n')

	if err := insideRoot(root, path); err != nil {
		return nil, fmt.Errorf("t.golden: %w", err)
	}

	full := filepath.Join(root, filepath.FromSlash(path))
	if os.Getenv(UpdateEnv) != "" {
		if err := os.MkdirAll(filepath.Dir(full), dirPerm); err != nil {
			return nil, fmt.Errorf("t.golden: %w", err)
		}

		if err := os.WriteFile(full, raw, filePerm); err != nil {
			return nil, fmt.Errorf("t.golden: %w", err)
		}

		return starlark.None, nil
	}

	want, err := os.ReadFile(full)
	if err != nil {
		return nil, fmt.Errorf("t.golden: %w (set %s=1 to write it)", err, UpdateEnv)
	}

	if !bytes.Equal(want, raw) {
		return nil, fmt.Errorf("t.golden: %s %w (set %s=1 to rewrite)", path, errDiffers, UpdateEnv)
	}

	return starlark.None, nil
}

// fixtureContent is a fake file's content: a path under the package
// directory when such a file exists (testdata/report.json), else the
// literal text.
func fixtureContent(root, value string) string {
	if root != "" {
		if err := insideRoot(root, value); err == nil {
			if raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(value))); err == nil {
				return string(raw)
			}
		}
	}

	return value
}

// insideRoot refuses a path that leaves the package directory.
func insideRoot(root, path string) error {
	rel, err := filepath.Rel(root, filepath.Join(root, filepath.FromSlash(path)))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%q %w", path, errOutsidePackage)
	}

	return nil
}

func eqBuiltin(_ *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	eq, err := starlark.Equal(args["a"], args["b"])
	if err != nil {
		return nil, fmt.Errorf("t.eq: %w", err)
	}

	if !eq {
		return nil, fmt.Errorf("t.eq: %s %w %s", args["a"].String(), errNotEqual, args["b"].String())
	}

	return starlark.None, nil
}

func fakeCtxBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	fake := ctx.NewFake()

	if dict, found := args["files"].(*starlark.Dict); found {
		for _, item := range dict.Items() {
			key, _ := starlark.AsString(item[0])
			fake.Files[key] = fixtureContent(rootOf(thread), str(item[1]))
		}
	}

	for key, value := range dictOf(args["inputs"]) {
		fake.Inputs[key] = value
	}

	return fake.Value()
}

// standJSON is the bound stand's golden form: the declaration with the
// machines each role was bound to.
func standJSON(stand *abi.Stand, byRole map[string][]starlark.Value) map[string]any {
	return decl.StandPlain(stand, func(role string) []starlark.Value { return byRole[role] })
}

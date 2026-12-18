// Package testing is the @testing module of *_test.star (§19): the stand on
// fixture machines, refusals, failures, golden files and the fake ctx —
// without a cloud.
package testing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/ctx"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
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
	errWantTest         = errors.New("want a test")
	errBindRoles        = errors.New("t.bind: roles: want machine fixtures")
	errGoldenNoRoot     = errors.New("t.golden: no package root")
	errFormNotBuilt     = errors.New("form not built")
	errWantMachine      = errors.New("want t.machine(...)")
	errWantRefusal      = errors.New("want a refusal")
	errDidNotRefuse     = errors.New("can_start did not refuse with")
	errNoCanStart       = errors.New("declares no can_start")
	errWantStand        = errors.New("want t.stand(...)")
	errWantMachineOrder = errors.New(`want {"vcpu": n, "ram_gb": g, "platform": p, "disks": {key: gb}}`)
	errWantFakeCtx      = errors.New("want t.fake_ctx(...)")
	errWindowNotOpened  = errors.New("no action opened the window of step")
	errDidNotFail       = errors.New("run did not fail with")
	errDiffers          = errors.New("differs from the stand")
	errOutsidePackage   = errors.New("is outside the package")
	errNotEqual         = errors.New("!=")
)

// Impls are the bodies of @testing.
func Impls() builtins.Impls {
	return builtins.Impls{
		abi.ModTesting + ".t.stand":    standBuiltin,
		abi.ModTesting + ".t.bind":     bindBuiltin,
		abi.ModTesting + ".t.machine":  machineBuiltin,
		abi.ModTesting + ".t.refused":  refusedBuiltin,
		abi.ModTesting + ".t.failed":   failedBuiltin,
		abi.ModTesting + ".t.run":      runBuiltin,
		abi.ModTesting + ".t.calls":    callsBuiltin,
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

func machineBuiltin(_ *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	machine := &decl.Machine{
		Name: str(args["name"]), IP: str(args["ip"]), CPU: fixtureCPU, RAMGB: fixtureRAM,
		DiskGB: map[string]float64{}, Hardware: starlark.StringDict{},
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

	// The machine's own vCPU and RAM are what its role reads (st.<role>).
	if value, given := machine.Hardware["cpu"]; given {
		if cpu, found := builtins.Int(value); found {
			machine.CPU = cpu
		}
	}

	if value, given := machine.Hardware["ram_gb"]; given {
		if ram, found := builtins.Number(value); found {
			machine.RAMGB = ram
		}
	}

	return decl.MachineValue(machine, nil, nil), nil
}

func str(value starlark.Value) string {
	s, _ := starlark.AsString(value)

	return s
}

// Bound is the payload of an st built by t.stand/t.bind: the stand, the
// inputs it was built with, its plain form and the platform's refusals of
// the launch, found where the interpreter finds them.
type Bound struct {
	Stand  *abi.Stand
	Inputs map[string]starlark.Value
	plain  map[string]any
	// platform holds refusals the platform itself raised while binding.
	platform []spec.Refusal
}

// Plain is the stand's golden form.
func (bound *Bound) Plain() map[string]any { return bound.plain }

// boundResult is what bind returns: the st value and its payload.
type boundResult struct {
	stand starlark.Value
	bound *Bound
}

// bind evaluates stand and binds roles to fixtures: a role's override, else
// the machine the launch orders for it (launch), else a 4 vCPU / 16 GB one.
func bind(
	thread *starlark.Thread, test *abi.Test, inputs map[string]starlark.Value,
	provider string, overrides map[string]*decl.Machine, launch map[string]spec.MachineBinding,
) (*boundResult, error) {
	record, err := decl.InputsRecord(test, inputs)
	if err != nil {
		return nil, err
	}

	if test.Schema == nil {
		return nil, fmt.Errorf("test %q: %w", test.Key, errFormNotBuilt)
	}

	given := map[string]decl.RoleMachine{}
	for role, machine := range launch {
		given[role] = decl.RoleMachine{VCPU: machine.VCPU, RAMGB: machine.RAMGB}
	}

	for role, machine := range overrides {
		given[role] = decl.RoleMachine{VCPU: machine.CPU, RAMGB: machine.RAMGB}
	}

	env, err := decl.Env(provider, provider, "", "", nil, func(role string) decl.RoleMachine {
		if machine, found := given[role]; found {
			return machine
		}

		return decl.RoleMachine{VCPU: fixtureCPU, RAMGB: fixtureRAM}
	})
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

	byRole, machines, platform, err := bindRoles(thread, stand, record, overrides, launch)
	if err != nil {
		return nil, err
	}

	bound := &Bound{Stand: stand, Inputs: inputs, plain: standJSON(stand, byRole), platform: platform}
	value := builtins.NewObject(abi.TSt, "", decl.StandFields(stand, byRole, machines, env), nil, bound, abi.Position{})

	return &boundResult{stand: value, bound: bound}, nil
}

// bindRoles binds every role to its machines: the override fixture when
// one is given, else count machines of the launch's order, by role and in
// order, with the platform's refusals of their disks.
func bindRoles(
	thread *starlark.Thread, stand *abi.Stand, inputs starlark.Value, overrides map[string]*decl.Machine,
	launch map[string]spec.MachineBinding,
) (map[string][]starlark.Value, []starlark.Value, []spec.Refusal, error) {
	byRole := map[string][]starlark.Value{}

	var (
		machines []starlark.Value
		platform []spec.Refusal
	)

	addr := 1

	for _, role := range stand.Roles {
		if fixture, found := overrides[role.Key]; found {
			group := []starlark.Value{decl.MachineValue(fixture, role, role.Disks)}
			byRole[role.Key] = group
			machines = append(machines, group...)

			continue
		}

		count, err := decl.RoleCount(thread, role, inputs)
		if err != nil {
			return nil, nil, nil, err
		}

		ordered, given := launch[role.Key]
		if !given {
			ordered = spec.MachineBinding{VCPU: fixtureCPU, RAMGB: fixtureRAM}
		}

		disks, refusals, err := decl.DiskSizes(thread, role, inputs, ordered.Disks)
		if err != nil {
			return nil, nil, nil, err
		}

		platform = append(platform, refusals...)

		group := make([]starlark.Value, 0, count)
		for n := 1; n <= count; n++ {
			machine := &decl.Machine{
				Name: fmt.Sprintf("%s-%d", role.Key, n), IP: "10.0.0." + strconv.Itoa(addr),
				CPU: ordered.VCPU, RAMGB: ordered.RAMGB, DiskGB: maps.Clone(disks),
			}
			addr++

			group = append(group, decl.MachineValue(machine, role, role.Disks))
		}

		byRole[role.Key] = group
		machines = append(machines, group...)
	}

	return byRole, machines, platform, nil
}

// launchOf reads machines = {role: {"vcpu": n, "ram_gb": g, "platform": p,
// "disks": {key: gb}}}: the machines a launch orders for its roles, read as
// the launch's JSON is — strictly, an unknown or mistyped field refused.
func launchOf(value starlark.Value) (map[string]spec.MachineBinding, error) {
	out := map[string]spec.MachineBinding{}
	if value == nil || builtins.IsNone(value) {
		return out, nil
	}

	raw, err := json.Marshal(decl.Plain(value))
	if err != nil {
		return nil, fmt.Errorf("machines: %w", err)
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&out); err != nil {
		return nil, fmt.Errorf("machines: %w: %w", errWantMachineOrder, err)
	}

	return out, nil
}

func standBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	test, found := decl.TestOf(args["test"])
	if !found {
		return nil, fmt.Errorf("t.stand: test: %w", errWantTest)
	}

	launch, err := launchOf(args["machines"])
	if err != nil {
		return nil, fmt.Errorf("t.stand: %w", err)
	}

	bound, err := bind(thread, test, dictOf(args["inputs"]), str(args["provider"]), nil, launch)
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

	roles := map[string]*decl.Machine{}

	dict, found := args["roles"].(*starlark.Dict)
	if !found {
		return nil, errBindRoles
	}

	for _, item := range dict.Items() {
		key, _ := starlark.AsString(item[0])

		machine, isMachine := decl.MachineOf(item[1])
		if !isMachine {
			return nil, fmt.Errorf("t.bind: %s: got %s, %w", key, item[1].Type(), errWantMachine)
		}

		roles[key] = machine
	}

	provider := str(args["provider"])
	if provider == "" {
		provider = "yandex"
	}

	bound, err := bind(thread, test, dictOf(args["inputs"]), provider, roles, nil)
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

// refusedBuiltin asserts a launch is refused: by can_start(i, st) with the
// declared reason, or — a key for the reason — by the platform itself
// while the stand was bound (a disk below its need).
func refusedBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	if declared, _ := builtins.AsObject(args["refusal"], abi.TRefusal); declared == nil {
		return refusedByPlatform(args)
	}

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

// refusedByPlatform asserts the platform refused the bound stand with the
// key given for the reason.
func refusedByPlatform(args map[string]starlark.Value) (starlark.Value, error) {
	want := str(args["refusal"])
	if want == "" {
		return nil, fmt.Errorf("refusal: %w", errWantRefusal)
	}

	bound, err := builtins.PayloadAs[*Bound](args["st"])
	if err != nil {
		return nil, fmt.Errorf("st: got %s, %w", args["st"].Type(), errWantStand)
	}

	got := make([]string, 0, len(bound.platform))
	for _, refusal := range bound.platform {
		if refusal.Key == want {
			return starlark.None, nil
		}

		got = append(got, refusal.Key)
	}

	return nil, fmt.Errorf("%w %q (the platform refused: %v)", errDidNotRefuse, want, got)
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

		record, err := decl.InputsRecord(test, bound.Inputs)

		return test, args["st"], record, err
	}

	inputs := dictOf(args["inputs"])

	bound, err := bind(thread, test, inputs, "yandex", nil, nil)
	if err != nil {
		return nil, nil, nil, err
	}

	record, err := decl.InputsRecord(test, inputs)

	return test, bound.stand, record, err
}

// runOn runs run(ctx, i, st) of the test on the fake ctx of the arguments.
func runOn(thread *starlark.Thread, name string, args map[string]starlark.Value) (*abi.Test, *ctx.Fake, error) {
	test, found := decl.TestOf(args["test"])
	if !found {
		return nil, nil, fmt.Errorf("%s: test: %w", name, errWantTest)
	}

	ctxObj, found := builtins.AsObject(args["ctx"], abi.TCtx)
	if !found {
		return nil, nil, fmt.Errorf("%s: ctx: got %s, %w", name, args["ctx"].Type(), errWantFakeCtx)
	}

	fake, err := builtins.PayloadAs[*ctx.Fake](ctxObj)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: ctx: %w", name, err)
	}

	launch, err := launchOf(args["machines"])
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}

	bound, err := bind(thread, test, fake.Inputs, "yandex", nil, launch)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}

	inputs, err := decl.InputsRecord(test, fake.Inputs)
	if err != nil {
		return nil, nil, err
	}

	_, err = starlark.Call(thread, test.Run, starlark.Tuple{args["ctx"], inputs, bound.stand}, nil)
	if err != nil {
		err = fmt.Errorf("run: %w", err)
	}
	// The fake's fail cancels the thread: an abort after a failure is the
	// run ending as the interpreter would end it. The cancel is lifted so
	// the next test of the file runs.
	thread.Uncancel()

	return test, fake, err
}

// callsBuiltin is the calls of a kind a run made on the fake ctx: what the
// package asked the platform for, argument by argument.
func callsBuiltin(_ *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	ctxObj, found := builtins.AsObject(args["ctx"], abi.TCtx)
	if !found {
		return nil, fmt.Errorf("t.calls: ctx: got %s, %w", args["ctx"].Type(), errWantFakeCtx)
	}

	fake, err := builtins.PayloadAs[*ctx.Fake](ctxObj)
	if err != nil {
		return nil, fmt.Errorf("t.calls: ctx: %w", err)
	}

	kind, _ := starlark.AsString(args["kind"])
	calls := fake.Of(kind)
	out := make([]starlark.Value, 0, len(calls))

	for _, call := range calls {
		dict := starlark.NewDict(len(call.Args))

		for _, key := range slices.Sorted(maps.Keys(call.Args)) {
			_ = dict.SetKey(starlark.String(key), call.Args[key])
		}

		out = append(out, dict)
	}

	return starlark.NewList(out), nil
}

// runBuiltin runs run(ctx, i, st) to the end and returns its windows; a
// measure over a step no action opened has no result, which is an error.
func runBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	test, fake, err := runOn(thread, "t.run", args)
	if err != nil {
		return nil, fmt.Errorf("t.run: %w", err)
	}

	opened := map[string]bool{}
	windows := make([]starlark.Value, 0, len(fake.Windows()))

	for _, window := range fake.Windows() {
		opened[window.Step] = true

		fields := starlark.StringDict{"step": starlark.String(window.Step), "name": starlark.String(window.Name)}
		dict := starlark.NewDict(len(fields))

		for _, key := range []string{"step", "name"} {
			_ = dict.SetKey(starlark.String(key), fields[key])
		}

		windows = append(windows, dict)
	}

	for _, measure := range test.Measures {
		if measure.Result != nil && measure.Result.Over != nil && !opened[measure.Result.Over.Key] {
			return nil, fmt.Errorf("t.run: measure %q: %w %q", measure.Key, errWindowNotOpened, measure.Result.Over.Key)
		}
	}

	return starlark.NewList(windows), nil
}

// failedBuiltin runs run(ctx, i, st) against the fake and asserts fail.
func failedBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	want, _ := builtins.AsObject(args["failure"], abi.TFailure)

	_, fake, err := runOn(thread, "t.failed", args)
	if fake == nil {
		return nil, err
	}

	if err != nil && !fake.FailedWith(want.Key()) {
		return nil, err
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

	fake.Collector = str(args["collector"])

	return fake.Value()
}

// standJSON is the bound stand's golden form: the declaration with the
// machines each role was bound to.
func standJSON(stand *abi.Stand, byRole map[string][]starlark.Value) map[string]any {
	return decl.StandPlain(stand, func(role string) []starlark.Value { return byRole[role] })
}

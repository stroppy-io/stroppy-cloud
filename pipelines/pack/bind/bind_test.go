package bind

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A stand with a fixed role with a disk the workload sizes, a role counted
// from the inputs, a service and a link. It names no machine: the launch
// gives every role one.
const src = `
warehouses = input.int("warehouses", min = 1, default = 3)
def stand(i, env):
    data = disk("data", need = lambda i: i.warehouses * 10, mount = "/data")
    db = role("db", count = 2, disks = [data])
    runner = role("runner", count = lambda i: i.warehouses)
    svc = service("svc", on = db.first(), image = "img:1", ready = ["ok"])
    return [db, runner, svc, link(runner, db)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("acme/x", "0.1.0", inputs = [warehouses], stand = stand, run = run)
`

// A disk that names no need: only the launch can size it.
const unsizedSrc = `
def stand(i, env):
    return [role("db", disks = [disk("data", mount = "/data")])]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("acme/x", "0.1.0", inputs = [], stand = stand, run = run)
`

// machines is the launch's machine for every role of src.
func machines() spec.Binding {
	return spec.Binding{Machines: map[string]spec.MachineBinding{
		"db":     {VCPU: 8, RAMGB: 32},
		"runner": {VCPU: 32, RAMGB: 64, Platform: "highfreq-v3"},
	}}
}

var profile = Profile{Provider: "yandex", Name: "default", Region: "ru-central1"}

// loaded evaluates the fixture as the interpreter would.
func loaded(t *testing.T, values map[string]any) (*host.Loaded, *host.Host) {
	t.Helper()

	return loadedWith(t, src, values)
}

// loadedWith loads a test on the given launch values.
func loadedWith(t *testing.T, source string, values map[string]any) (*host.Loaded, *host.Host) {
	t.Helper()

	files := map[string]host.File{}
	for name, content := range map[string]string{"test.star": source} {
		file, err := host.NewFile(name, []byte(content))
		require.NoError(t, err)
		files[name] = file
	}

	mod, err := version.ParseModule("acme/x@v0")
	require.NoError(t, err)
	ver, err := version.Parse("0.1.0")
	require.NoError(t, err)

	closure := host.Closure{}
	closure.Put(mod, ver, files)

	h := host.New(nil, host.DefaultLimits(), nil)
	l, err := h.Load(context.Background(), closure, mod, values)
	require.NoError(t, err)
	t.Cleanup(l.Stop)

	return l, h
}

func intField(t *testing.T, value starlark.Value, typ, field string) int {
	t.Helper()

	object, ok := builtins.AsObject(value, typ)
	require.True(t, ok, "want %s, got %s", typ, value.Type())

	n, ok := builtins.Int(object.Field(field))
	require.True(t, ok)

	return n
}

func TestBind(t *testing.T) {
	t.Parallel()

	l, _ := loaded(t, map[string]any{"warehouses": 3})

	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, nil, machines(), 100)
	require.NoError(t, err)

	require.Len(t, bound.All, 5)
	require.Equal(t, "db-1", bound.Roles["db"][0].Name)
	require.Equal(t, "db-2", bound.Roles["db"][1].Name)
	require.Equal(t, 8, bound.Roles["db"][0].CPU)
	require.InDelta(t, 32, bound.Roles["db"][0].RAMGB, 0)
	require.Empty(t, bound.Roles["db"][0].Platform, "no platform given: the provider's default")
	require.InDelta(t, 30, bound.Roles["db"][0].Disks["data"], 0, "no size given: the need")
	require.InDelta(t, 30, bound.Roles["db"][0].Value.DiskGB["data"], 0)

	require.Len(t, bound.Roles["runner"], 3)
	require.Equal(t, 32, bound.Roles["runner"][0].CPU)
	require.InDelta(t, 64, bound.Roles["runner"][0].RAMGB, 0)
	require.Equal(t, "highfreq-v3", bound.Roles["runner"][0].Platform)

	// The st record reads the binding: st.runner.count and st.db.count.
	st, ok := builtins.AsObject(bound.St, abi.TSt)
	require.True(t, ok)
	require.Equal(t, 3, intField(t, st.Field("runner"), abi.TRole, "count"))
	require.Equal(t, 2, intField(t, st.Field("db"), abi.TRole, "count"))
	require.Equal(t, 1, intField(t, st.Field("svc"), abi.TService, "count"))
}

// A package reads a role's machine from st — the least vCPU and RAM of its
// machines — never from a class of its own.
func TestStandReadsTheMachinesOfARole(t *testing.T) {
	t.Parallel()

	l, _ := loaded(t, nil)
	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, nil, machines(), 100)
	require.NoError(t, err)

	got, err := starlark.EvalOptions(&syntax.FileOptions{}, l.Thread, "check.star",
		`(st.db.vcpu, st.db.ram_gb, st.runner.vcpu, st.runner.ram_gb)`, starlark.StringDict{"st": bound.St})
	require.NoError(t, err)
	require.Equal(t, starlark.Tuple{starlark.MakeInt(8), starlark.Float(32), starlark.MakeInt(32), starlark.Float(64)}, got)
}

func TestRefreshStandUsesProvisionedAddresses(t *testing.T) {
	t.Parallel()
	loaded, _ := loaded(t, nil)
	launch := profile
	launch.RunID = "00000000-0000-4000-8000-000000000123"
	bound, err := Bind(loaded.Thread, loaded.Test, loaded.Inputs, launch, nil, machines(), 100)
	require.NoError(t, err)
	bound.All[0].Value.IP = "192.0.2.1"
	bound.RefreshStand()
	got, err := starlark.EvalOptions(&syntax.FileOptions{}, loaded.Thread, "check.star", `(st.svc.first().ip, st.db.at(0).ip, st.env.run_id)`, starlark.StringDict{"st": bound.St})
	require.NoError(t, err)
	require.Equal(t, starlark.Tuple{starlark.String("192.0.2.1"), starlark.String("192.0.2.1"), starlark.String(launch.RunID)}, got)
}

// Every role is the launch's: a machine it orders or a stand's machines.
// A role with neither, with both, or with a machine of no vCPU or RAM is
// refused by reason, naming the role.
func TestBindRefusesARoleWithoutItsMachine(t *testing.T) {
	t.Parallel()

	stands := map[string]spec.BroughtStand{"lab": {Machines: []spec.BroughtMachine{{Name: "pg-1"}, {Name: "pg-2"}}}}
	without := machines()
	delete(without.Machines, "runner")
	invalid := machines()
	invalid.Machines["db"] = spec.MachineBinding{VCPU: 0, RAMGB: 32}
	noRAM := machines()
	noRAM.Machines["db"] = spec.MachineBinding{VCPU: 8}
	odd := machines()
	odd.Machines["runner"] = spec.MachineBinding{VCPU: 56, RAMGB: 112, Platform: "highfreq-v3"}
	oddDefault := machines()
	oddDefault.Machines["db"] = spec.MachineBinding{VCPU: 18, RAMGB: 72}
	both := machines()
	both.Stands = map[string]spec.StandBinding{"db": {Stand: "lab", Machines: []string{"pg-1", "pg-2"}}}

	for _, tc := range []struct {
		name    string
		binding spec.Binding
		reason  string
	}{
		{"no machine", without, spec.BindMachineNotGiven},
		{"no vcpu", invalid, spec.BindMachineInvalid},
		{"no ram", noRAM, spec.BindMachineInvalid},
		{"a vcpu count the family has not", odd, spec.BindMachineVCPU},
		{"a vcpu count the default family has not", oddDefault, spec.BindMachineVCPU},
		{"a machine and a stand", both, spec.BindMachineAndStand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			l, _ := loaded(t, nil)
			_, err := Bind(l.Thread, l.Test, l.Inputs, profile, stands, tc.binding, 100)

			var refused *BindingError
			require.ErrorAs(t, err, &refused)
			require.Equal(t, tc.reason, refused.Reason)
			require.Contains(t, []string{"db", "runner"}, refused.Params["role"])
		})
	}
}

// The refusal of a vCPU count says which ones there are; a family the
// provider does not list is the cloud's to judge.
func TestBindNamesTheVCPUCounts(t *testing.T) {
	t.Parallel()

	ordered := machines()
	ordered.Machines["runner"] = spec.MachineBinding{VCPU: 56, RAMGB: 112, Platform: "highfreq-v3"}

	l, _ := loaded(t, nil)
	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, nil, ordered, 100)

	var refused *BindingError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, map[string]string{
		"role": "runner", "platform": "highfreq-v3", "vcpu": "56",
		"allowed": "2, 4, 6, 8, 10, 12, 14, 16, 20, 24, 28, 32, 36, 40, 44, 48, 52",
	}, refused.Params)

	ordered.Machines["runner"] = spec.MachineBinding{VCPU: 56, RAMGB: 112, Platform: "of-tomorrow"}
	_, err = Bind(l.Thread, l.Test, l.Inputs, profile, nil, ordered, 100)
	require.NoError(t, err)
}

func TestBindRefusesAnExistingStand(t *testing.T) {
	t.Parallel()

	l, _ := loaded(t, nil)

	binding := machines()
	delete(binding.Machines, "db")
	binding.Stands = map[string]spec.StandBinding{"db": {Stand: "perf-lab", Machines: []string{"pg-1"}}}
	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, nil, binding, 100)
	require.ErrorIs(t, err, ErrStandNotBound)
	require.ErrorContains(t, err, `stand "perf-lab" is not one the run brings`)

	// The launch's own options cannot bind the stand: the problem carries
	// the reason and what it names, not only an English sentence.
	var refused *BindingError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, spec.BindStandNotBrought, refused.Reason)
	require.Equal(t, map[string]string{"stand": "perf-lab"}, refused.Params)
}

// A disk names what the workload takes: it is the size when the launch
// gives none, and a smaller size the launch gives refuses it by the
// platform's own refusal, on the binding's disk. A disk with no need takes
// only the launch's size.
func TestBindSizesDisksFromTheLaunch(t *testing.T) {
	t.Parallel()

	bindOf := func(t *testing.T, gb float64) (*host.Loaded, *Bound) {
		t.Helper()

		l, _ := loaded(t, map[string]any{"warehouses": 3})
		binding := machines()
		if gb > 0 {
			binding.Machines["db"] = spec.MachineBinding{VCPU: 8, RAMGB: 32, Disks: map[string]float64{"data": gb}}
		}
		bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, nil, binding, 100)
		require.NoError(t, err)

		return l, bound
	}

	l, bound := bindOf(t, 0)
	require.InDelta(t, 30, bound.Roles["db"][0].Disks["data"], 0, "no size given: the need")
	refusals, err := Refusals(l.Thread, l.Test, bound)
	require.NoError(t, err)
	require.Empty(t, refusals)

	l, bound = bindOf(t, 40)
	require.InDelta(t, 40, bound.Roles["db"][0].Disks["data"], 0, "a larger size stands")
	refusals, err = Refusals(l.Thread, l.Test, bound)
	require.NoError(t, err)
	require.Empty(t, refusals)

	l, bound = bindOf(t, 20)
	refusals, err = Refusals(l.Thread, l.Test, bound)
	require.NoError(t, err)
	require.Equal(t, []spec.Refusal{{
		Key: spec.RefusalDiskBelowNeed, Platform: spec.RefusalDiskBelowNeed, Field: "machines.db.disks.data",
		Params: map[string]string{"role": "db", "disk": "data", "need_gb": "30", "have_gb": "20"},
	}}, refusals)

	unsized, _ := loadedWith(t, unsizedSrc, nil)
	_, err = Bind(unsized.Thread, unsized.Test, unsized.Inputs, profile, nil,
		spec.Binding{Machines: map[string]spec.MachineBinding{"db": {VCPU: 2, RAMGB: 8}}}, 100)
	var refused *BindingError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, spec.BindDiskNotSized, refused.Reason)
	require.Equal(t, map[string]string{"role": "db", "disk": "data"}, refused.Params)

	sized, err := Bind(unsized.Thread, unsized.Test, unsized.Inputs, profile, nil, spec.Binding{Machines: map[string]spec.MachineBinding{
		"db": {VCPU: 2, RAMGB: 8, Disks: map[string]float64{"data": 50}},
	}}, 100)
	require.NoError(t, err)
	require.InDelta(t, 50, sized.Roles["db"][0].Disks["data"], 0)
}

func TestBindCapsMachines(t *testing.T) {
	t.Parallel()

	l, _ := loaded(t, map[string]any{"warehouses": 3})

	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, nil, machines(), 2)
	require.ErrorIs(t, err, ErrTooManyMachines)
	require.ErrorContains(t, err, "5 over 2")

	var refused *BindingError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, spec.BindTooManyMachines, refused.Reason)
	require.Equal(t, map[string]string{"count": "5", "max": "2"}, refused.Params)
}

// A stand the launch binds by machines or labels has to fit the role: the
// reason says which way it did not.
func TestBindRefusesAStandThatDoesNotFit(t *testing.T) {
	t.Parallel()

	stands := map[string]spec.BroughtStand{"lab": {Machines: []spec.BroughtMachine{
		{Name: "pg-1"}, {Name: "pg-2", Labels: map[string]string{"role": "db"}},
	}}}
	base := spec.StandBinding{Stand: "lab"}
	for _, tc := range []struct {
		name    string
		binding spec.StandBinding
		reason  string
		params  map[string]string
	}{
		{"unnamed", base, spec.BindStandUnnamed, map[string]string{"stand": "lab"}},
		{
			"other count",
			spec.StandBinding{Stand: "lab", Machines: []string{"pg-1"}},
			spec.BindStandCount,
			map[string]string{"stand": "lab", "named": "1", "count": "2"},
		},
		{
			"a machine not on it",
			spec.StandBinding{Stand: "lab", Machines: []string{"pg-1", "pg-9"}},
			spec.BindStandMachine,
			map[string]string{"stand": "lab", "machine": "pg-9"},
		},
		{
			"too few by labels",
			spec.StandBinding{Stand: "lab", Select: map[string]string{"role": "db"}},
			spec.BindStandLabels,
			map[string]string{"stand": "lab", "found": "1", "count": "2"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			l, _ := loaded(t, map[string]any{"warehouses": 3})
			binding := machines()
			delete(binding.Machines, "db")
			binding.Stands = map[string]spec.StandBinding{"db": tc.binding}
			_, err := Bind(l.Thread, l.Test, l.Inputs, profile, stands, binding, 100)
			require.ErrorIs(t, err, ErrStandNotBound)

			var refused *BindingError
			require.ErrorAs(t, err, &refused)
			require.Equal(t, tc.reason, refused.Reason)
			require.Equal(t, tc.params, refused.Params)
		})
	}
}

// A stand may shape itself on the machine the launch gives a role — one
// instance per vCPU, say — and reads it from env.machine; a stand's role
// reads the least of its machines' facts.
func TestStandShapesOnTheLaunchsMachine(t *testing.T) {
	t.Parallel()

	const perCPU = `
def stand(i, env):
    return [role("db", count = (env.machine("db").vcpu or 4) // 4)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("acme/x", "0.1.0", inputs = [], stand = stand, run = run)
`
	l, _ := loadedWith(t, perCPU, nil)
	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, nil,
		spec.Binding{Machines: map[string]spec.MachineBinding{"db": {VCPU: 16, RAMGB: 64}}}, 100)
	require.NoError(t, err)
	require.Len(t, bound.Roles["db"], 4)

	lab := map[string]spec.BroughtStand{"lab": {Machines: []spec.BroughtMachine{
		{Name: "a", Facts: &spec.MachineFacts{VCPU: 8, RAMGB: 32}}, {Name: "b", Facts: &spec.MachineFacts{VCPU: 12, RAMGB: 48}},
	}}}
	require.Equal(t, map[string]decl.RoleMachine{"db": {VCPU: 8, RAMGB: 32}}, RoleMachines(spec.Binding{
		Stands: map[string]spec.StandBinding{"db": {Stand: "lab", Machines: []string{"a", "b"}}},
	}, lab))
}

// A role the inputs count to no machines (no replicas) orders nothing: the
// launch gives it no machine, and Declare does not ask for one.
func TestARoleOfNoMachinesNeedsNone(t *testing.T) {
	t.Parallel()

	const replicas = `
def stand(i, env):
    return [role("db"), role("db_replica", count = lambda i: i.replicas)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("acme/x", "0.1.0", inputs = [input.int("replicas", min = 0, default = 0)], stand = stand, run = run)
`
	l, _ := loadedWith(t, replicas, nil)
	binding := spec.Binding{Machines: map[string]spec.MachineBinding{"db": {VCPU: 8, RAMGB: 32}}}

	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, nil, binding, 100)
	require.NoError(t, err)
	require.Len(t, bound.All, 1)
	require.Empty(t, bound.Roles["db_replica"])

	roles, err := Declare(l.Thread, l.Test, l.Inputs, profile, nil, binding)
	require.NoError(t, err)
	require.Equal(t, []RoleNeed{{Key: "db", Count: 1, Disks: []DiskNeed{}}}, roles)
}

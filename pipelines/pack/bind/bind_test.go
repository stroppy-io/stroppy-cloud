package bind

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A stand with a fixed role, a role counted from the inputs with a disk and
// a memory profile, a service and a link.
const src = `
warehouses = input.int("warehouses", min = 1, default = 3)
def stand(i, env):
    data = disk("data", gb = lambda i: i.warehouses * 10, mount = "/data")
    db = role("db", count = 2, disks = [data])
    runner = role("runner", count = lambda i: i.warehouses, size = "xl", mem = "highmem")
    svc = service("svc", on = db.first(), image = "img:1", ready = ["ok"])
    return [db, runner, svc, link(runner, db)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("x", inputs = [warehouses], stand = stand, run = run)
`

// A disk that names what the workload takes, and the launch's own size.
const needSrc = `
warehouses = input.int("warehouses", min = 1, default = 3)
disk_gb = input.int("db_disk_gb", min = 10, optional = True)
def stand(i, env):
    data = disk("data", gb = i.db_disk_gb, need = lambda i: i.warehouses * 10, mount = "/data")
    db = role("db", disks = [data])
    runner = role("runner")
    return [db, runner, link(runner, db)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("x", inputs = [warehouses, disk_gb], stand = stand, run = run)
`

const packSrc = `pack(name = "acme/x", version = "0.1.0", abi = 1, exports = ["x.star"])`

var profile = Profile{Provider: "yandex", Name: "default", Region: "ru-central1"}

// loaded evaluates the fixture as the interpreter would.
func loaded(t *testing.T, values map[string]any) (*host.Loaded, *host.Host) {
	t.Helper()

	return loadedWith(t, src, values)
}

// loadedWith loads a test module beside the fixture package's manifest, on
// the given launch values.
func loadedWith(t *testing.T, source string, values map[string]any) (*host.Loaded, *host.Host) {
	t.Helper()

	files := map[string]host.File{}
	for name, content := range map[string]string{"pack.star": packSrc, "x.star": source} {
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
	l, err := h.Load(context.Background(), closure, mod, "x", values)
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

	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.NoError(t, err)

	require.Len(t, bound.All, 5)
	require.Equal(t, "db-1", bound.Roles["db"][0].Name)
	require.Equal(t, "db-2", bound.Roles["db"][1].Name)
	require.Equal(t, "m", bound.Roles["db"][0].Size)
	require.Equal(t, 8, bound.Roles["db"][0].CPU)
	require.InDelta(t, 32, bound.Roles["db"][0].RAMGB, 0)
	require.InDelta(t, 30, bound.Roles["db"][0].Disks["data"], 0)
	require.InDelta(t, 30, bound.Roles["db"][0].Value.DiskGB["data"], 0)

	require.Len(t, bound.Roles["runner"], 3)
	require.Equal(t, "xl", bound.Roles["runner"][0].Size)
	require.Equal(t, 32, bound.Roles["runner"][0].CPU)
	require.InDelta(t, 256, bound.Roles["runner"][0].RAMGB, 0) // xl on highmem: 32 x 8

	// The st record reads the binding: st.runner.count and st.db.count.
	st, ok := builtins.AsObject(bound.St, abi.TSt)
	require.True(t, ok)
	require.Equal(t, 3, intField(t, st.Field("runner"), abi.TRole, "count"))
	require.Equal(t, 2, intField(t, st.Field("db"), abi.TRole, "count"))
	require.Equal(t, 1, intField(t, st.Field("svc"), abi.TService, "count"))
}

func TestRefreshStandUsesProvisionedAddresses(t *testing.T) {
	t.Parallel()
	loaded, _ := loaded(t, nil)
	launch := profile
	launch.RunID = "00000000-0000-4000-8000-000000000123"
	bound, err := Bind(loaded.Thread, loaded.Test, loaded.Inputs, launch, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.NoError(t, err)
	bound.All[0].Value.IP = "192.0.2.1"
	bound.RefreshStand()
	got, err := starlark.EvalOptions(&syntax.FileOptions{}, loaded.Thread, "check.star", `(st.svc.first().ip, st.db.at(0).ip, st.env.run_id, st.env.cpu("m"))`, starlark.StringDict{"st": bound.St})
	require.NoError(t, err)
	require.Equal(t, starlark.Tuple{starlark.String("192.0.2.1"), starlark.String("192.0.2.1"), starlark.String(launch.RunID), starlark.MakeInt(8)}, got)
}

func TestBindRefusesAnExistingStand(t *testing.T) {
	t.Parallel()

	l, _ := loaded(t, nil)

	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{
		Stands: map[string]spec.StandBinding{"db": {Stand: "perf-lab", Machines: []string{"pg-1"}}},
	}, 100)
	require.ErrorIs(t, err, ErrStandNotBound)
	require.ErrorContains(t, err, `stand "perf-lab" is not one the run brings`)

	// The launch's own options cannot bind the stand: the problem carries
	// the reason and what it names, not only an English sentence.
	var refused *BindingError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, spec.BindStandNotBrought, refused.Reason)
	require.Equal(t, map[string]string{"stand": "perf-lab"}, refused.Params)
}

// A disk may name what the workload takes: it is the size when the launch
// gives none, and a smaller size refuses the launch on the input that gave
// it, by the platform's own refusal.
func TestBindRefusesADiskBelowItsNeed(t *testing.T) {
	t.Parallel()

	bindOf := func(t *testing.T, values map[string]any) (*host.Loaded, *Bound) {
		t.Helper()

		l, _ := loadedWith(t, needSrc, values)
		bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{}, 100)
		require.NoError(t, err)

		return l, bound
	}

	l, bound := bindOf(t, map[string]any{"warehouses": 3})
	require.InDelta(t, 30, bound.Roles["db"][0].Disks["data"], 0, "no size given: the need")
	refusals, err := Refusals(l.Thread, l.Test, bound)
	require.NoError(t, err)
	require.Empty(t, refusals)

	l, bound = bindOf(t, map[string]any{"warehouses": 3, "db_disk_gb": 40})
	require.InDelta(t, 40, bound.Roles["db"][0].Disks["data"], 0, "a larger size stands")
	refusals, err = Refusals(l.Thread, l.Test, bound)
	require.NoError(t, err)
	require.Empty(t, refusals)

	l, bound = bindOf(t, map[string]any{"warehouses": 3, "db_disk_gb": 20})
	refusals, err = Refusals(l.Thread, l.Test, bound)
	require.NoError(t, err)
	require.Equal(t, []spec.Refusal{{
		Key: spec.RefusalDiskBelowNeed, Platform: spec.RefusalDiskBelowNeed, Field: "db_disk_gb",
		Params: map[string]string{"need_gb": "30", "have_gb": "20"},
	}}, refusals)
}

func TestBindCapsMachines(t *testing.T) {
	t.Parallel()

	l, _ := loaded(t, map[string]any{"warehouses": 3})

	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{}, 2)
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
			binding := spec.Binding{Stands: map[string]spec.StandBinding{"db": tc.binding}}
			_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), stands, binding, 100)
			require.ErrorIs(t, err, ErrStandNotBound)

			var refused *BindingError
			require.ErrorAs(t, err, &refused)
			require.Equal(t, tc.reason, refused.Reason)
			require.Equal(t, tc.params, refused.Params)
		})
	}
}

func TestShape(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		size, mem string
		cpu       int
		ram       float64
	}{
		"xs":        {"xs", "standard", 2, 8},
		"m":         {"m", "standard", 8, 32},
		"l":         {"l", "standard", 16, 64},
		"3xl":       {"3xl", "standard", 128, 512},
		"m highcpu": {"m", "highcpu", 8, 16},
		"m highmem": {"m", "highmem", 8, 64},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cpu, ram, err := Shape(&abi.Role{Size: c.size, Mem: c.mem}, spec.DefaultLineup())
			require.NoError(t, err)
			require.Equal(t, c.cpu, cpu)
			require.InDelta(t, c.ram, ram, 0)
		})
	}

	_, _, err := Shape(&abi.Role{Size: "huge", Mem: "standard"}, spec.DefaultLineup())
	require.ErrorIs(t, err, spec.ErrLineup)

	_, _, err = Shape(&abi.Role{Size: "m", Mem: "tiny"}, spec.DefaultLineup())
	require.ErrorIs(t, err, spec.ErrLineup)
}

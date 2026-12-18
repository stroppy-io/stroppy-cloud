package testing

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/ctx"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const packSrc = `
pack(name = "acme/s3", version = "0.1.0", abi = 1, exports = ["tpcc.star"])
version = input.choice("version", ["17"], default = "17")
replicas = input.int("replicas", min = 0, max = 4, default = 2)
warehouses = input.int("warehouses", min = 1, max = 10000, default = 1000)
ratio = input.float("ratio", default = 0.5)
flag = input.bool("flag", default = False)
name = input.string("name", default = "x")
s_load = step("load")
tps = measure("tps", unit = "reqps", better = "higher")
tpmc = measure("tpmc", unit = "tpmC", better = "higher")
small = refusal("disk_too_small", field = warehouses, params = ["need_gb"])
broken = failure("broken", params = ["check"])
report = file("report")
def stand(i, env):
    db = role("db", count = 1 + i.replicas, disks = [disk("data", need = 10 * i.warehouses, mount = "/data")])
    runner = role("runner")
    primary = service("postgres", on = db.first(), image = "postgres:" + i.version, ports = [5432])
    seed = job("seed", on = db.rest(), image = "x", cmd = ["init"], after = [primary])
    return [db, runner, primary, seed, link(runner, primary)]
def can_start(i, st):
    for m in st.db.all():
        if m.disk("data").gb < 10 * i.warehouses:
            refuse(small, need_gb = 10 * i.warehouses, have_gb = m.disk("data").gb)
def run(c, i, st):
    c.container(st.runner.first(), "loader:1", out = "/out", step = s_load, name = "first")
    f = c.file.read(st.runner.first(), "/out/report.json")
    if not f.ok:
        c.fail(broken, check = f.error)
    c.record({tpmc: 1})
tpcc = test("tpcc", inputs = [version, replicas, warehouses, ratio, flag, name], stand = stand, can_start = can_start, run = run,
            steps = [s_load], measures = [tps, tpmc], failures = [broken], refusals = [small], files = [report])
`

// setup evaluates the package, builds its test form and binds the module
// roots: a temp dir for golden files.
func setup(t *testing.T) (starlark.StringDict, *abi.Test, *starlark.Thread) {
	t.Helper()
	mods, err := builtins.Modules(abi.Default(), decl.Impls(), abi.ModPack, abi.ModTest, abi.ModStand, abi.ModSource, abi.ModUI)
	require.NoError(t, err)
	testing, err := builtins.Module(abi.Default(), Impls(), abi.ModTesting)
	require.NoError(t, err)
	pre := builtins.Predeclared()
	for k, v := range mods {
		pre[k] = v
	}
	for k, v := range testing {
		pre[k] = v
	}
	thread := &starlark.Thread{Name: "pack"}
	var m *abi.Manifest
	defer decl.WithManifest(thread, &m)()
	g, err := starlark.ExecFileOptions(testDialect(), thread, "tpcc.star", packSrc, pre)
	require.NoError(t, err)
	tpcc, ok := decl.TestOf(g["tpcc"])
	require.True(t, ok)
	tpcc.Pack = m
	require.NoError(t, decl.BuildSchema(tpcc))
	root := t.TempDir()
	defer WithRoot(thread, root)()
	return g, tpcc, thread
}

// call runs a t.* builtin with keyword arguments.
func call(t *testing.T, thread *starlark.Thread, name string, kv ...starlark.Value) (starlark.Value, error) {
	t.Helper()
	m, err := builtins.Module(abi.Default(), Impls(), abi.ModTesting)
	require.NoError(t, err)
	tobj, ok := builtins.AsObject(m["t"], "module")
	require.True(t, ok)
	fn, err := tobj.Attr(name)
	require.NoError(t, err)
	var kwargs []starlark.Tuple
	for i := 0; i+1 < len(kv); i += 2 {
		kwargs = append(kwargs, starlark.Tuple{kv[i], kv[i+1]})
	}
	return starlark.Call(thread, fn, nil, kwargs)
}

// callPos runs a t.* builtin with positional arguments.
func callPos(t *testing.T, thread *starlark.Thread, name string, args ...starlark.Value) (starlark.Value, error) {
	t.Helper()
	m, err := builtins.Module(abi.Default(), Impls(), abi.ModTesting)
	require.NoError(t, err)
	tobj, ok := builtins.AsObject(m["t"], "module")
	require.True(t, ok)
	fn, err := tobj.Attr(name)
	require.NoError(t, err)
	return starlark.Call(thread, fn, starlark.Tuple(args), nil)
}

func TestStand(t *testing.T) {
	t.Parallel()
	g, _, thread := setup(t)
	st, err := call(t, thread, "stand", starlark.String("test"), g["tpcc"], starlark.String("inputs"), starlark.NewDict(0))
	require.NoError(t, err)
	so, ok := builtins.AsObject(st, abi.TSt)
	require.True(t, ok)
	require.ElementsMatch(t, []string{"db", "env", "links", "machines", "postgres", "runner", "seed"}, so.AttrNames())
	db, err := so.Attr("db")
	require.NoError(t, err)
	all, err := starlark.Call(thread, mustAttr(t, db, "all"), nil, nil)
	require.NoError(t, err)
	require.Equal(t, 3, all.(*starlark.List).Len())
	first, err := starlark.Call(thread, mustAttr(t, db, "first"), nil, nil)
	require.NoError(t, err)
	require.Equal(t, `"db-1"`, mustAttr(t, first, "name").String())
	require.Equal(t, `"10.0.0.1"`, mustAttr(t, first, "ip").String())
	rest, err := starlark.Call(thread, mustAttr(t, db, "rest"), nil, nil)
	require.NoError(t, err)
	require.Equal(t, 2, rest.(*starlark.List).Len())
	data, err := starlark.Call(thread, mustAttr(t, first, "disk"), starlark.Tuple{starlark.String("data")}, nil)
	require.NoError(t, err)
	require.Equal(t, "10000.0", mustAttr(t, data, "gb").String())
	_, err = starlark.Call(thread, mustAttr(t, first, "disk"), starlark.Tuple{starlark.String("nope")}, nil)
	require.Error(t, err)
	primary, err := so.Attr("postgres")
	require.NoError(t, err)
	inst, err := starlark.Call(thread, mustAttr(t, primary, "first"), nil, nil)
	require.NoError(t, err)
	require.Equal(t, `"10.0.0.1"`, mustAttr(t, inst, "ip").String())
	_, ok = builtins.AsObject(mustAttr(t, inst, "machine"), abi.TMachine)
	require.True(t, ok)
	seed, err := so.Attr("seed")
	require.NoError(t, err)
	seedAll, err := starlark.Call(thread, mustAttr(t, seed, "all"), nil, nil)
	require.NoError(t, err)
	require.Equal(t, 2, seedAll.(*starlark.List).Len())
	machines := mustAttr(t, st, "machines").(*starlark.List)
	require.Equal(t, 4, machines.Len())
	links := mustAttr(t, st, "links").(*starlark.List)
	require.Equal(t, 1, links.Len())
	_, err = builtins.PayloadAs[*Bound](st)
	require.NoError(t, err)
	require.True(t, ok)

	// Overrides change the count and the disks.
	st3, err := call(t, thread, "stand", starlark.String("test"), g["tpcc"], starlark.String("inputs"), dict(t, "replicas", starlark.MakeInt(0), "warehouses", starlark.MakeInt(10)))
	require.NoError(t, err)
	db3 := mustAttr(t, st3, "db")
	all3, err := starlark.Call(thread, mustAttr(t, db3, "all"), nil, nil)
	require.NoError(t, err)
	require.Equal(t, 1, all3.(*starlark.List).Len())
	gb, err := starlark.Call(thread, mustAttr(t, all3.(*starlark.List).Index(0), "disk"), starlark.Tuple{starlark.String("data")}, nil)
	require.NoError(t, err)
	require.Equal(t, "100.0", mustAttr(t, gb, "gb").String())

	_, err = call(t, thread, "stand", starlark.String("test"), starlark.MakeInt(1))
	require.ErrorContains(t, err, "want test")
	_, err = call(t, thread, "stand", starlark.String("test"), g["tpcc"], starlark.String("inputs"), dict(t, "warehouses", starlark.MakeInt(0)))
	require.ErrorContains(t, err, "warehouses")
}

func TestBindAndRefused(t *testing.T) {
	t.Parallel()
	g, tpcc, thread := setup(t)
	_ = tpcc
	machine, err := call(t, thread, "machine", starlark.String("name"), starlark.String("lab-1"), starlark.String("disk_gb"), dict(t, "data", starlark.MakeInt(100)), starlark.String("hardware"), dict(t, "cpu", starlark.MakeInt(8)))
	require.NoError(t, err)
	require.Equal(t, `"lab-1"`, mustAttr(t, machine, "name").String())
	hw := mustAttr(t, machine, "hardware")
	require.Equal(t, "8", mustAttr(t, hw, "cpu").String())
	_, err = call(t, thread, "machine", starlark.String("disk_gb"), dict(t, "data", starlark.String("x")))
	require.Error(t, err)

	st, err := call(t, thread, "bind", starlark.String("test"), g["tpcc"], starlark.String("inputs"), dict(t, "warehouses", starlark.MakeInt(10000)), starlark.String("db"), machine)
	require.NoError(t, err)
	_, err = call(t, thread, "refused", starlark.String("test"), g["tpcc"], starlark.String("st"), st, starlark.String("refusal"), g["small"])
	require.NoError(t, err)

	// The defaults fit the disk: no refusal, so the assertion fails.
	stOK, err := call(t, thread, "stand", starlark.String("test"), g["tpcc"])
	require.NoError(t, err)
	_, err = call(t, thread, "refused", starlark.String("test"), g["tpcc"], starlark.String("st"), stOK, starlark.String("refusal"), g["small"])
	require.ErrorContains(t, err, "did not refuse")
	_, err = call(t, thread, "refused", starlark.String("test"), g["tpcc"], starlark.String("inputs"), dict(t, "warehouses", starlark.MakeInt(10000)), starlark.String("db"), machine)
	require.Error(t, err)
	_, err = call(t, thread, "bind", starlark.String("test"), g["tpcc"], starlark.String("db"), starlark.MakeInt(1))
	require.ErrorContains(t, err, "want machine")
}

// runSrc runs a measure over a window: s_measure is opened per VU count,
// s_idle never.
const runSrc = `
pack(name = "acme/run", version = "0.1.0", abi = 1, exports = ["x.star"])
s_measure = step("measure")
s_idle = step("idle")
tps = measure("tps", unit = "reqps", better = "higher", series = metric("rate(x[1m])"), result = avg(over = s_measure))
idle = measure("idle", unit = "s", better = "lower", series = metric("y"), result = last(over = s_idle))
def stand(i, env):
    return [role("runner")]
def run(ctx, i, st):
    for vus in [8, 16]:
        ctx.container(st.runner.first(), "tool:1", args = [str(vus)], step = s_measure, name = "vus%d" % vus)
ok = test("ok", inputs = [], stand = stand, run = run, steps = [s_measure], measures = [tps])
bad = test("bad", inputs = [], stand = stand, run = run, steps = [s_measure, s_idle], measures = [tps, idle])
`

func TestRunWindows(t *testing.T) {
	t.Parallel()
	mods, err := builtins.Modules(abi.Default(), decl.Impls(), abi.ModPack, abi.ModTest, abi.ModStand, abi.ModSource, abi.ModUI)
	require.NoError(t, err)
	pre := builtins.Predeclared()
	for k, v := range mods {
		pre[k] = v
	}
	thread := &starlark.Thread{Name: "pack"}
	var m *abi.Manifest
	defer decl.WithManifest(thread, &m)()
	g, err := starlark.ExecFileOptions(testDialect(), thread, "x.star", runSrc, pre)
	require.NoError(t, err)
	for _, key := range []string{"ok", "bad"} {
		test, ok := decl.TestOf(g[key])
		require.True(t, ok)
		test.Pack = m
		require.NoError(t, decl.BuildSchema(test))
	}
	fake, err := call(t, thread, "fake_ctx")
	require.NoError(t, err)
	windows, err := call(t, thread, "run", starlark.String("test"), g["ok"], starlark.String("ctx"), fake)
	require.NoError(t, err)
	require.JSONEq(t, `[{"step": "measure", "name": "vus8"}, {"step": "measure", "name": "vus16"}]`, windows.String())
	calls, err := call(t, thread, "calls", starlark.String("ctx"), fake, starlark.String("kind"), starlark.String("container"))
	require.NoError(t, err)
	list, isList := builtins.AsList(calls)
	require.True(t, isList)
	require.Equal(t, 2, list.Len(), "a call per run")
	var names []starlark.Value
	for i := range list.Len() {
		switch item := list.Index(i).(type) {
		case *starlark.Dict:
			name, _, err := item.Get(starlark.String("name"))
			require.NoError(t, err)
			names = append(names, name)
		default:
			t.Fatalf("a call is a dict, got %s", item.Type())
		}
	}
	require.Equal(t, []starlark.Value{starlark.String("vus8"), starlark.String("vus16")}, names, "the calls' own arguments")
	fake, err = call(t, thread, "fake_ctx")
	require.NoError(t, err)
	_, err = call(t, thread, "run", starlark.String("test"), g["bad"], starlark.String("ctx"), fake)
	require.ErrorContains(t, err, `measure "idle": no action opened the window of step "idle"`)
}

func TestFailedAndGolden(t *testing.T) {
	g, _, thread := setup(t)
	root := t.TempDir()
	defer WithRoot(thread, root)()
	fake, err := call(t, thread, "fake_ctx", starlark.String("files"), dict(t, "/nope", starlark.String("x")))
	require.NoError(t, err)
	f, err := builtins.PayloadAs[*ctx.Fake](fake)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"/nope": "x"}, f.Files)
	// run reads /out/report.json, absent in the fake: the run fails with broken.
	_, err = call(t, thread, "failed", starlark.String("test"), g["tpcc"], starlark.String("ctx"), fake, starlark.String("failure"), g["broken"])
	require.NoError(t, err)
	require.Equal(t, []string{"load"}, f.Steps())
	_, err = call(t, thread, "failed", starlark.String("test"), g["tpcc"], starlark.String("ctx"), fake, starlark.String("failure"), g["small"])
	require.Error(t, err)
	_, err = call(t, thread, "failed", starlark.String("test"), g["tpcc"], starlark.String("ctx"), starlark.MakeInt(1), starlark.String("failure"), g["broken"])
	require.ErrorContains(t, err, "want ctx")

	st, err := call(t, thread, "stand", starlark.String("test"), g["tpcc"])
	require.NoError(t, err)
	_, err = call(t, thread, "golden", starlark.String("st"), st, starlark.String("path"), starlark.String("testdata/stand.json"))
	require.ErrorContains(t, err, UpdateEnv)
	t.Setenv(UpdateEnv, "1")
	_, err = call(t, thread, "golden", starlark.String("st"), st, starlark.String("path"), starlark.String("testdata/stand.json"))
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join(root, "testdata", "stand.json"))
	require.NoError(t, err)
	golden := string(raw)
	require.Contains(t, golden, `"key": "db"`)
	require.Contains(t, golden, `"name": "db-1"`)
	require.Contains(t, golden, `"on": "db.first()"`)
	require.Contains(t, golden, `"ready": null`)
	require.Contains(t, golden, `"from": "runner"`)
	t.Setenv(UpdateEnv, "")
	_, err = call(t, thread, "golden", starlark.String("st"), st, starlark.String("path"), starlark.String("testdata/stand.json"))
	require.NoError(t, err)
	st3, err := call(t, thread, "stand", starlark.String("test"), g["tpcc"], starlark.String("inputs"), dict(t, "replicas", starlark.MakeInt(0)))
	require.NoError(t, err)
	_, err = call(t, thread, "golden", starlark.String("st"), st3, starlark.String("path"), starlark.String("testdata/stand.json"))
	require.ErrorContains(t, err, "differs")
	_, err = call(t, thread, "golden", starlark.String("st"), st, starlark.String("path"), starlark.String("../escape.json"))
	require.ErrorContains(t, err, "outside the package")
	_, err = call(t, thread, "golden", starlark.String("st"), starlark.MakeInt(1), starlark.String("path"), starlark.String("x"))
	require.ErrorContains(t, err, "want st")

	_, err = callPos(t, thread, "eq", starlark.MakeInt(1), starlark.MakeInt(1))
	require.NoError(t, err)
	_, err = callPos(t, thread, "eq", starlark.MakeInt(1), starlark.MakeInt(2))
	require.ErrorContains(t, err, "1 !=")
}

// A fixture machine is the fixture's 4 vCPU / 16 GB unless its hardware
// names other numbers; hardware without them keeps the fixture's.
func TestMachine(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		hardware  starlark.Value
		vcpu, ram string
	}{
		"no hardware":          {nil, "4", "16.0"},
		"hardware without cpu": {dict(t, "cpu_model", starlark.String("x")), "4", "16.0"},
		"its own numbers":      {dict(t, "cpu", starlark.MakeInt(32), "ram_gb", starlark.Float(64)), "32", "64.0"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			args := map[string]starlark.Value{"name": starlark.String("m")}
			if c.hardware != nil {
				args["hardware"] = c.hardware
			}

			m, err := machineBuiltin(nil, args)
			require.NoError(t, err)
			hardware := mustAttr(t, m, "hardware")
			require.Equal(t, c.vcpu, mustAttr(t, hardware, "cpu").String())
			require.Equal(t, c.ram, mustAttr(t, hardware, "ram_gb").String())
		})
	}
}

func TestPlain(t *testing.T) {
	t.Parallel()
	require.Equal(t, "fn", decl.Plain(starlark.NewBuiltin("f", nil)))
	require.Nil(t, decl.Plain(starlark.None))
	require.Equal(t, "0s", decl.Plain(builtins.NewDuration(0)))
	require.Equal(t, int64(1), decl.Plain(starlark.MakeInt(1)))
	require.Equal(t, []string{"a", "b"}, decl.NamedJSON([]abi.Named{{Key: "b"}, {Key: "a"}}))
	require.Equal(t, []int{1, 2}, decl.PortsJSON([]int{2, 1}))
	require.Equal(t, "all", decl.SelectorJSON(nil))
	require.Equal(t, "r.rest()", decl.SelectorJSON(&abi.Selector{Role: &abi.Role{Key: "r"}, Rest: true}))
	require.Equal(t, []any{}, decl.MachinesJSON(nil))
}

// dict builds a dict from (key string, value) pairs.
func dict(t *testing.T, kv ...any) starlark.Value {
	t.Helper()
	d := starlark.NewDict(len(kv) / 2)
	for i := 0; i+1 < len(kv); i += 2 {
		k, ok := kv[i].(string)
		require.True(t, ok)
		v, ok := kv[i+1].(starlark.Value)
		require.True(t, ok)
		require.NoError(t, d.SetKey(starlark.String(k), v))
	}
	return d
}

func mustAttr(t *testing.T, v starlark.Value, name string) starlark.Value {
	t.Helper()
	switch h := v.(type) {
	case starlark.HasAttrs:
		a, err := h.Attr(name)
		require.NoError(t, err)
		require.NotNil(t, a)
		return a
	}
	t.Fatalf("%s has no attributes", v.Type())
	return nil
}

func BenchmarkBind(b *testing.B) {
	mods, err := builtins.Modules(abi.Default(), decl.Impls(), abi.ModPack, abi.ModTest, abi.ModStand, abi.ModSource, abi.ModUI)
	if err != nil {
		b.Fatal(err)
	}
	tm, err := builtins.Module(abi.Default(), Impls(), abi.ModTesting)
	if err != nil {
		b.Fatal(err)
	}
	pre := builtins.Predeclared()
	for k, v := range mods {
		pre[k] = v
	}
	for k, v := range tm {
		pre[k] = v
	}
	thread := &starlark.Thread{Name: "b"}
	var m *abi.Manifest
	defer decl.WithManifest(thread, &m)()
	g, err := starlark.ExecFileOptions(testDialect(), thread, "tpcc.star", packSrc, pre)
	if err != nil {
		b.Fatal(err)
	}
	tpcc, _ := decl.TestOf(g["tpcc"])
	tpcc.Pack = m
	if err := decl.BuildSchema(tpcc); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := bind(thread, tpcc, nil, "yandex", nil, nil); err != nil {
			b.Fatal(err)
		}
	}
}

// testDialect is the package file dialect the host evaluates with.
func testDialect() *syntax.FileOptions {
	return &syntax.FileOptions{Set: true, While: true, TopLevelControl: true}
}

// A launch's machines are read strictly: a field the order does not know,
// or one of another type, is the test writer's error, never a panic.
func TestLaunchOf(t *testing.T) {
	t.Parallel()

	disks := dict(t, "data", starlark.MakeInt(500))
	order := dict(t, "vcpu", starlark.MakeInt(8), "ram_gb", starlark.Float(32), "platform", starlark.String("highfreq-v3"), "disks", disks)
	got, err := launchOf(dict(t, "db", order))
	require.NoError(t, err)
	require.Equal(t, map[string]spec.MachineBinding{
		"db": {VCPU: 8, RAMGB: 32, Platform: "highfreq-v3", Disks: map[string]float64{"data": 500}},
	}, got)

	none, err := launchOf(nil)
	require.NoError(t, err)
	require.Empty(t, none)

	for name, bad := range map[string]starlark.Value{
		"unknown field": dict(t, "db", dict(t, "size", starlark.String("m"))),
		"disks a list":  dict(t, "db", dict(t, "vcpu", starlark.MakeInt(8), "disks", starlark.NewList(nil))),
		"not a dict":    dict(t, "db", starlark.MakeInt(8)),
	} {
		_, err := launchOf(bad)
		require.ErrorIs(t, err, errWantMachineOrder, name)
	}
}

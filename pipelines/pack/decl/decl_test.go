package decl

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// floatEpsilon is the tolerance of a float comparison.
const floatEpsilon = 1e-9

// testDialect is the package file dialect the host evaluates with.
func testDialect() *syntax.FileOptions {
	return &syntax.FileOptions{Set: true, While: true, TopLevelControl: true}
}

// predeclared is what every package file sees: the declaring modules and
// the standard struct/json.
func predeclared(tb testing.TB) starlark.StringDict {
	tb.Helper()
	mods, err := builtins.Modules(abi.Default(), Impls(), abi.ModPack, abi.ModTest, abi.ModStand, abi.ModSource, abi.ModUI)
	require.NoError(tb, err)
	out := builtins.Predeclared()
	for k, v := range mods {
		out[k] = v
	}
	return out
}

// exec evaluates a package file; the manifest its pack(...) declared is
// bound to "@pack" in the returned globals.
func exec(t *testing.T, src string) starlark.StringDict {
	t.Helper()
	thread := &starlark.Thread{Name: "test"}
	var m *abi.Manifest
	defer WithManifest(thread, &m)()
	g, err := starlark.ExecFileOptions(testDialect(), thread, "tpcc.star", src, predeclared(t))
	require.NoError(t, err)
	if m != nil {
		g["@pack"] = builtins.NewObject(abi.TManifest, "", nil, nil, m, m.Pos)
	}
	return g
}

func attr(t *testing.T, v starlark.Value, name string) starlark.Value {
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

func listOf(vs ...starlark.Value) starlark.Value { return starlark.NewList(vs) }

// tpccSrc is the shape of §21 with the std parts inlined.
const tpccSrc = `
pack(name = "stroppy/postgres-tpcc", version = "0.4.0", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, locales = "locales")
version = input.choice("version", ["17", "18"], default = "17", facet = "system")
replicas = input.int("replicas", min = 0, max = 4, default = 2, facet = "topology")
warehouses = input.int("warehouses", min = 1, max = 10000, facet = "scale")
warmup = input.duration("warmup", default = minutes(5))
token = input.string("token", secret = True)
s_load = step("load", expected = lambda i: seconds(i.warehouses * 0.6))
s_measure = step("measure", expected = minutes(30), progress = progress(ratio = metric("progress_ratio")))
tps = measure("tps", unit = "reqps", better = "higher", by = ["tx"], series = metric("sum(rate(stroppy_tx_total[30s])) by (tx)"), result = avg(over = s_measure))
tpmc = measure("tpmc", unit = "tpmC", better = "higher")
lag_high = alert("lag_high", tps, above = 5, hold = minutes(1))
report = file("report", kind = "json")
consistency_failed = failure("consistency_failed", params = ["check"])
disk_too_small = refusal("disk_too_small", field = warehouses, params = ["need_gb"])
def stand(i, env):
    db = role("db", count = 1 + i.replicas, disks = [disk("data", need = 10 * i.warehouses, mount = "/data")])
    runner = role("runner", generator = True)
    conf = lambda m: {"/etc/postgresql/postgresql.conf": "shared_buffers = 1GB"}
    primary = service("postgres", on = db.first(), image = "postgres:" + i.version, ports = [5432], files = conf, ready = ["pg_isready"])
    seed = job("seed", on = db.rest(), image = primary.image, after = [primary], cmd = lambda m: ["pg_basebackup", "-h", primary.on(db.first()).ip])
    exporter = service("exporter", on = db, image = "exporter:1", scrape = ":9187/metrics")
    tuned = host.sysctl({"vm.swappiness": 1}, on = db)
    return [db, runner, primary, seed, exporter, tuned, link(runner, primary), link(db, primary)]
def can_start(i, st):
    for m in st.db.all():
        if m.disk("data").gb < 10 * i.warehouses:
            refuse(disk_too_small, need_gb = 10, have_gb = m.disk("data").gb)
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_load)
    ctx.record({tpmc: 1.5})
tpcc = test("stroppy/postgres-tpcc", "0.1.0", inputs = [version, replicas, warehouses, warmup, token], stand = stand, can_start = can_start,
    steps = [s_load, s_measure], measures = [tps, tpmc], alerts = [lag_high], files = [report],
    failures = [consistency_failed], refusals = [disk_too_small], run = run, score = tpmc, system = "PostgreSQL",
    pages = pages(row = {column("subject"): fmt("subject", version = version)},
                  results = section("results", grid(stat(tpmc.value()), sparkline(tps.series())), chart(tps.series()), table(report.at("$.checks[?(@.ok)]"), columns = ["name"])),
                  sidebar = [version, replicas]),
    metrics = [pick("rate", name = "stroppy_tps", fn = "rate", by = ["tx_name"], agg = "max"),
               pick("p95", expr = "histogram_quantile(0.95, sum by (le) (rate(stroppy_iteration_duration_bucket[1m])))")],
    ranks = [rank("tpmc_best", tpmc, aggregate = "best", compare_by = [warehouses, hw_class()], partition = [hw_class()])],
    rules = [rule("int(root.replicas) <= int(root.warehouses)", "replicas")])
`

const refsSrc = `
db = role("db", count = 3)
primary = service("postgres", on = db.first(), image = "postgres:17", ports = [5432])
other = service("other", on = db.rest(), image = "x")
`

func TestScoresGoInTheOrderOfTheList(t *testing.T) {
	t.Parallel()
	g := exec(t, `
power, full = measure("power", unit = "s", better = "lower"), measure("full", unit = "x", better = "higher")
t = test("acme/t", "0.1.0", inputs = [], stand = lambda i: [], run = lambda ctx, i, st: None, measures = [power, full], score = [full, power])
`)
	declared, ok := TestOf(g["t"])
	require.True(t, ok)
	m, err := ManifestOf(declared)
	require.NoError(t, err)
	require.Equal(t, []string{"full", "power"}, append([]string{m.Score}, m.OtherScores...))
}

func TestModuleEvaluates(t *testing.T) {
	t.Parallel()
	g := exec(t, tpccSrc)
	tpcc, ok := TestOf(g["tpcc"])
	require.True(t, ok)
	require.Equal(t, "stroppy/postgres-tpcc@0.1.0", tpcc.Address())
	require.Len(t, tpcc.Inputs, 5)
	require.Len(t, tpcc.Steps, 2)
	require.Equal(t, "avg", tpcc.Measures[0].Result.Fn)
	require.Equal(t, "measure", tpcc.Measures[0].Result.Over.Key)
	require.Nil(t, tpcc.Measures[1].Series)
	require.InDelta(t, 5.0, *tpcc.Alerts[0].Above, floatEpsilon)
	require.Equal(t, time.Minute, tpcc.Alerts[0].Hold)
	require.Equal(t, "warehouses", tpcc.Refusals[0].Field.Key)
	require.Equal(t, 14, tpcc.Failures[len(tpcc.Failures)-1].Pos.Line, "a failure knows where it is declared")
	require.Equal(t, "tpmc", tpcc.Ranks[0].Measure.Key)
	require.NotNil(t, tpcc.Stand)
	require.NotNil(t, tpcc.CanStart)
	require.NotNil(t, tpcc.Run)
	require.False(t, builtins.IsNone(tpcc.Pages.Row))
	require.False(t, builtins.IsNone(tpcc.Pages.Sidebar))
	require.True(t, builtins.IsNone(tpcc.Pages.Tile))
	require.Equal(t, "duration", tpcc.Input("warmup").Kind)
	require.True(t, tpcc.Input("token").Field.GetSecret())
	m, ok := PackOf(g["@pack"])
	require.True(t, ok)
	require.Equal(t, map[string]string{"stroppy/std@v0": "0.12.0"}, m.Deps)
	require.Equal(t, "stroppy/postgres-tpcc", m.Name)
	require.False(t, m.PreRelease())
}

func TestSchemaAndRecord(t *testing.T) {
	t.Parallel()
	g := exec(t, tpccSrc)
	tpcc, _ := TestOf(g["tpcc"])
	tpcc.Pack, _ = PackOf(g["@pack"])
	require.NotNil(t, tpcc.Pack)
	require.NoError(t, BuildSchema(tpcc))
	require.Equal(t, "pack", tpcc.Schema.GetId().GetNamespace())
	require.Equal(t, "stroppy.postgres-tpcc", tpcc.Schema.GetId().GetName())
	def, err := Defaults(tpcc)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"version": "17", "replicas": int64(2), "warmup": 5 * time.Minute}, def)
	_, vr, err := Validate(tpcc, def)
	require.NoError(t, err)
	require.NotEmpty(t, vr.GetErrors())
	_, vr, err = Validate(tpcc, map[string]any{"warehouses": 1000, "token": "x", "replicas": 5000})
	require.NoError(t, err)
	var paths []string
	for _, e := range vr.GetErrors() {
		paths = append(paths, e.GetPath()+":"+e.GetCode().String())
	}
	require.Contains(t, paths, "replicas:ERROR_CODE_LTE_VIOLATED")
	_, vr, err = Validate(tpcc, map[string]any{"warehouses": 1000, "token": "x", "replicas": 5000, "nope": 1})
	require.NoError(t, err)
	require.NotEmpty(t, vr.GetErrors())
	baked, vr, err := Validate(tpcc, map[string]any{"warehouses": 1000, "token": "x"})
	require.NoError(t, err)
	require.Empty(t, vr.GetErrors())
	rec, err := Record(tpcc, baked)
	require.NoError(t, err)
	require.Equal(t, "1000", rec["warehouses"].String())
	require.Equal(t, `"17"`, rec["version"].String())
	d, ok := builtins.AsDuration(rec["warmup"])
	require.True(t, ok)
	require.Equal(t, 5*time.Minute, d)
	raw, err := SchemaJSON(tpcc)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"warehouses"`)
}

func TestJSONInputKeepsNestedValues(t *testing.T) {
	t.Parallel()
	globals := exec(t, `pack(name="acme/json",version="0.1.0",abi=1)
tiers = input.json("tiers", default=[{"name":"default","replicas":1}])
def stand(i,env):
    return []
def run(ctx,i,st):
    pass
x=test("stroppy/postgres-tpcc", "0.1.0", inputs=[tiers],stand=stand,run=run)`)
	test, ok := TestOf(globals["x"])
	require.True(t, ok)
	test.Pack, _ = PackOf(globals["@pack"])
	require.NoError(t, BuildSchema(test))
	record, err := InputsFrom(test, nil)
	require.NoError(t, err)
	require.JSONEq(t, `[{"name": "default", "replicas": 1}]`, attr(t, record, "tiers").String())
	overridden, err := InputsFrom(test, map[string]any{"tiers": []any{map[string]any{"replicas": 2}}})
	require.NoError(t, err)
	require.JSONEq(t, `[{"replicas": 2}]`, attr(t, overridden, "tiers").String())
}

func TestManifest(t *testing.T) {
	t.Parallel()
	g := exec(t, tpccSrc)
	tpcc, _ := TestOf(g["tpcc"])
	m, err := ManifestOf(tpcc)
	require.NoError(t, err)
	require.Len(t, m.Inputs, 5)
	require.Equal(t, "fn", m.Steps[0].Expected)
	require.Equal(t, "30m0s", m.Steps[1].Expected)
	require.True(t, m.Steps[1].Progress)
	require.Equal(t, "reqps", m.Measures[0].Unit)
	require.Equal(t, "sum(rate(stroppy_tx_total[30s])) by (tx)", m.Measures[0].Series.Expr)
	require.Equal(t, "measure_series", m.Pages["results"].Children[0].Children[1].Sources[0].Kind)
	require.Equal(t, "results", m.Pages["report"].Key)
	require.Equal(t, []string{"name"}, m.Pages["results"].Children[2].Params["columns"])
	require.Equal(t, "$.checks[?(@.ok)]", m.Pages["results"].Children[2].Sources[0].Path)
	require.Equal(t, "grid", m.Pages["sidebar"].Kind)
	require.Equal(t, "input", m.Pages["sidebar"].Children[0].Kind)
	require.Equal(t, "version", m.Pages["sidebar"].Children[0].Key)
	require.Equal(t, "row", m.Pages["row"].Kind)
	require.Equal(t, "subject", m.Pages["row"].Children[0].Params["column"])
	require.Equal(t, map[string]any{"input": "version"}, m.Pages["row"].Children[0].Params["version"])
	require.Equal(t, "stat", m.Pages["tile"].Kind)
	require.Equal(t, "tps", m.Pages["tile"].Sources[0].Measure)
	// `report` and `compare` take the effective results: the declared page.
	require.Equal(t, "results", m.Pages["compare"].Key)
	require.Equal(t, m.Pages["results"], m.Pages["compare"])
	require.Equal(t, m.Pages["results"], m.Pages["report"])
	require.Equal(t, "card", m.Pages["card"].Kind)
	// `metrics` are the picks the Metrics tab of a run opens with: a recorded
	// name with its reading, or a whole expression.
	require.Equal(t, []abi.PickM{
		{Key: "rate", Name: "stroppy_tps", Fn: "rate", By: []string{"tx_name"}, Agg: "max"},
		{Key: "p95", Expr: "histogram_quantile(0.95, sum by (le) (rate(stroppy_iteration_duration_bucket[1m])))"},
	}, m.Metrics)
	require.Equal(t, []string{"warehouses", "hw_class"}, m.Ranks[0].CompareBy)
	require.Equal(t, "warehouses", m.Refusals[0].Field)
	// The run list reads the score and what each input is to it.
	require.Equal(t, "tpmc", m.Score)
	require.Equal(t, "PostgreSQL", m.System)
	facets := map[string]string{}
	for _, in := range m.Inputs {
		facets[in.Key] = in.Facet
	}
	require.Equal(t, map[string]string{"version": "system", "replicas": "topology", "warehouses": "scale", "warmup": "", "token": ""}, facets)
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"pack":{"kind":"test","name":"stroppy/postgres-tpcc"`)
}

func TestStand(t *testing.T) {
	t.Parallel()
	g := exec(t, tpccSrc)
	tpcc, _ := TestOf(g["tpcc"])
	thread := &starlark.Thread{Name: "stand"}
	rec := builtins.NewObject(abi.TInputs, "", starlark.StringDict{"replicas": starlark.MakeInt(2), "version": starlark.String("17"), "warehouses": starlark.MakeInt(100)}, nil, nil, abi.Position{})
	decls, err := starlark.Call(thread, tpcc.Stand, starlark.Tuple{rec, envOf(t, "yandex", "prod", "ru-central1", map[string]string{"ssd": "network-ssd"})}, nil)
	require.NoError(t, err)
	st, err := StandOf(decls)
	require.NoError(t, err)
	require.Len(t, st.Roles, 2)
	require.Equal(t, "runner", st.Roles[1].Key)
	require.True(t, st.Roles[1].Load)
	require.Equal(t, "/data", st.Roles[0].Disks[0].Mount)
	require.Len(t, st.Services, 2)
	require.Equal(t, "postgres", st.Services[0].Key)
	require.True(t, st.Services[0].On.First)
	require.Equal(t, []int{5432}, st.Services[0].Ports)
	require.Len(t, st.Jobs, 1)
	require.Equal(t, abi.Named{Kind: "service", Key: "postgres"}, st.Jobs[0].After[0])
	require.Len(t, st.Links, 2)
	require.Equal(t, abi.Named{Kind: "role", Key: "runner"}, st.Links[0].From)
	require.Len(t, st.Hosts, 1)
	require.Equal(t, "1", st.Hosts[0].Values["vm.swappiness"])
	require.Equal(t, "db", st.Hosts[0].On.Role.Key)
	require.Equal(t, []string{"db", "runner", "postgres", "exporter", "seed"}, st.Keys())
	require.Equal(t, "db", st.Service("exporter").On.Role.Key)
	url, err := st.Service("exporter").ScrapeURL()
	require.NoError(t, err)
	require.Equal(t, "http://127.0.0.1:9187/metrics", url)
	require.Nil(t, st.Role("nope"))
	require.Nil(t, st.Service("nope"))
	_, err = StandOf(listOf(intValue()))
	require.Error(t, err)
	_, err = StandOf(intValue())
	require.Error(t, err)
}

func intValue() starlark.Value { return starlark.MakeInt(1) }

func TestRefs(t *testing.T) {
	t.Parallel()
	g := exec(t, refsSrc)
	thread := &starlark.Thread{Name: "refs"}
	primary, ok := builtins.AsObject(g["primary"], abi.TService)
	require.True(t, ok)
	db, ok := builtins.AsObject(g["db"], abi.TRole)
	require.True(t, ok)
	require.ElementsMatch(t, []string{"all", "at", "count", "disks", "first", "generator", "instances", "key", "labels", "rest", "zone_spread"}, db.AttrNames())
	first := attr(t, db, "first")
	sel, err := starlark.Call(thread, first, nil, nil)
	require.NoError(t, err)
	selObj, ok := builtins.AsObject(sel, abi.TSelector)
	require.True(t, ok)
	require.True(t, selObj.Payload().(*abi.Selector).First)
	all, err := starlark.Call(thread, attr(t, db, "all"), nil, nil)
	require.NoError(t, err)
	allObj, ok := builtins.AsObject(all, abi.TSelector)
	require.True(t, ok)
	require.False(t, allObj.Payload().(*abi.Selector).First)
	rest, err := starlark.Call(thread, attr(t, db, "rest"), nil, nil)
	require.NoError(t, err)
	_, ok = builtins.AsObject(rest, abi.TSelector)
	require.True(t, ok)
	on := attr(t, primary, "on")
	ref, err := starlark.Call(thread, on, starlark.Tuple{sel}, nil)
	require.NoError(t, err)
	ip := attr(t, ref, "ip")
	require.Equal(t, "<lazy postgres.ip>", ip.String())
	endpoint := attr(t, ref, "endpoint")
	require.Equal(t, "<lazy postgres.endpoint>", endpoint.String())
	port, err := starlark.Call(thread, attr(t, ref, "port"), starlark.Tuple{starlark.MakeInt(5432)}, nil)
	require.NoError(t, err)
	require.Equal(t, "<lazy postgres.port>", port.String())
	_, err = starlark.Call(thread, attr(t, ref, "port"), nil, nil)
	require.Error(t, err)
	_, err = starlark.Call(thread, on, nil, nil)
	require.Error(t, err)
	_, err = starlark.Call(thread, on, starlark.Tuple{starlark.String("db")}, nil)
	require.ErrorContains(t, err, "want a role")

	restore := WithResolver(thread, fakeResolver{ip: "10.0.0.5"})
	require.NotNil(t, ResolverOf(thread))
	ref, err = starlark.Call(thread, on, starlark.Tuple{sel}, nil)
	require.NoError(t, err)
	require.Equal(t, `"10.0.0.5"`, attr(t, ref, "ip").String())
	port, err = starlark.Call(thread, attr(t, ref, "port"), starlark.Tuple{starlark.MakeInt(5432)}, nil)
	require.NoError(t, err)
	require.Equal(t, "5432", port.String())
	restore()
	require.Nil(t, ResolverOf(thread))

	lg := exec(t, refsSrc+"\nl = link(db, primary.on(db.first()))")["l"]
	st, err := StandOf(listOf(lg))
	require.NoError(t, err)
	require.Equal(t, abi.Link{
		From: abi.Named{Kind: "role", Key: "db"}, To: abi.Named{Kind: "ref", Key: "postgres"}, Protocol: "tcp",
	}, *st.Links[0])

	lg = exec(t, refsSrc+`
l = link(db, primary, protocol = "http", port = 8008, label = "health", local = True)`)["l"]
	st, err = StandOf(listOf(lg))
	require.NoError(t, err)
	require.Equal(t, abi.Link{
		From: abi.Named{Kind: "role", Key: "db"}, To: abi.Named{Kind: "service", Key: "postgres"},
		Protocol: "http", Port: 8008, Label: "health", Local: true,
	}, *st.Links[0])
}

// A program inside a container is an end of links of its own: it is dialed
// on its own port, not on the first of the service that runs it.
func TestALinkToAProcess(t *testing.T) {
	t.Parallel()

	link := exec(t, refsSrc+`
manager = process("manager", primary, 8008)
l = link(db, manager)`)["l"]
	st, err := StandOf(listOf(link))
	require.NoError(t, err)
	require.Equal(t, "manager", st.Links[0].To.Name())
	require.Equal(t, &abi.Process{Key: "manager", Service: "postgres", Port: 8008, Pos: st.Links[0].To.Process.Pos}, st.Links[0].To.Process)
	require.Equal(t, 8008, st.Links[0].Port)

	link = exec(t, refsSrc+`
l = link(process("manager", primary, 8008), primary, port = 5432, local = True)`)["l"]
	st, err = StandOf(listOf(link))
	require.NoError(t, err)
	require.Equal(t, "manager", st.Links[0].From.Name())
	require.Equal(t, "postgres", st.Links[0].To.Name())
}

type fakeResolver struct{ ip string }

func (f fakeResolver) InstanceIP(string, *abi.Selector) (string, error) { return f.ip, nil }

func (fakeResolver) Instances(string, *abi.Selector) ([]Instance, error) { return nil, nil }

func TestRoleInstancesResolveAtDeploy(t *testing.T) {
	t.Parallel()
	role := exec(t, `db = role("db")`)["db"]
	instances := attr(t, role, "instances")
	thread := &starlark.Thread{Name: "deployment"}
	empty, err := starlark.Call(thread, instances, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "[]", empty.String())
	defer WithResolver(thread, roleResolver{})()
	value, err := starlark.Call(thread, instances, nil, nil)
	require.NoError(t, err)
	list, ok := builtins.AsList(value)
	require.True(t, ok)
	require.Equal(t, 1, list.Len())
	require.Equal(t, starlark.String("192.0.2.1"), attr(t, list.Index(0), "ip"))
}

type roleResolver struct{ fakeResolver }

func (roleResolver) Instances(_ string, selector *abi.Selector) ([]Instance, error) {
	return []Instance{{IP: "192.0.2.1", Machine: &Machine{Name: "db-1"}, Role: selector.Role}}, nil
}

func TestServiceSSHIdentityDeclaration(t *testing.T) {
	t.Parallel()
	globals := exec(t, `db = role("db")
svc = service("svc", on=db, image="db", ssh_group="cluster", ssh_dir="/etc/cluster/ssh")`)
	obj, ok := builtins.AsObject(globals["svc"], abi.TService)
	require.True(t, ok)
	svc, err := builtins.PayloadAs[*abi.Service](obj)
	require.NoError(t, err)
	require.Equal(t, "cluster", svc.SSHGroup)
	require.Equal(t, "/etc/cluster/ssh", svc.SSHDir)
}

func TestTLSMembership(t *testing.T) {
	t.Parallel()
	globals := exec(t, `db = role("db")
svc = service("svc", on=db, image="db", tls=tls("cluster", "/certs"))
init = job("init", on=db, image="db", cmd=["true"], tls=tls("cluster", "/certs", user="root"))`)
	svcObj, ok := builtins.AsObject(globals["svc"], abi.TService)
	require.True(t, ok)
	svc, err := builtins.PayloadAs[*abi.Service](svcObj)
	require.NoError(t, err)
	require.Equal(t, abi.TLS{Group: "cluster", Dir: "/certs"}, svc.TLS)
	jobObj, ok := builtins.AsObject(globals["init"], abi.TJob)
	require.True(t, ok)
	job, err := builtins.PayloadAs[*abi.Job](jobObj)
	require.NoError(t, err)
	require.Equal(t, abi.TLS{Group: "cluster", Dir: "/certs", User: "root"}, job.TLS)
}

func TestLazy(t *testing.T) {
	t.Parallel()
	lz := &Lazy{ref: &Ref{Service: "x"}, attr: "ip"}
	_, err := lz.Hash()
	require.Error(t, err)
	require.True(t, bool(lz.Truth()))
	require.Equal(t, "lazy", lz.Type())
	lz.Freeze()
}

func TestErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, want string
	}{
		{"pack name", `pack(name = "nope", version = "1.0.0", abi = 1)`, "want owner/name"},
		{"pack deps", `pack(name = "a/b", version = "1.0.0", abi = 1, deps = {"x@v0": "1.0.0"})`, "want owner/name@vN"},
		{"pack dep version", `pack(name = "a/b", version = "1.0.0", abi = 1, deps = {"a/b@v0": "1.0"})`, `version "1.0"`},
		{"pack deps type", `pack(name = "a/b", version = "1.0.0", abi = 1, deps = "x")`, "deps: got string"},
		{"measure result without series", `m = measure("m", unit = "x", better = "higher", result = last(over = step("s")))`, "result needs a series"},
		{"alert both", `alert("a", measure("m", unit = "x", better = "higher"), above = 1, below = 1)`, "exactly one of above or below"},
		{"alert none", `alert("a", measure("m", unit = "x", better = "higher"))`, "exactly one of above or below"},
		{"role size", `role("db", size = "m")`, `unexpected keyword argument "size"`},
		{"role mem", `role("db", mem = "highcpu")`, `unexpected keyword argument "mem"`},
		{"role labels", `role("db", labels = {"a": 1})`, "want str"},
		{"service on type", `service("s", on = "db", image = "x")`, "want role | selector"},
		{"service port", "db = role(\"db\")\nservice(\"s\", on = db, image = \"x\", ports = [70000])", "want 1..65535"},
		{"service after", "db = role(\"db\")\nservice(\"s\", on = db, image = \"x\", after = [db])", "want service | job"},
		{"pick without a source", `pick("a")`, "exactly one of name or expr"},
		{"pick with both sources", `pick("a", name = "x", expr = "y")`, "exactly one of name or expr"},
		{"pick split by with an expression", `pick("a", expr = "y", by = ["tx"])`, "by takes a name"},
		{"pick read as rate with an expression", `pick("a", expr = "y", fn = "rate")`, "fn takes a name"},
		{"pick aggregated with an expression", `pick("a", expr = "y", agg = "max")`, "agg takes a name"},
		{"service scrape", "db = role(\"db\")\nservice(\"s\", on = db, image = \"x\", scrape = \"metrics\")", "scrape \"metrics\": want :port/path or /path"},
		{"service scrape portless", "db = role(\"db\")\nservice(\"s\", on = db, image = \"x\", scrape = \"/metrics\")", "scrape \"/metrics\": the service has no port"},
		{"choice empty", `input.choice("c", [])`, "at least one"},
		{"choice type", `input.choice("c", 5)`, "got int, want list[str]"},
		{"tabs shape", `tabs(column("k"))`, "want (str, widget)"},
		{"minutes string", `minutes("5")`, "want number"},
		{"link end", `link("a", "b")`, "want role | service"},
		{"link port", `link(role("a"), role("b"), port = 70000)`, "want 1..65535"},
		{"process port", "db = role(\"db\")\nprocess(\"p\", service(\"s\", on = db, image = \"x\"), 0)", "want 1..65535"},
		{"process owner", `process("p", role("db"), 80)`, "want service"},
		{"tls group", `tls("Bad-Group", "/certs")`, "a TLS group and user are keys"},
		{"tls dir", `tls("g", "certs")`, "container path is absolute"},
		{"tls user", `tls("g", "/certs", user = "Root")`, "a TLS group and user are keys"},
		{"tls value", "db = role(\"db\")\nservice(\"s\", on = db, image = \"x\", tls = \"g\")", "want tls"},
		{"fmt params", `fmt("k", x = column("c"))`, "want an input, measure"},
		{"kv fields", `kv({"a": "b"})`, "got string, want source"},
		{"test steps", `test("stroppy/postgres-tpcc", "0.1.0", inputs = [], stand = role, run = role, steps = [role("db")])`, "steps"},
		{"score not a measure", `test("stroppy/postgres-tpcc", "0.1.0", inputs = [], stand = role, run = role, score = role("db"))`, "score: got"},
		{
			"score not among the measures",
			"m = measure(\"m\", unit = \"x\", better = \"higher\")\ntest(\"acme/t\", \"0.1.0\", inputs = [], stand = role, run = role, score = m)",
			`score "m": the score is not among the test's measures`,
		},
		{
			"score named twice",
			"m = measure(\"m\", unit = \"x\", better = \"higher\")\ntest(\"acme/t\", \"0.1.0\", inputs = [], stand = role, run = role, measures = [m], score = [m, m])",
			`score "m": the score is named twice`,
		},
		{"facet unknown", `input.int("w", facet = "size")`, "facet"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "e"}, "e.star", tc.src, predeclared(t))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestWidgets(t *testing.T) {
	t.Parallel()
	g := exec(t, `
c = column("ops")
v = var("tx", label = "tx")
w = tabs(("a", stat(metric("m"))), ("b", grid(text("hello"), code("print 1"), code(metric("m")), logs("error"), steps(), bargauge(metric("m"), unit = "reqps", thresholds = [[1, "red"]]), bar(metric("m")), histogram(metric("m")), heatmap(metric("m")), state_timeline(metric("m")), percentiles(metric("m")), sparkline(metric("m")), vega({"mark": "bar"}, metric("m")), kv({"a": metric("m")}), file_link(file("f")), text("t"))))
t = table(metric("m"), sort = "count", columns = ["name"])
k = checks(metric("m"), ok = cel("status == 'passed'"), label = "name")
ch = chart(metric("a"), metric("b"))
g2 = grid(stat(metric("m")), cols = 2)
`)
	tree, err := WidgetOf(g["c"])
	require.NoError(t, err)
	require.Equal(t, "column", tree.Kind)
	tree, err = WidgetOf(g["v"])
	require.NoError(t, err)
	require.Equal(t, "var", tree.Kind)
	require.Equal(t, "tx", tree.Key)
	tree, err = WidgetOf(g["w"])
	require.NoError(t, err)
	require.Len(t, tree.Tabs, 2)
	require.Equal(t, "b", tree.Tabs[1].Key)
	grid := tree.Tabs[1].Widget
	require.Len(t, grid.Children, 16)
	require.Equal(t, "reqps", grid.Children[5].Field["unit"])
	require.Equal(t, []any{[]any{int64(1), "red"}}, grid.Children[5].Field["thresholds"])
	require.Equal(t, map[string]any{"mark": "bar"}, grid.Children[12].Params["spec"])
	require.Equal(t, "m", grid.Children[12].Sources[0].Expr)
	require.Len(t, byKind(grid, "kv").Tabs, 1)
	require.Equal(t, "f", byKind(grid, "file_link").Params["file"])
	require.Equal(t, "print 1", grid.Children[1].Params["content"])
	require.Equal(t, "m", grid.Children[2].Sources[0].Expr)
	tree, err = WidgetOf(g["t"])
	require.NoError(t, err)
	require.Equal(t, []string{"name"}, tree.Params["columns"])
	require.Equal(t, "count", tree.Params["sort"])
	tree, err = WidgetOf(g["k"])
	require.NoError(t, err)
	require.Equal(t, "status == 'passed'", tree.Params["ok"])
	require.Equal(t, "name", tree.Params["label"])
	tree, err = WidgetOf(g["ch"])
	require.NoError(t, err)
	require.Len(t, tree.Sources, 2)
	tree, err = WidgetOf(g["g2"])
	require.NoError(t, err)
	require.Equal(t, 2, tree.Params["cols"])
	_, err = WidgetOf(intValue())
	require.Error(t, err)
	_, err = WidgetOf(listOf(intValue()))
	require.Error(t, err)
	w, err := WidgetOf(listOf())
	require.NoError(t, err)
	require.Equal(t, "grid", w.Kind)
}

// benchEval evaluates tpccSrc for a benchmark and returns its built test.
func benchEval(b *testing.B) *abi.Test {
	b.Helper()
	thread := &starlark.Thread{Name: "b"}
	var m *abi.Manifest
	defer WithManifest(thread, &m)()
	g, err := starlark.ExecFileOptions(testDialect(), thread, "tpcc.star", tpccSrc, predeclared(b))
	if err != nil {
		b.Fatal(err)
	}
	tpcc, _ := TestOf(g["tpcc"])
	tpcc.Pack = m
	if tpcc.Pack == nil {
		b.Fatal("no manifest")
	}
	return tpcc
}

// byKind finds the first child of a kind.
func byKind(w *abi.Widget, kind string) *abi.Widget {
	for _, c := range w.Children {
		if c.Kind == kind {
			return c
		}
	}
	return nil
}

func BenchmarkManifestOf(b *testing.B) {
	tpcc := benchEval(b)
	if err := BuildSchema(tpcc); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := ManifestOf(tpcc); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStandOf(b *testing.B) {
	tpcc := benchEval(b)
	thread := &starlark.Thread{Name: "b"}
	rec := builtins.NewObject(abi.TInputs, "", starlark.StringDict{"replicas": starlark.MakeInt(2), "version": starlark.String("17"), "warehouses": starlark.MakeInt(100)}, nil, nil, abi.Position{})
	decls, err := starlark.Call(thread, tpcc.Stand, starlark.Tuple{rec, envOf(b, "yandex", "prod", "", nil)}, nil)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := StandOf(decls); err != nil {
			b.Fatal(err)
		}
	}
}

// envOf builds the reference env for a test.
func envOf(tb testing.TB, provider, profile, region string, classes map[string]string) starlark.Value {
	tb.Helper()
	v, err := Env(provider, profile, region, "", classes, nil)
	require.NoError(tb, err)
	return v
}

// A Starlark string reads as itself; a number as its digits.
func TestText(t *testing.T) {
	t.Parallel()

	require.Equal(t, "plain", Text(starlark.String("plain")))
	require.Equal(t, "42", Text(starlark.MakeInt(42)))
}

func TestRoleAtSelectsOneMachine(t *testing.T) {
	t.Parallel()
	globals := exec(t, `db = role("db", count=3)
member = service("member", on=db.at(1), image="db")
cluster = service("cluster", on=db, image="db")`)
	machines := map[string][]starlark.Value{"db": {starlark.String("one"), starlark.String("two"), starlark.String("three")}}
	for name, want := range map[string][]starlark.Value{"member": {starlark.String("two")}, "cluster": machines["db"]} {
		obj, ok := builtins.AsObject(globals[name], abi.TService)
		require.True(t, ok)
		svc, err := builtins.PayloadAs[*abi.Service](obj)
		require.NoError(t, err)
		require.Equal(t, want, SelectMachines(machines, svc.On), name)
	}
}

// A role declared without a count is one machine, and says so when read.
func TestRoleCountDefault(t *testing.T) {
	t.Parallel()

	g := exec(t, `
one = role("one").count
three = role("three", count = 3).count
`)
	require.Equal(t, starlark.MakeInt(1), g["one"])
	require.Equal(t, starlark.MakeInt(3), g["three"])
}

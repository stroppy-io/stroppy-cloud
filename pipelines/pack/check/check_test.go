package check

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

// base is a valid package: no diagnostics.
const base = `
pack(name = "stroppy/x", version = "0.1.0", abi = 1, exports = ["x.star"], locales = "locales")
warehouses = input.int("warehouses", min = 1, default = 10)
warmup = input.duration("warmup", default = minutes(5))
s_load = step("load", expected = lambda i: seconds(i.warehouses))
s_run = step("run")
tps = measure("tps", unit = "reqps", better = "higher", series = metric("sum(rate(x[5m]))"), result = avg(over = s_run))
tpmc = measure("tpmc", unit = "tpmC", better = "higher")
lag = alert("lag", tps, above = 5)
report = file("report")
broken = failure("broken", params = ["check"])
small = refusal("small", field = warehouses, params = ["need_gb"])
subj = column("subj")
def stand(i, env):
    db = role("db", count = 1)
    svc = service("svc", on = db, image = "x:" + env.provider)
    return [db, svc, link(db, svc)]
def can_start(i, st):
    if st.db.count < 1:
        refuse(small, need_gb = 1)
def run(ctx, i, st):
    ctx.step(s_load)
    ctx.fail(broken, check = "c")
    ctx.log.info(fmt("done", warehouses = warehouses))
x = test("x",
    inputs = [warehouses, warmup], stand = stand, can_start = can_start, steps = [s_load, s_run],
    measures = [tps, tpmc], alerts = [lag], files = [report], failures = [broken], refusals = [small], run = run,
    pages = pages(row = {subj: fmt("subj", warehouses = warehouses)}, results = section("res", checks(report.at("$.c[?(@.ok != 'x')]"), ok = cel("ok == 'yes'")), table(log_counts("error | stats count() by (role)")))),
    ranks = [rank("best", tpmc, compare_by = [warehouses])])
`

var texts = []string{
	"tests.x", "inputs.warehouses", "inputs.warmup", "steps.load", "steps.run", "measures.tps", "measures.tpmc",
	"alerts.lag", "files.report", "failures.broken", "refusals.small", "ranks.best", "columns.subj", "sections.res", "texts.done", "texts.subj",
}

func locales() map[string]map[string]string {
	out := map[string]map[string]string{"en": {}, "ru": {}}
	for _, k := range texts {
		out["en"][k] = "text"
		out["ru"][k] = "text"
	}
	out["en"]["texts.done"] = "done {warehouses}"
	out["ru"]["texts.done"] = "готово {warehouses}"
	out["en"]["texts.subj"] = "subj {warehouses}"
	out["ru"]["texts.subj"] = "субъект {warehouses}"
	return out
}

func predeclared(b testing.TB) starlark.StringDict {
	b.Helper()
	mods, err := builtins.Modules(abi.Default(), decl.Impls(), abi.ModPack, abi.ModTest, abi.ModStand, abi.ModSource, abi.ModUI)
	require.NoError(b, err)
	pre := builtins.Predeclared()
	for k, v := range mods {
		pre[k] = v
	}
	return pre
}

// evaluate runs the package and assembles the check input.
func evaluate(t *testing.T, src string, preRelease bool, withStand bool) Input {
	t.Helper()
	thread := &starlark.Thread{Name: "x"}
	var m *abi.Manifest
	defer decl.WithManifest(thread, &m)()
	g, err := starlark.ExecFile(thread, "x.star", src, predeclared(t))
	require.NoError(t, err)
	test, ok := decl.TestOf(g["x"])
	require.True(t, ok)
	test.Pack = m
	require.NoError(t, decl.BuildSchema(test))
	in := Input{Test: test, Sources: map[string]string{"x.star": src}, Locales: locales(), PreRelease: preRelease}
	if test.Stand != nil && withStand {
		def, err := decl.Defaults(test)
		require.NoError(t, err)
		baked, vr, err := decl.Validate(test, def)
		require.NoError(t, err)
		require.Empty(t, vr.GetErrors())
		i, err := decl.Record(baked)
		require.NoError(t, err)
		rec := builtins.NewObject(abi.TI, "", i, nil, nil, abi.Position{})
		st, err := starlark.Call(thread, test.Stand, starlark.Tuple{rec, envOf(t, "yandex", "p", "", nil)}, nil)
		require.NoError(t, err)
		in.Stand, err = decl.StandOf(st)
		require.NoError(t, err)
	}
	return in
}

func codes(diags []Diagnostic) []string {
	out := make([]string, 0, len(diags))
	for _, d := range diags {
		out = append(out, d.Code)
	}
	return out
}

func TestValidPackage(t *testing.T) {
	t.Parallel()
	in := evaluate(t, base, false, true)
	require.Empty(t, Run(in))
}

func TestEachCheckRejects(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		old     string
		new     string
		mut     func(in *Input)
		pre     bool
		code    string
		sev     string
		old2    string
		new2    string
		noStand bool
	}{
		{name: "duplicate key", old: `s_run = step("run")`, new: `s_run = step("load")`, mut: nil, pre: false, code: CodeKeyDuplicate, sev: SevError},
		{name: "bad key", old: `s_run = step("run")`, new: `s_run = step("Run it")`, mut: nil, pre: false, code: CodeKeyInvalid, sev: SevError},
		{name: "reserved stand key", old: `svc = service("svc", on = db, image = "x:" + env.provider)`, new: `svc = service("links", on = db, image = "x")`, mut: nil, pre: false, code: CodeKeyReserved, sev: SevError},
		{name: "not in test", old: "def run(ctx, i, st):\n    ctx.step(s_load)\n", new: "extra = step(\"extra\")\ndef run(ctx, i, st):\n    ctx.step(s_load)\n    ctx.step(extra)\n", mut: nil, pre: false, code: CodeNotInTest, sev: SevError},
		{name: "stand object not returned", old: "    return [db, svc, link(db, svc)]", new: "    return [db, link(db, svc)]", mut: nil, pre: false, code: CodeNotInTest, sev: SevError},
		{name: "passed twice", old: `steps = [s_load, s_run]`, new: `steps = [s_load, s_run, s_load]`, mut: nil, pre: false, code: CodePassedTwice, sev: SevError},
		{name: "name mismatch", old: `lag = alert("lag", tps, above = 5)`, new: `alarm = alert("lag", tps, above = 5)`, code: CodeNameKeyMismatch, sev: SevWarning, old2: `alerts = [lag]`, new2: `alerts = [alarm]`},
		{name: "bad metrics", old: `metric("sum(rate(x[5m]))")`, new: `metric("sum(rate(x[5m])")`, mut: nil, pre: false, code: CodeQueryInvalid, sev: SevError},
		{name: "bad cel", old: `cel("ok == 'yes'")`, new: `cel("ok == ")`, mut: nil, pre: false, code: CodeQueryInvalid, sev: SevError},
		{name: "cel with undeclared names parses", old: `cel("ok == 'yes'")`, new: `cel("status == 'passed' && run.x < 2")`, mut: nil, pre: false, code: "", sev: ""},
		{name: "bad logsql", old: `log_counts("error | stats count() by (role)")`, new: `log_counts("error | nosuch count()")`, mut: nil, pre: false, code: CodeQueryInvalid, sev: SevError},
		{name: "fail params", old: `ctx.fail(broken, check = "c")`, new: `ctx.fail(broken, wrong = "c")`, mut: nil, pre: false, code: CodeParamsMismatch, sev: SevError},
		{name: "refuse params", old: `refuse(small, need_gb = 1)`, new: `refuse(small, need_gb = 1, extra = 2)`, mut: nil, pre: false, code: CodeParamsMismatch, sev: SevError},
		{name: "fmt params", old: `fmt("done", warehouses = warehouses)`, new: `fmt("done", w = warehouses)`, mut: nil, pre: false, code: CodeParamsMismatch, sev: SevError},
		{name: "input field", old: `lambda i: seconds(i.warehouses)`, new: `lambda i: seconds(i.warehouse)`, mut: nil, pre: false, code: CodeFieldUnknown, sev: SevError},
		{name: "st field", old: `if st.db.count < 1:`, new: `if st.nope:`, mut: nil, pre: false, code: CodeFieldUnknown, sev: SevError},
		{name: "env field", old: `image = "x:" + env.provider)`, new: `image = "x:" + env.provider + env.nope)`, code: CodeFieldUnknown, sev: SevError, noStand: true},
		{name: "pause in release", old: `ctx.log.info(fmt("done", warehouses = warehouses))`, new: `ctx.pause("why")`, mut: nil, pre: false, code: CodePauseInRelease, sev: SevError},
		{name: "test key is an input key", old: `warehouses = input.int("warehouses", min = 1, default = 10)`, new: `warehouses = input.int("x", min = 1, default = 10)`, mut: nil, pre: false, code: CodeKeyInvalid, sev: SevError},
		{name: "missing text", old: "", new: "", mut: func(in *Input) { delete(in.Locales["ru"], "steps.load") }, pre: false, code: CodeTextMissing, sev: SevError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := base
			if tc.old != "" {
				require.Contains(t, src, tc.old)
				src = replaceOnce(src, tc.old, tc.new)
			}
			if tc.old2 != "" {
				src = replaceOnce(src, tc.old2, tc.new2)
			}
			in := evaluate(t, src, tc.pre, !tc.noStand)
			if tc.mut != nil {
				tc.mut(&in)
			}
			diags := Run(in)
			if tc.code == "" {
				require.Empty(t, diags)
				return
			}
			require.Contains(t, codes(diags), tc.code, "%v", diags)
			for _, d := range diags {
				if d.Code == tc.code {
					require.Equal(t, tc.sev, d.Severity)
					require.Equal(t, "x.star", d.File)
					require.Positive(t, d.Line)
				}
			}
		})
	}
}

func replaceOnce(s, old, new string) string {
	idx := indexOf(s, old)
	if idx < 0 {
		panic("not found: " + old)
	}
	return s[:idx] + new + s[idx+len(old):]
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestPauseAllowedInPreRelease(t *testing.T) {
	t.Parallel()
	src := replaceOnce(base, `ctx.log.info(fmt("done", warehouses = warehouses))`, `ctx.pause("why")`)
	for _, d := range Run(evaluate(t, src, true, true)) {
		require.NotEqual(t, CodePauseInRelease, d.Code)
	}
}

func TestPrefixed(t *testing.T) {
	t.Parallel()
	require.True(t, prefixed("s_load", "load"))
	require.True(t, prefixed("in_size", "size"))
	require.False(t, prefixed("storage", "load"))
	require.False(t, prefixed("steps_load", "load"))
	require.False(t, prefixed("load", "load"))
	require.False(t, prefixed("_load", "load"))
}

func TestExpressions(t *testing.T) {
	t.Parallel()
	require.NoError(t, validCEL("status == 'passed' && root.a < 2"))
	require.Error(t, validCEL("(a"))
	require.Error(t, validCEL("a ==("))
	require.NoError(t, validLogsQL("error"))
	require.NoError(t, validLogsQL(`{job="x"} | stats count() as c by (role) | sort by (c) desc | limit 10`))
	require.ErrorContains(t, validLogsQL("error | nosuch()"), "unknown pipe function")
	require.ErrorContains(t, validLogsQL(`error | stats count() by (role`), "unbalanced")
	require.ErrorContains(t, validLogsQL(`"unterminated`), "unterminated")
	require.ErrorContains(t, validLogsQL(""), "empty query")
	require.NoError(t, validLogsQL("| stats count()"))
	_, err := splitStages("a ) b")
	require.Error(t, err)
	_, err = splitStages("x | (")
	require.Error(t, err)
	require.NoError(t, balanced(`("a")`))
	require.Error(t, balanced(`("a`))
	require.Error(t, balanced(`"a`))
}

func TestDiagnosticString(t *testing.T) {
	t.Parallel()
	d := Diagnostic{Severity: SevError, Code: CodeQueryInvalid, File: "f.star", Line: 3, Col: 2, Message: "m"}
	require.Equal(t, "f.star:3:2: query_invalid: m", d.String())
	require.Len(t, Codes, 16)
}

func BenchmarkRun(b *testing.B) {
	thread := &starlark.Thread{Name: "x"}
	var m *abi.Manifest
	defer decl.WithManifest(thread, &m)()
	g, err := starlark.ExecFile(thread, "x.star", base, predeclared(b))
	if err != nil {
		b.Fatal(err)
	}
	test, _ := decl.TestOf(g["x"])
	test.Pack = m
	if err := decl.BuildSchema(test); err != nil {
		b.Fatal(err)
	}
	in := Input{Test: test, Sources: map[string]string{"x.star": base}, Locales: locales()}
	for b.Loop() {
		if diags := Run(in); len(diags) != 0 {
			b.Fatal(diags)
		}
	}
}

// envOf builds the reference env for a test.
func envOf(t testing.TB, provider, profile, region string, classes map[string]string) starlark.Value {
	t.Helper()
	v, err := decl.Env(provider, profile, region, classes)
	require.NoError(t, err)
	return v
}

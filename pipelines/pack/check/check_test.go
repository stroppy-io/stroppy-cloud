package check

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

// base is a valid package: no diagnostics.
const base = `
pack(name = "stroppy/x", version = "0.1.0", abi = 1, locales = "locales")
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
    vcpu = env.machine("db").vcpu or 1
    svc = service("svc", on = db, image = "x:" + env.provider)
    return [db, svc, link(db, svc)]
def can_start(i, st):
    if st.db.count < 1:
        refuse(small, need_gb = 1)
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_load)
    ctx.fail(broken, check = "c")
    ctx.log.info(fmt("done", warehouses = warehouses))
x = test("stroppy/x", "0.1.0", inputs = [warehouses, warmup], stand = stand, can_start = can_start, steps = [s_load, s_run],
    measures = [tps, tpmc], alerts = [lag], files = [report], failures = [broken], refusals = [small], run = run,
    pages = pages(row = {subj: fmt("subj", warehouses = warehouses)}, results = section("res", checks(report.at("$.c[?(@.ok != 'x')]"), ok = cel("ok == 'yes'")), table(log_counts("error | stats by (role) count()")))),
    ranks = [rank("best", tpmc, compare_by = [warehouses])],
    metrics = [pick("rate", name = "x", fn = "rate", by = ["tx"]), pick("p95", expr = "histogram_quantile(0.95, sum by (le) (rate(x_bucket[5m])))")])
`

var texts = []string{
	"title", "inputs.warehouses", "inputs.warmup", "steps.load", "steps.run", "measures.tps", "measures.tpmc",
	"alerts.lag", "files.report", "failures.broken", "refusals.small", "ranks.best", "metrics.rate", "metrics.p95",
	"columns.subj", "sections.res", "texts.done", "texts.subj",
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

func predeclared(tb testing.TB) starlark.StringDict {
	tb.Helper()
	mods, err := builtins.Modules(abi.Default(), decl.Impls(), abi.ModPack, abi.ModTest, abi.ModStand, abi.ModSource, abi.ModUI)
	require.NoError(tb, err)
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
	g, err := starlark.ExecFileOptions(Dialect(), thread, "x.star", src, predeclared(t))
	require.NoError(t, err)
	test, ok := decl.TestOf(g["x"])
	require.True(t, ok)
	test.Pack = m
	require.NoError(t, decl.BuildSchema(test))
	// VictoriaLogs accepts every logs query of the base unless a case
	// scripts its own validator.
	in := Input{Test: test, Sources: map[string]string{"x.star": src}, Locales: locales(), PreRelease: preRelease, LogsQL: acceptingLogsQL{}}
	if test.Stand != nil && withStand {
		def, err := decl.Defaults(test)
		require.NoError(t, err)
		baked, vr, err := decl.Validate(test, def)
		require.NoError(t, err)
		require.Empty(t, vr.GetErrors())
		i, err := decl.Record(test, baked)
		require.NoError(t, err)
		rec := builtins.NewObject(abi.TInputs, "", i, nil, nil, abi.Position{})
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
	require.Empty(t, Run(context.Background(), in))
}

func TestHelperPassesDeclaredInputs(t *testing.T) {
	t.Parallel()
	definitions, test, found := strings.Cut(base, "x = test(")
	require.True(t, found)
	test = strings.Replace(test, "inputs = [warehouses, warmup]", "inputs = arguments", 1)
	body := strings.TrimSuffix("return test("+test, "\n")
	src := definitions + "def make_test(arguments):\n    " + strings.ReplaceAll(body, "\n", "\n    ") + "\nx = make_test([warehouses, warmup])\n"
	require.Empty(t, Run(t.Context(), evaluate(t, src, false, true)))
}

func TestStandReturnsConcatenatedLists(t *testing.T) {
	t.Parallel()
	src := replaceOnce(t, base, "return [db, svc, link(db, svc)]", "return [link(db, svc)] + ([db] + [svc])")
	require.Empty(t, Run(t.Context(), evaluate(t, src, false, true)))
}

func TestStandReturnsWhatAFunctionPutsTogether(t *testing.T) {
	t.Parallel()

	src := replaceOnce(t, base, "return [db, svc, link(db, svc)]", "return assemble([db, svc], [link(db, svc)])")
	src = replaceOnce(t, src, "def stand(", "def assemble(parts, links):\n    return parts + links\n\ndef stand(")

	// An input without a default keeps the stand from being evaluated.
	require.Empty(t, Run(t.Context(), evaluate(t, src, false, false)))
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
		{name: "not in test", old: "def run(ctx, i, st):\n    ctx.sleep(seconds(0), step = s_load)\n", new: "extra = step(\"extra\")\ndef run(ctx, i, st):\n    ctx.sleep(seconds(0), step = s_load)\n    ctx.sleep(seconds(0), step = extra)\n", mut: nil, pre: false, code: CodeNotInTest, sev: SevError},
		{name: "stand object not returned", old: "    return [db, svc, link(db, svc)]", new: "    return [db, link(db, svc)]", mut: nil, pre: false, code: CodeNotInTest, sev: SevError},
		{name: "passed twice", old: `steps = [s_load, s_run]`, new: `steps = [s_load, s_run, s_load]`, mut: nil, pre: false, code: CodePassedTwice, sev: SevError},
		{name: "name mismatch", old: `lag = alert("lag", tps, above = 5)`, new: `alarm = alert("lag", tps, above = 5)`, code: CodeNameKeyMismatch, sev: SevWarning, old2: `alerts = [lag]`, new2: `alerts = [alarm]`},
		{name: "bad metrics", old: `metric("sum(rate(x[5m]))")`, new: `metric("sum(rate(x[5m])")`, mut: nil, pre: false, code: CodeQueryInvalid, sev: SevError},
		{name: "bad pick expression", old: `pick("p95", expr = "histogram_quantile(0.95, sum by (le) (rate(x_bucket[5m])))")`, new: `pick("p95", expr = "histogram_quantile(0.95, sum by (le) (rate(x_bucket[5m]))")`, mut: nil, pre: false, code: CodeQueryInvalid, sev: SevError},
		{name: "duplicate pick key", old: `pick("p95", expr = "histogram_quantile(0.95, sum by (le) (rate(x_bucket[5m])))")`, new: `pick("rate", expr = "x")`, mut: nil, pre: false, code: CodeKeyDuplicate, sev: SevError},
		{name: "missing pick text", old: "", new: "", mut: func(in *Input) { delete(in.Locales["ru"], "metrics.p95") }, pre: false, code: CodeTextMissing, sev: SevError},
		{name: "bad cel", old: `cel("ok == 'yes'")`, new: `cel("ok == ")`, mut: nil, pre: false, code: CodeQueryInvalid, sev: SevError},
		{name: "cel with undeclared names parses", old: `cel("ok == 'yes'")`, new: `cel("status == 'passed' && run.x < 2")`, mut: nil, pre: false, code: "", sev: ""},
		{name: "a page source reads inputs, run and status", old: `fmt("subj", warehouses = warehouses)`, new: `fmt("subj", warehouses = cel("string(inputs.warehouses) + run.status + status"))`, mut: nil, pre: false, code: "", sev: ""},
		{name: "a page source naming what the page has not", old: `fmt("subj", warehouses = warehouses)`, new: `fmt("subj", warehouses = cel("root.warehouses"))`, mut: nil, pre: false, code: CodeQueryInvalid, sev: SevError},
		{name: "bad logsql", old: `log_counts("error | stats by (role) count()")`, new: `log_counts("error | nosuch count()")`, mut: func(in *Input) { in.LogsQL = refusingLogsQL{} }, pre: false, code: CodeQueryInvalid, sev: SevError},
		{name: "fail params", old: `ctx.fail(broken, check = "c")`, new: `ctx.fail(broken, wrong = "c")`, mut: nil, pre: false, code: CodeParamsMismatch, sev: SevError},
		{name: "refuse params", old: `refuse(small, need_gb = 1)`, new: `refuse(small, need_gb = 1, extra = 2)`, mut: nil, pre: false, code: CodeParamsMismatch, sev: SevError},
		{name: "fmt params", old: `fmt("done", warehouses = warehouses)`, new: `fmt("done", w = warehouses)`, mut: nil, pre: false, code: CodeParamsMismatch, sev: SevError},
		{name: "input field", old: `lambda i: seconds(i.warehouses)`, new: `lambda i: seconds(i.warehouse)`, mut: nil, pre: false, code: CodeFieldUnknown, sev: SevError},
		{name: "st field", old: `if st.db.count < 1:`, new: `if st.nope:`, mut: nil, pre: false, code: CodeFieldUnknown, sev: SevError},
		{name: "env field", old: `image = "x:" + env.provider)`, new: `image = "x:" + env.provider + env.nope)`, code: CodeFieldUnknown, sev: SevError, noStand: true},
		{name: "missing title", mut: func(in *Input) { delete(in.Locales["ru"], TextTitle) }, code: CodeTextMissing, sev: SevError},
		{name: "missing text", old: "", new: "", mut: func(in *Input) { delete(in.Locales["ru"], "steps.load") }, pre: false, code: CodeTextMissing, sev: SevError},
		{name: "missing nested input text", old: `warmup = input.duration("warmup", default = minutes(5))`, new: `warmup = input.object("warmup", fields = [input.int("vus", default = 1)])`, code: CodeTextMissing, sev: SevError},
		{name: "missing group text", old: `warmup = input.duration("warmup", default = minutes(5))`, new: `warmup = input.duration("warmup", default = minutes(5), group = "load")`, code: CodeTextMissing, sev: SevError},
		{name: "missing field rule text", old: `warmup = input.duration("warmup", default = minutes(5))`, new: `warmup = input.duration("warmup", default = minutes(5), rules = [rule("true", "short")])`, code: CodeTextMissing, sev: SevError},
		{name: "nested texts present", old: `warmup = input.duration("warmup", default = minutes(5))`, new: `warmup = input.object("warmup", group = "load", fields = [input.int("vus", default = 1, rules = [rule("this > 0", "short")])])`, mut: func(in *Input) {
			for _, lang := range []string{"en", "ru"} {
				for _, k := range []string{"inputs.warmup.vus", "groups.load", "rules.short"} {
					in.Locales[lang][k] = "text"
				}
			}
		}, code: "", sev: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := base
			if tc.old != "" {
				require.Contains(t, src, tc.old)
				src = replaceOnce(t, src, tc.old, tc.new)
			}
			if tc.old2 != "" {
				src = replaceOnce(t, src, tc.old2, tc.new2)
			}
			in := evaluate(t, src, tc.pre, !tc.noStand)
			if tc.mut != nil {
				tc.mut(&in)
			}
			diags := Run(context.Background(), in)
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

func replaceOnce(tb testing.TB, s, old, replacement string) string {
	tb.Helper()

	idx := indexOf(s, old)
	if idx < 0 {
		require.FailNowf(tb, "replaceOnce", "not found: %s", old)
	}

	return s[:idx] + replacement + s[idx+len(old):]
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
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
}

// acceptingLogsQL is a VictoriaLogs that parses everything.
type acceptingLogsQL struct{}

func (acceptingLogsQL) ValidateLogsQL(context.Context, string) error { return nil }

// refusingLogsQL is a VictoriaLogs that refuses every query it cannot parse.
type refusingLogsQL struct{}

func (refusingLogsQL) ValidateLogsQL(context.Context, string) error {
	return LogsQLInvalidError{Message: `cannot parse "nosuch"`}
}

// scriptedLogsQL is a validator with one scripted answer.
type scriptedLogsQL struct {
	err error
}

func (s scriptedLogsQL) ValidateLogsQL(context.Context, string) error { return s.err }

// A logs query goes to VictoriaLogs: its refusal is the diagnostic, an
// instance that cannot answer (or none) leaves the query unchecked, never
// silently.
func TestLogsQueries(t *testing.T) {
	t.Parallel()

	pos := abi.Position{File: "x.star", Line: 3, Col: 5}
	const expr = `{job="x"} | stats count()`
	cases := []struct {
		name    string
		logs    LogsQL
		expr    string
		sev     string
		message string
		param   string
	}{
		{name: "a valid query", logs: scriptedLogsQL{}, expr: expr},
		{
			name: "VictoriaLogs' message", logs: scriptedLogsQL{err: LogsQLInvalidError{Message: `cannot parse "stats"`}},
			expr: expr, sev: SevError, message: `logs query: invalid LogsQL: cannot parse "stats"`,
		},
		{
			name: "unreachable", logs: scriptedLogsQL{err: LogsQLUnreachableError{Cause: errors.New("dial: refused")}},
			expr: expr, sev: SevWarning, message: "logs query was not validated: VictoriaLogs is unreachable: dial: refused",
			param: UncheckedUnreachable,
		},
		{
			name: "no validator at all", logs: nil, expr: expr,
			sev: SevWarning, message: "logs query was not validated: no VictoriaLogs is configured", param: UncheckedUnset,
		},
		{
			name: "unset", logs: scriptedLogsQL{err: ErrLogsQLUnset}, expr: expr,
			sev: SevWarning, message: "logs query was not validated: no VictoriaLogs is configured", param: UncheckedUnset,
		},
		{
			name: "empty", logs: scriptedLogsQL{}, expr: "",
			sev: SevError, message: "logs query: empty query",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			ch := &checker{in: Input{LogsQL: c.logs}, seen: map[string]string{}, diags: map[string]bool{}}
			ch.logs(context.Background(), c.expr, pos)

			if c.sev == "" {
				require.Empty(t, ch.out)

				return
			}

			require.Len(t, ch.out, 1)
			got := ch.out[0]
			require.Equal(t, c.sev, got.Severity)
			require.Equal(t, CodeQueryInvalid, got.Code)
			require.Equal(t, "x.star", got.File)
			require.Equal(t, 3, got.Line)
			require.Equal(t, 5, got.Col)
			require.Equal(t, c.message, got.Message)
			require.Equal(t, c.param, got.Params[UncheckedParam])
			require.Equal(t, c.expr, got.Params["expr"])
		})
	}
}

func TestDiagnosticString(t *testing.T) {
	t.Parallel()
	d := Diagnostic{Severity: SevError, Code: CodeQueryInvalid, File: "f.star", Line: 3, Col: 2, Message: "m"}
	require.Equal(t, "f.star:3:2: query_invalid: m", d.String())
	require.Len(t, Codes(), 16)
}

func BenchmarkRun(b *testing.B) {
	thread := &starlark.Thread{Name: "x"}
	var m *abi.Manifest
	defer decl.WithManifest(thread, &m)()
	g, err := starlark.ExecFileOptions(Dialect(), thread, "x.star", base, predeclared(b))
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
		if diags := Run(context.Background(), in); len(diags) != 0 {
			b.Fatal(diags)
		}
	}
}

// envOf builds the reference env for a test.
func envOf(tb testing.TB, provider, profile, region string, classes map[string]string) starlark.Value {
	tb.Helper()
	v, err := decl.Env(provider, profile, region, "", classes, nil)
	require.NoError(tb, err)
	return v
}

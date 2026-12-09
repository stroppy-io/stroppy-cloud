package host_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// packageSrc is a package of two tests whose bodies read their own stand
// and refuse or fail with what they declared themselves.
const packageSrc = `pack(name = "acme/y", version = "0.1.0", abi = 1, exports = ["y.star"], locales = "locales")`

const twoTestsSrc = `load("@test", "test", "input", "step", "failure", "refusal", "refuse")
load("@stand", "role", "service")
n = input.int("n", default = 1)
s_run = step("run")
too_small = refusal("too_small", field = n, params = ["need"])
no_cache = failure("no_cache", params = ["key"])
def stand_a(i, env):
    db = role("db", count = i.n)
    primary = service("primary", on = db.first(), image = "x:1")
    stand = [db, primary]
    return stand
def run_a(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
    ctx.log.info(st.primary.first().ip)
def can_a(i, st):
    refuse(too_small, need = 1)
a = test("a", inputs = [n], stand = stand_a, can_start = can_a, steps = [s_run], refusals = [too_small], run = run_a)
def stand_b(i, env):
    db = role("db", count = i.n)
    cache = service("cache", on = db.first(), image = "x:1")
    stand = [db, cache]
    return stand
def run_b(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
    ctx.log.info(st.cache.first().ip)
b = test("b", inputs = [n], stand = stand_b, steps = [s_run], failures = [no_cache], run = run_b)
`

func evaluatePackage(tb testing.TB, src string) *host.EvalResult {
	tb.Helper()

	mod, err := version.ParseModule("acme/y@v0")
	require.NoError(tb, err)
	ver, err := version.Parse("0.1.0")
	require.NoError(tb, err)

	files := map[string]string{
		"pack.star":       packageSrc,
		"y.star":          src,
		"locales/en.json": `{"tests.a": "A", "tests.b": "B", "inputs.n": "Nodes", "steps.run": "Run", "refusals.too_small": "Need {need}", "failures.no_cache": "No {key}"}`,
		"locales/ru.json": `{"tests.a": "A", "tests.b": "B", "inputs.n": "Узлы", "steps.run": "Замер", "refusals.too_small": "Нужно {need}", "failures.no_cache": "Нет {key}"}`,
	}
	c := host.Closure{}
	decoded := map[string]host.File{}
	for name, text := range files {
		file, err := host.NewFile(name, []byte(text))
		require.NoError(tb, err)
		decoded[name] = file
	}
	c.Put(mod, ver, decoded)

	res, err := host.New(nil, host.Limits{}, nil).Evaluate(context.Background(), c, mod)
	require.NoError(tb, err)

	return res
}

func errorsOf(res *host.EvalResult) []check.Diagnostic {
	var out []check.Diagnostic
	for _, d := range res.Diagnostics {
		if d.Severity == check.SevError {
			out = append(out, d)
		}
	}

	return out
}

// The sources carry the bodies of every test of the package: a test is
// checked against its own stand and its own refusals and failures, not
// against its neighbours'.
func TestEachTestIsCheckedAgainstItsOwnDeclarations(t *testing.T) {
	t.Parallel()

	res := evaluatePackage(t, twoTestsSrc)
	require.Len(t, res.Tests, 2)
	require.Empty(t, errorsOf(res), "%+v", res.Diagnostics)
}

// What a test gets wrong in its own body is still found, and once: the
// package-wide check reads the same body for each test of the package.
func TestAWrongBodyOfOneTestIsFoundOnce(t *testing.T) {
	t.Parallel()

	for name, change := range map[string][2]string{
		"a parameter of its own refusal": {"refuse(too_small, need = 1)", "refuse(too_small, want = 1)"},
		"a field no stand declares":      {"ctx.log.info(st.cache.first().ip)", "ctx.log.info(st.nope.first().ip)"},
		"a failure no test declares":     {"failures = [no_cache]", "failures = []"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			res := evaluatePackage(t, strings.Replace(twoTestsSrc, change[0], change[1], 1))
			found := errorsOf(res)
			require.NotEmpty(t, found, "%+v", res.Diagnostics)
			require.Len(t, found, 1, "%+v", res.Diagnostics)
			require.Contains(t, []string{check.CodeFieldUnknown, check.CodeParamsMismatch, check.CodeNotInTest}, found[0].Code)
		})
	}
}

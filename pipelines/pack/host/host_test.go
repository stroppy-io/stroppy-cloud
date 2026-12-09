package host

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// file builds a closure file without a path: the map key names it.
func file(tb testing.TB, content string) File {
	tb.Helper()

	built, err := NewFile("x.star", []byte(content))
	require.NoError(tb, err)
	built.Path = ""

	return built
}

func files(tb testing.TB, kv map[string]string) map[string]File {
	tb.Helper()

	out := map[string]File{}
	for p, c := range kv {
		f, err := NewFile(p, []byte(c))
		require.NoError(tb, err)
		out[p] = f
	}
	return out
}

const stdSrc = `
def release(v):
    return struct(image = "ghcr.io/stroppy-io/stroppy:" + v, version = v)
def progress(step):
    return None
stroppy = struct(release = release, progress = progress, LOAD_DATA = "load_data", RUN = "run")
`

const packSrc = `
pack(name = "stroppy/x", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")
`

const xSrc = `
load("stroppy/std@v0/stroppy.star", "stroppy")
load("helper.star", "double")
STROPPY = stroppy.release("6.6.0")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = lambda i: seconds(double(i.warehouses)))
s_extra = step("extra")
tps = measure("tps", unit = "reqps", better = "higher")
report = file("report")
broken = failure("broken", params = ["check"])
def stand(i, env):
    db = role("db", count = double(1), size = "m", generator = False)
    svc = service("svc", on = db.first(), image = STROPPY.image, ready = ["ok"])
    return [db, svc, link(db, svc)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
    ctx.fail(broken, check = "c")
x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], files = [report], failures = [broken], run = run)
`

const helperSrc = `
def double(n):
    return n * 2
`

var locales = map[string]string{
	"en": `{"tests.x": "x", "inputs.warehouses": "w", "steps.run": "run", "steps.extra": "extra", "measures.tps": "tps", "files.report": "r", "failures.broken": "b"}`,
	"ru": `{"tests.x": "x", "inputs.warehouses": "w", "steps.run": "run", "steps.extra": "extra", "measures.tps": "tps", "files.report": "r", "failures.broken": "b"}`,
}

const xTestSrc = `
load("@testing", "t")
load("x.star", "x", "broken")
def test_stand_two_nodes():
    st = t.stand(x, inputs = {"warehouses": 5})
    t.eq(st.db.count, 2)
def test_golden():
    st = t.stand(x)
    t.golden(st, "testdata/stand.json")
def test_fails():
    c = t.fake_ctx()
    t.failed(x, c, broken)
def test_broken():
    t.eq(1, 2)
`

func closure(tb testing.TB) Closure {
	tb.Helper()

	v0, _ := version.Parse("0.12.0")
	v1, _ := version.Parse("0.1.0")
	std, _ := version.ParseModule("stroppy/std@v0")
	x, _ := version.ParseModule("stroppy/x@v0")
	c := Closure{}
	c.Put(std, v0, files(tb, map[string]string{"stroppy.star": stdSrc}))
	c.Put(x, v1, files(tb, map[string]string{
		"pack.star": packSrc, "x.star": xSrc, "helper.star": helperSrc, "x_test.star": xTestSrc,
		"locales/en.json": locales["en"], "locales/ru.json": locales["ru"],
		"testdata/stand.json": golden,
	}))
	return c
}

// golden is the stand on default inputs (one node, service on it).
const golden = `{
  "hosts": [],
  "jobs": [],
  "links": [
    {
      "from": "db",
      "to": "svc"
    }
  ],
  "roles": [
    {
      "count": 2,
      "disks": [],
      "generator": false,
      "key": "db",
      "labels": {},
      "machines": [
        {
          "ip": "10.0.0.1",
          "name": "db-1"
        },
        {
          "ip": "10.0.0.2",
          "name": "db-2"
        }
      ],
      "mem": "standard",
      "size": "m"
    }
  ],
  "services": [
    {
      "after": [],
      "args": null,
      "cmd": [],
      "env": {},
      "files": {},
      "image": "ghcr.io/stroppy-io/stroppy:6.6.0",
      "key": "svc",
      "logs": "",
      "on": "db.first()",
      "ports": [],
      "ready": [
        "ok"
      ],
      "scrape": ""
    }
  ]
}
`

func pkg() version.Module {
	m, _ := version.ParseModule("stroppy/x@v0")
	return m
}

// messages joins the messages.
func messages(diags []check.Diagnostic) string {
	var out string
	for _, d := range diags {
		out += d.Message + ";"
	}
	return out
}

func codes(diags []check.Diagnostic) []string {
	out := make([]string, 0, len(diags))
	for _, d := range diags {
		out = append(out, d.Code)
	}
	return out
}

func TestEvaluate(t *testing.T) {
	t.Parallel()
	h := New(nil, Limits{MaxSteps: 1_000_000, Timeout: time.Minute}, nil)
	res, err := h.Evaluate(context.Background(), closure(t), pkg())
	require.NoError(t, err)
	require.Equal(t, []string{"not_in_test"}, codes(res.Diagnostics), "%v", res.Diagnostics)
	require.Equal(t, "stroppy/x", res.Pack.Name)
	require.Len(t, res.Tests, 1)
	tm := res.Tests[0]
	require.Equal(t, "stroppy/x@0.1.0/x.star", tm.Module)
	require.Equal(t, "fn", tm.Steps[0].Expected)
	require.Len(t, res.Stands, 1)
	require.Equal(t, "svc", res.Stands["x"]["services"].([]any)[0].(map[string]any)["key"])
	raw, err := json.Marshal(res)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"version":"0.1.0"`)

	// The extra step is referenced nowhere: passing it in steps clears the diagnostic.
	c := closure(t)
	f := file(t, strings.Replace(xSrc, "steps = [s_run]", "steps = [s_run, s_extra]", 1))
	c[pkg().String()].Files["x.star"] = f
	res, err = h.Evaluate(context.Background(), c, pkg())
	require.NoError(t, err)
	require.Empty(t, res.Diagnostics, "%v", res.Diagnostics)
	require.Len(t, res.Tests[0].Steps, 2)
}

func TestEvaluateErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mutate func(c Closure)
		code   string
	}{
		{"no pack call", func(c Closure) { c[pkg().String()].Files["pack.star"] = file(t, `x = 1`) }, check.CodeEvalFailed},
		{"syntax error", func(c Closure) { c[pkg().String()].Files["x.star"] = file(t, "def :") }, check.CodeEvalFailed},
		{"name mismatch", func(c Closure) {
			c[pkg().String()].Files["pack.star"] = file(t, strings.Replace(packSrc, "stroppy/x", "stroppy/y", 1))
		}, check.CodeEvalFailed},
		{"version mismatch", func(c Closure) {
			c[pkg().String()].Files["pack.star"] = file(t, strings.Replace(packSrc, "0.1.0", "0.2.0", 1))
		}, check.CodeEvalFailed},
		{"missing locale", func(c Closure) { delete(c[pkg().String()].Files, "locales/ru.json") }, check.CodeLocaleInvalid},
		{"bad locale", func(c Closure) { c[pkg().String()].Files["locales/en.json"] = file(t, "{") }, check.CodeLocaleInvalid},
		{"missing dep", func(c Closure) { delete(c, "stroppy/std@v0") }, check.CodeEvalFailed},
		{"missing file in dep", func(c Closure) { delete(c["stroppy/std@v0"].Files, "stroppy.star") }, check.CodeEvalFailed},
		{"no test is a library, not an error", func(c Closure) { c[pkg().String()].Files["x.star"] = file(t, "x = 1") }, ""},
		{"expected not a duration", func(c Closure) {
			f := file(t, strings.Replace(xSrc, "seconds(double(i.warehouses))", "double(i.warehouses)", 1))
			c[pkg().String()].Files["x.star"] = f
		}, check.CodeEvalFailed},
		{"stand error", func(c Closure) {
			f := file(t, strings.Replace(xSrc, "role(\"db\", count = double(1)", "role(\"db\", count = \"two\"", 1))
			c[pkg().String()].Files["x.star"] = f
		}, check.CodeEvalFailed},
		{"unknown module", func(c Closure) {
			f := file(t, "load(\"@nope\", \"x\")")
			c[pkg().String()].Files["x.star"] = f
		}, check.CodeEvalFailed},
		{"unknown provider", func(c Closure) {
			f := file(t, "load(\"@provider/yandex\", \"bucket\")")
			c[pkg().String()].Files["x.star"] = f
		}, check.CodeEvalFailed},
		{"foreign module not in closure", func(c Closure) {
			f := file(t, "load(\"acme/other@v0/x.star\", \"x\")")
			c[pkg().String()].Files["x.star"] = f
		}, check.CodeEvalFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := closure(t)
			tc.mutate(c)
			h := New(nil, Limits{MaxSteps: 1_000_000, Timeout: time.Minute}, nil)
			res, err := h.Evaluate(context.Background(), c, pkg())
			require.NoError(t, err)
			if tc.code == "" {
				require.Empty(t, res.Diagnostics)
				require.Empty(t, res.Tests)
				return
			}
			require.Contains(t, codes(res.Diagnostics), tc.code, "%v", res.Diagnostics)
			require.True(t, check.HasErrors(res.Diagnostics))
		})
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	c := closure(t)
	f := file(t, strings.Replace(xSrc, "def run(ctx, i, st):", "def spin():\n    while True:\n        pass\nspin()\ndef run(ctx, i, st):", 1))
	c[pkg().String()].Files["x.star"] = f
	steps := New(nil, Limits{MaxSteps: 10_000, Timeout: time.Minute}, nil)
	res, err := steps.Evaluate(context.Background(), c, pkg())
	require.NoError(t, err)
	require.Contains(t, codes(res.Diagnostics), check.CodeEvalFailed)
	for _, d := range res.Diagnostics {
		if d.Code == check.CodeEvalFailed {
			require.Contains(t, d.Message, "too many steps")
		}
	}
	hang := New(nil, Limits{MaxSteps: 0, Timeout: 200 * time.Millisecond}, nil)
	start := time.Now()
	res, err = hang.Evaluate(context.Background(), c, pkg())
	require.NoError(t, err)
	require.Contains(t, codes(res.Diagnostics), check.CodeEvalFailed)
	require.Contains(t, messages(res.Diagnostics), "exceeded")
	require.Less(t, time.Since(start), 10*time.Second)
}

func TestTestPackage(t *testing.T) {
	t.Parallel()
	h := New(nil, DefaultLimits(), nil)
	res, err := h.TestPackage(context.Background(), closure(t), pkg(), "", nil)
	require.NoError(t, err)
	require.Empty(t, res.Diagnostics, "%v", res.Diagnostics)
	byName := map[string]TestCase{}
	for _, tc := range res.Tests {
		byName[tc.Name] = tc
	}
	require.Len(t, res.Tests, 4)
	require.True(t, byName["test_stand_two_nodes"].OK, byName["test_stand_two_nodes"])
	require.True(t, byName["test_golden"].OK, "%s: %s", byName["test_golden"].Error, byName["test_golden"].Detail)
	require.True(t, byName["test_fails"].OK, "%s: %s", byName["test_fails"].Error, byName["test_fails"].Detail)
	require.False(t, byName["test_broken"].OK)
	require.Contains(t, byName["test_broken"].Error, "1 != 2")
	require.Equal(t, "x_test.star", byName["test_broken"].File)

	// A golden mismatch is a test failure with the file named.
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "testdata"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "testdata", "stand.json"), []byte("{}"), 0o644))
	res, err = h.TestPackage(context.Background(), closure(t), pkg(), root, nil)
	require.NoError(t, err)
	for _, tc := range res.Tests {
		if tc.Name == "test_golden" {
			require.False(t, tc.OK)
			require.Contains(t, tc.Error, "differs")
		}
	}
}

func TestTestPackageSelection(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		selection Selection
		want      []string
	}{
		{name: "every case", selection: nil, want: []string{"test_broken", "test_fails", "test_golden", "test_stand_two_nodes"}},
		{name: "one file", selection: Selection{"x_test.star"}, want: []string{"test_broken", "test_fails", "test_golden", "test_stand_two_nodes"}},
		{name: "one case", selection: Selection{"x_test.star::test_broken"}, want: []string{"test_broken"}},
		{name: "two cases", selection: Selection{"x_test.star::test_fails", "x_test.star::test_golden"}, want: []string{"test_fails", "test_golden"}},
		{name: "another file", selection: Selection{"y_test.star"}, want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := New(nil, DefaultLimits(), nil)
			res, err := h.TestPackage(context.Background(), closure(t), pkg(), "", tc.selection)
			require.NoError(t, err)
			var got []string
			for _, run := range res.Tests {
				got = append(got, run.Name)
			}
			require.ElementsMatch(t, tc.want, got)
		})
	}
}

func TestTestPackageDuration(t *testing.T) {
	t.Parallel()
	h := New(nil, DefaultLimits(), nil)
	// Each reading of the clock is 7 ms after the previous one: a case
	// lasts exactly one step.
	at := time.Unix(0, 0)
	h.Clock = func() time.Time {
		at = at.Add(7 * time.Millisecond)

		return at
	}
	res, err := h.TestPackage(context.Background(), closure(t), pkg(), "", Selection{"x_test.star::test_broken"})
	require.NoError(t, err)
	require.Len(t, res.Tests, 1)
	require.Equal(t, int64(7), res.Tests[0].DurationMS)
}

func TestTestPackageBroken(t *testing.T) {
	t.Parallel()
	h := New(nil, DefaultLimits(), nil)
	c := closure(t)
	c[pkg().String()].Files["x_test.star"] = file(t, "load(\"nope.star\", \"x\")")
	res, err := h.TestPackage(context.Background(), c, pkg(), "", nil)
	require.NoError(t, err)
	require.Len(t, res.Diagnostics, 1)
	require.Equal(t, check.CodeEvalFailed, res.Diagnostics[0].Code)
	require.Equal(t, "x_test.star", res.Diagnostics[0].File)
}

func TestModuleJSON(t *testing.T) {
	t.Parallel()
	v, _ := version.Parse("0.12.0-rc.1")
	m := Module{Version: v, Files: files(t, map[string]string{"a.star": "x = 1"})}
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"version":"0.12.0-rc.1"`)
	var back Module
	require.NoError(t, json.Unmarshal(raw, &back))
	require.Equal(t, v, back.Version)
}

func BenchmarkEvaluate(b *testing.B) {
	h := New(nil, DefaultLimits(), nil)
	for b.Loop() {
		res, err := h.Evaluate(context.Background(), closure(b), pkg())
		if err != nil {
			b.Fatal(err)
		}
		_ = res
	}
}

// A syntax error in an export is reported at its position (the parser
// returns its error by value).
func TestSyntaxErrorPosition(t *testing.T) {
	t.Parallel()
	h := New(nil, DefaultLimits(), nil)
	c := closure(t)
	broken, _ := c.Get("stroppy/x@v0")
	broken.Files["x.star"] = file(t, "def broken(:\n    pass\n")

	res, err := h.Evaluate(context.Background(), c, pkg())
	require.NoError(t, err)

	position := check.Diagnostic{}
	for _, d := range res.Diagnostics {
		if d.File == "x.star" {
			position = d
		}
	}

	require.Equal(t, "x.star", position.File)
	require.Equal(t, 1, position.Line)
	require.Positive(t, position.Col)
	require.Equal(t, check.CodeEvalFailed, position.Code)
}

// A diagnostic names the file the editor opens, whatever place in the
// closure the file was executed under.
func TestBareStack(t *testing.T) {
	t.Parallel()

	stack := "\tFile \"acme/x@0.1.0/x.star\", line 4, in run\n\tFile \"stroppy/std@0.12.0/stroppy.star\", line 2, in release\n"
	require.Equal(t, "\tFile \"x.star\", line 4, in run\n\tFile \"stroppy.star\", line 2, in release\n", bareStack(stack))
	require.Equal(t, "\tFile \"r.star\", line 1, in <toplevel>\n", bareStack("\tFile \"r.star\", line 1, in <toplevel>\n"))
}

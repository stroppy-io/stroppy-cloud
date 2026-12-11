package ctx

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

func run(t *testing.T, f *Fake, src string) starlark.StringDict {
	t.Helper()
	cv, err := f.Value()
	require.NoError(t, err)
	thread := &starlark.Thread{Name: "run"}
	machine := builtins.NewObject(abi.TMachine, "", starlark.StringDict{"name": starlark.String("db-1")}, nil, nil, abi.Position{})
	test, err := builtins.Modules(abi.Default(), decl.Impls(), abi.ModTest, abi.ModSource)
	require.NoError(t, err)
	pre := starlark.StringDict{"ctx": cv, "machine": machine, "struct": builtins.Predeclared()["struct"], "minutes": test["minutes"], "seconds": test["seconds"], "step": test["step"], "at": test["at"], "measure": test["measure"], "file": test["file"], "failure": test["failure"], "metric": test["metric"]}
	g, err := starlark.ExecFileOptions(testDialect(), thread, "run.star", src, pre)
	require.NoError(t, err)
	return g
}

func TestFakeRecords(t *testing.T) {
	t.Parallel()
	f := NewFake()
	f.Files["/out/report.json"] = `{"tpmc": 100}`
	// fail aborts the run: the thread is canceled with the failure's key,
	// which is the error ExecFile reports after the last statement.
	g, abort := execExpectingAbort(t, f, `
s = step("load")
failed = failure("failed", params = ["check"])
m = measure("tpmc", unit = "tpmC", better = "higher")
r = ctx.container(machine, "img:1", args = ["a"], env = {"E": "1"}, files = {"/c": "x"}, out = "/out", step = s)
j = ctx.start(machine, "img:1", out = "/out")
ctx.wait.done(j)
ctx.wait.tcp(machine, machine, 5432, timeout = minutes(1))
ctx.wait.ready("postgres")
ctx.wait.until(condition = metric("up"), timeout = seconds(5))
ctx.command(machine, ["ls"])
f = ctx.file.read(machine, "/out/report.json")
missing = ctx.file.read(machine, "/nope")
ctx.files.write(machine, {"/w": "1"})
p = ctx.net.probe(machine, machine)
ctx.sleep(seconds(1))
par = ctx.parallel([lambda: 1, lambda: 2])
ctx.record({m: 1.5}, tx = "x")
ctx.save(file("report"), {"a": 1})
ctx.log.info("done", tpmc = 100)
ctx.log.warn("w")
ctx.log.error("e")
ctx.log.debug("d")
ctx.snapshot(machine)
x = ctx.sleep(seconds(1), step = [s, at(metric("phase"), s)], name = "second")
ctx.fail(failed, cause = r, check = "c")
`)
	require.Equal(t, []string{"load", "load", "load"}, f.Steps())
	require.Equal(t, []Window{{Step: "load"}, {Step: "load", Name: "second"}, {Step: "load", Name: "second"}}, f.Windows())
	require.Equal(t, []string{"failed"}, f.Failures())
	require.True(t, f.FailedWith("failed"))
	require.False(t, f.FailedWith("other"))
	require.Len(t, f.Of("container"), 1)
	require.Len(t, f.Of("start"), 1)
	require.Len(t, f.Of("log.info"), 1)
	require.Len(t, f.Of("parallel"), 1)
	require.Equal(t, starlark.True, g["r"].(*builtins.Object).Field("ok"))
	// The output directory as the machine holds it, not as the container sees it.
	require.Equal(t, `"/ws/out"`, g["r"].(*builtins.Object).Field("out").String())
	require.Equal(t, "0", g["r"].(*builtins.Object).Field("exit_code").String())
	require.Equal(t, "[1, 2]", g["par"].String())
	fr := g["f"].(*builtins.Object)
	require.Equal(t, starlark.True, fr.Field("ok"))
	text, ok := starlark.AsString(fr.Field("text"))
	require.True(t, ok)
	require.Equal(t, `{"tpmc": 100}`, text)
	require.Empty(t, strv(fr.Field("error")))
	miss := g["missing"].(*builtins.Object)
	require.Equal(t, starlark.False, miss.Field("ok"))
	require.Empty(t, strv(miss.Field("text")))
	require.Contains(t, strv(miss.Field("error")), "/nope")
	require.Equal(t, starlark.True, g["p"].(*builtins.Object).Field("ok"))
	saved := f.Saved()
	require.Contains(t, saved, "report")
	recs := f.Records()
	require.Len(t, recs, 1)
	require.Equal(t, "1.5", recs[0]["tpmc"].String())
	require.Equal(t, starlark.None, g["x"])
	require.Len(t, f.Actions(), 22)
	require.ErrorContains(t, abort, "fail: failed")
}

// execExpectingAbort runs a script whose ctx.fail aborts it and returns
// the globals assigned before the abort and the abort error.
func execExpectingAbort(t *testing.T, f *Fake, src string) (starlark.StringDict, error) {
	t.Helper()
	cv, err := f.Value()
	require.NoError(t, err)
	thread := &starlark.Thread{Name: "run"}
	test, err := builtins.Modules(abi.Default(), decl.Impls(), abi.ModTest, abi.ModSource)
	require.NoError(t, err)
	machine := builtins.NewObject(abi.TMachine, "", starlark.StringDict{"name": starlark.String("db-1")}, nil, nil, abi.Position{})
	pre := starlark.StringDict{"ctx": cv, "machine": machine, "struct": builtins.Predeclared()["struct"], "minutes": test["minutes"], "seconds": test["seconds"], "step": test["step"], "at": test["at"], "measure": test["measure"], "file": test["file"], "failure": test["failure"], "metric": test["metric"]}
	return starlark.ExecFileOptions(testDialect(), thread, "run.star", src, pre)
}

func TestFakeFailures(t *testing.T) {
	t.Parallel()
	f := NewFake()
	m := builtins.NewObject(abi.TMeasure, "m", nil, nil, nil, abi.Position{})
	_, err := starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "run"}, "run.star", `ctx.record({m: "not a number"})`, starlark.StringDict{"ctx": mustValue(t, f), "m": m})
	require.ErrorContains(t, err, "want number")
	_, err = starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "run"}, "run.star", `
ctx.record({"tpmc": 1})
`, starlark.StringDict{"ctx": mustValue(t, f)})
	require.ErrorContains(t, err, "values key: got string, want measure")
	_, err = starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "run"}, "run.star", `
ctx.sleep(seconds(1), step = "load")
`, pre(t, f))
	require.ErrorContains(t, err, "step: got string")
	_, err = starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "run"}, "run.star", `
ctx.sleep(seconds(1), step = [at(metric("phase"), step("load"))])
`, pre(t, f))
	require.ErrorContains(t, err, "the first window opens with the action")
	_, err = starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "run"}, "run.star", `
ctx.container(machine, "img", out = "5m")
`, starlark.StringDict{"ctx": mustValue(t, f)})
	require.ErrorContains(t, err, "machine")
	_, err = starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "run"}, "run.star", `
ctx.nope()
`, starlark.StringDict{"ctx": mustValue(t, f)})
	require.ErrorContains(t, err, "no .nope field")
	f.ExitCode = 3
	g := run(t, f, `r = ctx.command(machine, ["false"])`)
	require.Equal(t, starlark.False, g["r"].(*builtins.Object).Field("ok"))
	require.Equal(t, "3", g["r"].(*builtins.Object).Field("exit_code").String())
}

// pre is what a run script sees: the fake ctx and the declaring builtins.
func pre(t *testing.T, f *Fake) starlark.StringDict {
	t.Helper()
	test, err := builtins.Modules(abi.Default(), decl.Impls(), abi.ModTest, abi.ModSource)
	require.NoError(t, err)
	return starlark.StringDict{"ctx": mustValue(t, f), "seconds": test["seconds"], "step": test["step"], "at": test["at"], "metric": test["metric"]}
}

func strv(v starlark.Value) string {
	s, _ := starlark.AsString(v)
	return s
}

func mustValue(t *testing.T, f *Fake) starlark.Value {
	t.Helper()
	v, err := f.Value()
	require.NoError(t, err)
	return v
}

func TestParallelError(t *testing.T) {
	t.Parallel()
	f := NewFake()
	_, err := starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "run"}, "run.star", `ctx.parallel([lambda: 1 // 0])`, starlark.StringDict{"ctx": mustValue(t, f)})
	require.ErrorContains(t, err, "division")
	require.Len(t, f.Of("parallel"), 1)
}

func BenchmarkFakeActions(b *testing.B) {
	f := NewFake()
	f.actions = make([]Action, 0, 64)
	for b.Loop() {
		f.actions = append(f.actions, Action{Kind: "sleep"})
		_ = f.Steps()
		f.actions = f.actions[:0]
	}
}

// testDialect is the package file dialect the host evaluates with.
func testDialect() *syntax.FileOptions {
	return &syntax.FileOptions{Set: true, While: true, TopLevelControl: true}
}

// execErr runs a script that must fail before any abort and returns its error.
func execErr(t *testing.T, f *Fake, src string) error {
	t.Helper()
	thread := &starlark.Thread{Name: "run"}
	machine := builtins.NewObject(abi.TMachine, "", starlark.StringDict{"name": starlark.String("db-1")}, nil, nil, abi.Position{})
	test, err := builtins.Modules(abi.Default(), decl.Impls(), abi.ModTest, abi.ModSource)
	require.NoError(t, err)
	pre := starlark.StringDict{"ctx": mustValue(t, f), "machine": machine, "file": test["file"]}

	_, err = starlark.ExecFileOptions(testDialect(), thread, "run.star", src, pre)

	return err
}

// A file is read without the members the run omits, as the agent does; a
// saved file is the content given, or a machine's file, stored as the
// machine holds it.
func TestFakeFilesOfMachines(t *testing.T) {
	t.Parallel()

	const report = `{"schema":4,"metrics":{"q1":{"average":12.5,"series":[{"a":1}]},"q2":{"series":[]}}}`
	f := NewFake()
	f.Files["/out/report.json"] = report

	g := run(t, f, `
omitted = ctx.file.read(machine, "/out/report.json", omit = ["metrics.*.series"])
ctx.save(file("report"), m = machine, path = "/out/report.json")
ctx.save(file("digest"), omitted.text)
`)
	text, ok := starlark.AsString(g["omitted"].(*builtins.Object).Field("text"))
	require.True(t, ok)
	require.JSONEq(t, `{"schema":4,"metrics":{"q1":{"average":12.5},"q2":{}}}`, text)

	saved := f.Saved()
	require.JSONEq(t, report, strv(saved["report"]), "a machine's file is stored as the machine holds it")
	require.JSONEq(t, `{"schema":4,"metrics":{"q1":{"average":12.5},"q2":{}}}`, strv(saved["digest"]))

	for src, want := range map[string]string{
		`ctx.save(file("report"))`:                                         "content, or a machine and a path",
		`ctx.save(file("report"), m = machine)`:                            "content, or a machine and a path",
		`ctx.save(file("report"), path = "/out/report.json")`:              "content, or a machine and a path",
		`ctx.save(file("report"), m = machine, path = "/nope.json")`:       "no such file",
		`ctx.file.read(machine, "/out/report.json", omit = ["metrics.*"])`: "not a path",
	} {
		require.ErrorContains(t, execErr(t, f, src), want, src)
	}
}

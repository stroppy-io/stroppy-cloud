package exec

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The worker is this test binary re-executed (the standard helper-process
// pattern); the pool's arguments end with "--", the rest go to Main.
func TestHelperProcess(t *testing.T) {
	t.Parallel()
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
		}
	}
	if err := Main(args, os.Stdin, os.Stdout); err != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

func pool(tb testing.TB, size int, memoryMB int, timeout time.Duration) *Pool {
	tb.Helper()
	exe, err := os.Executable()
	require.NoError(tb, err)
	p := NewPool(PoolConfig{
		Exe: exe, Args: []string{"-test.run=TestHelperProcess", "--"}, Size: size, MemoryMB: memoryMB,
		Limits: host.Limits{MaxSteps: 5_000_000, Timeout: 30 * time.Second}, Timeout: timeout,
		Env: []string{"GO_WANT_HELPER_PROCESS=1"},
	})
	tb.Cleanup(p.Close)
	return p
}

func f(tb testing.TB, path, content string) host.File {
	tb.Helper()

	file, err := host.NewFile(path, []byte(content))
	require.NoError(tb, err)

	return file
}

func goodPackage(tb testing.TB) host.Closure {
	tb.Helper()

	c := host.Closure{}
	v, _ := version.Parse("0.1.0")
	m, _ := version.ParseModule("stroppy/x@v0")
	c.Put(m, v, map[string]host.File{
		"test.star": f(tb, "test.star", `
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run")
tps = measure("tps", unit = "reqps", better = "higher")
def stand(i, env):
    db = role("db", count = 1)
    return [db]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
x = test("stroppy/x", "0.1.0", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], run = run)
`),
		"x_test.star": f(tb, "x_test.star", `
load("@testing", "t")
load("test.star", "x")
def test_one_node():
    st = t.stand(x)
    t.eq(st.db.count, 1)
`),
		"locales/en.json": f(tb, "locales/en.json", `{"title": "x", "inputs.warehouses": "w", "steps.run": "r", "measures.tps": "t"}`),
		"locales/ru.json": f(tb, "locales/ru.json", `{"title": "x", "inputs.warehouses": "w", "steps.run": "r", "measures.tps": "t"}`),
	})
	return c
}

func pkg() version.Module {
	m, _ := version.ParseModule("stroppy/x@v0")
	return m
}

func TestPoolEvaluate(t *testing.T) {
	t.Parallel()
	p := pool(t, 2, DefaultMemoryMB, time.Minute)
	resp, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: goodPackage(t), Package: pkg()})
	require.NoError(t, err)
	require.True(t, resp.OK, "error=%q eval=%+v", resp.Error, resp.Eval)
	require.Equal(t, "stroppy/x", resp.Eval.Pack.Name)
	require.NotNil(t, resp.Eval.Test)
	require.Equal(t, "0.1.0", resp.Eval.Pack.Version)

	resp, err = p.Do(context.Background(), Request{Op: OpTest, Closure: goodPackage(t), Package: pkg()})
	require.NoError(t, err)
	require.True(t, resp.OK, "error=%q test=%+v", resp.Error, resp.Test)
	require.Len(t, resp.Test.Tests, 1)
	require.True(t, resp.Test.Tests[0].OK)

	// A bad package answers with diagnostics, not an error.
	c := goodPackage(t)
	c["stroppy/x@v0"].Files["test.star"] = f(t, "test.star", `
def stand(i, env):
    return []
x = test("stroppy/x", "0.1.0", inputs = [], stand = stand, run = stand, steps = [step("Bad Key")])
`)
	resp, err = p.Do(context.Background(), Request{Op: OpEvaluate, Closure: c, Package: pkg()})
	require.NoError(t, err)
	require.False(t, resp.OK)
	require.Contains(t, codes(resp.Eval.Diagnostics), check.CodeKeyInvalid)

	resp, err = p.Do(context.Background(), Request{Op: "nope"})
	require.NoError(t, err)
	require.False(t, resp.OK)
	require.Contains(t, resp.Error, "unknown op")
}

// A package's own test run names a closure no run could receive: the one
// who wrote the package sees it here, before a publish carries it.
func TestPoolTestNamesAClosureTooLarge(t *testing.T) {
	t.Parallel()
	p := pool(t, 1, DefaultMemoryMB, time.Minute)
	c := goodPackage(t)
	c["stroppy/x@v0"].Files["data/big.bin"] = f(t, "data/big.bin", strings.Repeat("x", spec.MaxClosureBytes))

	resp, err := p.Do(context.Background(), Request{Op: OpTest, Closure: c, Package: pkg()})
	require.NoError(t, err)
	require.False(t, resp.OK)
	require.Contains(t, codes(resp.Test.Diagnostics), check.CodeClosureTooLarge)
}

func codes(diags []check.Diagnostic) []string {
	out := make([]string, 0, len(diags))
	for _, d := range diags {
		out = append(out, d.Code)
	}
	return out
}

func TestPoolTimeoutReplacesWorker(t *testing.T) {
	t.Parallel()
	p := pool(t, 1, DefaultMemoryMB, 2*time.Second)
	c := goodPackage(t)
	c["stroppy/x@v0"].Files["test.star"] = f(t, "test.star", `
def spin():
    while True:
        pass
spin()
x = test("stroppy/x", "0.1.0", inputs = [], stand = spin, run = spin)
`)
	_, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: c, Package: pkg(), Limits: host.Limits{MaxSteps: 0, Timeout: time.Hour}})
	require.ErrorContains(t, err, "context deadline")
	// The worker was killed; the next request gets a fresh one.
	resp, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: goodPackage(t), Package: pkg()})
	require.NoError(t, err)
	require.True(t, resp.OK)
}

func TestPoolConcurrency(t *testing.T) {
	t.Parallel()
	p := pool(t, 2, DefaultMemoryMB, time.Minute)
	closure := goodPackage(t)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := p.Do(context.Background(), Request{Op: OpTest, Closure: closure, Package: pkg()})
			if err != nil {
				errs <- err
				return
			}
			if !resp.OK {
				errs <- errResp(resp)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
}

type respError struct{ s string }

func (e respError) Error() string { return e.s }

func errResp(r *Response) error { return respError{"response not ok: " + r.Error} }

func TestPoolMemoryLimit(t *testing.T) {
	t.Parallel()
	if os.Getenv("CI") != "" {
		t.Skip("rlimit is a Linux kernel facility; the CI runner may forbid it")
	}
	p := pool(t, 1, 512, time.Minute)
	c := goodPackage(t)
	c["stroppy/x@v0"].Files["test.star"] = f(t, "test.star", `
# 200 x 64 MiB kept alive: far past the bound, in plain steps.
big = []
for i in range(200):
    big.append("x" * (64 * 1024 * 1024))
def stand(i, env):
    return []
x = test("stroppy/x", "0.1.0", inputs = [], stand = stand, run = stand)
`)
	// The Go runtime dies on a failed mmap (not a panic), so the worker
	// exits and the pool reports it; a surviving worker answers with an
	// error instead. Both are the limit working.
	_, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: c, Package: pkg()})
	// The Go runtime dies on a failed mmap (not a panic), so the worker
	// exits: the pool reports the death as a typed error...
	require.ErrorIs(t, err, ErrWorkerDied)

	// ...replaces the worker, and the next request is served: the parent
	// process is untouched.
	resp, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: goodPackage(t), Package: pkg()})
	require.NoError(t, err)
	require.True(t, resp.OK, "%+v", resp)
}

// privilegedPackage declares a service that needs a disposable machine.
func privilegedPackage(tb testing.TB) host.Closure {
	tb.Helper()

	c := host.Closure{}
	v, _ := version.Parse("0.1.0")
	m := pkg()
	c.Put(m, v, map[string]host.File{
		"test.star": f(tb, "test.star", `
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run")
tps = measure("tps", unit = "reqps", better = "higher")
def stand(i, env):
    db = role("db", count = 1)
    svc = service("loader", on = db.first(), image = "img:1", ready = ["ok"], ulimits = {"memlock": -1})
    return [db, svc]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
x = test("stroppy/x", "0.1.0", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], run = run)
`),
		"locales/en.json": f(tb, "locales/en.json", `{"title": "x", "inputs.warehouses": "w", "steps.run": "r", "measures.tps": "t"}`),
		"locales/ru.json": f(tb, "locales/ru.json", `{"title": "x", "inputs.warehouses": "w", "steps.run": "r", "measures.tps": "t"}`),
	})

	return c
}

// A stand the launch's own options cannot bind is answered with the reason
// and what it names, beside the sentence: the server words the reason.
func TestPreviewTellsWhyTheStandCannotBind(t *testing.T) {
	t.Parallel()

	run := &spec.PackRun{
		Provider: spec.Provider{Kind: spec.ProviderYandex},
		Test:     "stroppy/x@0.1.0", Inputs: map[string]any{"warehouses": 10},
		Lineup: spec.DefaultLineup(), Limits: spec.PackLimits{MaxMachines: 4},
		Keep:    spec.Duration(time.Minute),
		Binding: spec.Binding{Machines: map[string]spec.MachineBinding{"db": {VCPU: 4, RAMGB: 16}}},
	}
	resp := preview(context.Background(), host.New(nil, host.DefaultLimits(), nil),
		Request{Closure: privilegedPackage(t), Package: pkg(), Run: run, Limits: host.DefaultLimits()})
	require.Equal(t, "pack_binding_invalid", resp.Refusal)
	require.Equal(t, spec.BindContainersDisposable, resp.BindReason)
	require.Equal(t, map[string]string{"key": "loader"}, resp.BindParams)
	require.Contains(t, resp.Error, "disposable machine")
}

// The roles op answers the stand's roles on the run's inputs before any
// machine is given: what a launch form has to fill.
func TestRolesNameWhatTheLaunchHasToGive(t *testing.T) {
	t.Parallel()

	run := &spec.PackRun{
		Provider: spec.Provider{Kind: spec.ProviderYandex},
		Test:     "stroppy/x@0.1.0", Inputs: map[string]any{"warehouses": 10},
	}
	resp := perform(context.Background(), Request{
		Op: OpRoles, Closure: privilegedPackage(t), Package: pkg(), Run: run, Limits: host.DefaultLimits(),
	})
	require.Empty(t, resp.Error)
	require.Equal(t, []bind.RoleNeed{{Key: "db", Count: 1, Disks: []bind.DiskNeed{}}}, resp.Roles)
}

func TestAPanicIsAnswered(t *testing.T) {
	t.Parallel()

	var missing *Response

	resp := guarded(func() Response { return *missing })
	require.False(t, resp.OK)
	require.Contains(t, resp.Error, "worker panic: ")
}

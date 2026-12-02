package exec

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The worker is this test binary re-executed (the standard helper-process
// pattern); the pool's arguments end with "--", the rest go to Main.
func TestHelperProcess(t *testing.T) {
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

func f(path, content string) host.File {
	hf, err := host.NewFile(path, []byte(content))
	if err != nil {
		panic(err)
	}
	return hf
}

const packSrc = `pack(name = "stroppy/x", version = "0.1.0", abi = 1, exports = ["x.star"], locales = "locales")`

func goodPackage() host.Closure {
	c := host.Closure{}
	v, _ := version.Parse("0.1.0")
	m, _ := version.ParseModule("stroppy/x@v0")
	c.Put(m, v, map[string]host.File{
		"pack.star": f("pack.star", packSrc),
		"x.star": f("x.star", `
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run")
tps = measure("tps", unit = "reqps", better = "higher")
def stand(i, env):
    db = role("db", count = 1)
    return [db]
def run(ctx, i, st):
    ctx.step(s_run)
x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], run = run)
`),
		"x_test.star": f("x_test.star", `
load("@testing", "t")
load("x.star", "x")
def test_one_node():
    st = t.stand(x)
    t.eq(st.db.count, 1)
`),
		"locales/en.json": f("locales/en.json", `{"tests.x": "x", "inputs.warehouses": "w", "steps.run": "r", "measures.tps": "t"}`),
		"locales/ru.json": f("locales/ru.json", `{"tests.x": "x", "inputs.warehouses": "w", "steps.run": "r", "measures.tps": "t"}`),
	})
	return c
}

func pkg() version.Module {
	m, _ := version.ParseModule("stroppy/x@v0")
	return m
}

func TestPoolEvaluate(t *testing.T) {
	t.Parallel()
	p := pool(t, 2, 0, time.Minute)
	resp, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: goodPackage(), Package: pkg()})
	require.NoError(t, err)
	require.True(t, resp.OK, "error=%q eval=%+v", resp.Error, resp.Eval)
	require.Equal(t, "stroppy/x", resp.Eval.Pack.Name)
	require.Len(t, resp.Eval.Tests, 1)
	require.Equal(t, "0.1.0", resp.Eval.Pack.Version)

	resp, err = p.Do(context.Background(), Request{Op: OpTest, Closure: goodPackage(), Package: pkg()})
	require.NoError(t, err)
	require.True(t, resp.OK, "error=%q test=%+v", resp.Error, resp.Test)
	require.Len(t, resp.Test.Tests, 1)
	require.True(t, resp.Test.Tests[0].OK)

	// A bad package answers with diagnostics, not an error.
	c := goodPackage()
	c["stroppy/x@v0"].Files["x.star"] = f("x.star", `
def stand(i, env):
    return []
x = test("x", inputs = [], stand = stand, run = stand, steps = [step("Bad Key")])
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

func codes(diags []check.Diagnostic) []string {
	out := make([]string, 0, len(diags))
	for _, d := range diags {
		out = append(out, d.Code)
	}
	return out
}

func TestPoolTimeoutReplacesWorker(t *testing.T) {
	t.Parallel()
	p := pool(t, 1, 0, 2*time.Second)
	c := goodPackage()
	c["stroppy/x@v0"].Files["x.star"] = f("x.star", `
def spin():
    while True:
        pass
spin()
`)
	_, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: c, Package: pkg(), Limits: host.Limits{MaxSteps: 0, Timeout: time.Hour}})
	require.ErrorContains(t, err, "context deadline")
	// The worker was killed; the next request gets a fresh one.
	resp, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: goodPackage(), Package: pkg()})
	require.NoError(t, err)
	require.True(t, resp.OK)
}

func TestPoolConcurrency(t *testing.T) {
	t.Parallel()
	p := pool(t, 2, 0, time.Minute)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := p.Do(context.Background(), Request{Op: OpTest, Closure: goodPackage(), Package: pkg()})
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
	c := goodPackage()
	c["stroppy/x@v0"].Files["x.star"] = f("x.star", `
big = "x" * (2 * 1024 * 1024 * 1024)
`)
	// The Go runtime dies on a failed mmap (not a panic), so the worker
	// exits and the pool reports it; a surviving worker answers with an
	// error instead. Both are the limit working.
	resp, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: c, Package: pkg()})
	if err != nil {
		require.Contains(t, err.Error(), "pack worker")
		return
	}
	require.False(t, resp.OK)
}

func messages(diags []check.Diagnostic) string {
	var out string
	for _, d := range diags {
		out += d.Message + ";"
	}
	return out
}

// The worker caps its own response: an oversized answer becomes a typed
// error instead of an unbounded line.
func TestWorkerOutputCap(t *testing.T) {
	t.Parallel()
	p := pool(t, 1, 0, time.Minute)
	c := goodPackage()
	c["stroppy/x@v0"].Files["x.star"] = f("x.star", `
def stand(i, env):
    return []
big = "x" * 200000
x = test("x", inputs = [], stand = stand, run = stand, pages = pages(results = vega({"spec": big})))
`)
	resp, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: c, Package: pkg(), Limits: host.Limits{MaxSteps: 5_000_000, Timeout: time.Second, MaxOutputBytes: 50_000}})
	require.NoError(t, err)
	require.False(t, resp.OK)
	require.Contains(t, resp.Error, "exceeds 50000 bytes")
	require.Empty(t, resp.Eval)
}

// The parent caps what it reads: a line longer than the cap discards the
// worker and fails the request; the pool then starts a fresh worker.
func TestParentOutputCap(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	require.NoError(t, err)
	p := NewPool(PoolConfig{
		Exe: exe, Args: []string{"-test.run=TestHelperProcess", "--"}, Size: 1,
		Limits: host.Limits{MaxSteps: 5_000_000, Timeout: time.Second, MaxOutputBytes: 1024}, Timeout: time.Minute,
		Env: []string{"GO_WANT_HELPER_PROCESS=1"},
	})
	defer p.Close()
	_, err = p.Do(context.Background(), Request{Op: OpEvaluate, Closure: goodPackage(), Package: pkg(), Limits: host.Limits{MaxSteps: 5_000_000, Timeout: time.Second}})
	require.ErrorContains(t, err, "exceeds 1024 bytes")
	resp, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: goodPackage(), Package: pkg(), Limits: host.Limits{MaxSteps: 5_000_000, Timeout: time.Second}})
	require.ErrorContains(t, err, "exceeds 1024 bytes")
	require.Nil(t, resp)
}

func TestClosedPool(t *testing.T) {
	t.Parallel()
	p := pool(t, 1, 0, time.Minute)
	p.Close()
	_, err := p.Do(context.Background(), Request{Op: OpEvaluate, Closure: goodPackage(), Package: pkg()})
	require.ErrorContains(t, err, "closed")
	p.Close()
}

func BenchmarkPoolRoundTrip(b *testing.B) {
	p := pool(b, 1, 0, time.Minute)
	for b.Loop() {
		if _, err := p.Do(context.Background(), Request{Op: OpTest, Closure: goodPackage(), Package: pkg()}); err != nil {
			b.Fatal(err)
		}
	}
}

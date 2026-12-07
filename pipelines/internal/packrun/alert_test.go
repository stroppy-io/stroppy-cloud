package packrun

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestAlertHoldNeedsAContinuousViolation(t *testing.T) {
	t.Parallel()

	start := time.Unix(100, 0)
	var hold alertHold
	require.False(t, hold.observe(start, true, 3*time.Second))
	require.False(t, hold.observe(start.Add(2*time.Second), true, 3*time.Second))
	require.False(t, hold.observe(start.Add(3*time.Second), false, 3*time.Second))
	require.False(t, hold.observe(start.Add(4*time.Second), true, 3*time.Second))
	require.True(t, hold.observe(start.Add(7*time.Second), true, 3*time.Second))
	require.False(t, hold.observe(start.Add(8*time.Second), true, 3*time.Second))
}

func TestSimulatedPackageAlertFailsTheWorkload(t *testing.T) {
	t.Parallel()

	const src = `
load("@source", "metric")
warehouses = input.int("warehouses", default = 1)
s_run = step("run", expected = seconds(30))
m = measure("m", unit = "ms", better = "lower", series = metric("latency"))
high = alert("high", m, above = 10, hold = seconds(5), level = "fail")
def stand(i, env):
    return [role("runner", size = "s", generator = True)]
def run(ctx, i, st):
    ctx.step(s_run)
    ctx.sleep(seconds(30))
x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [m], alerts = [high], run = run)
`
	closure := mountClosure("0.1.0", src)
	root := closure.Modules["acme/x@v0"]
	for _, locale := range []string{"locales/en.json", "locales/ru.json"} {
		root.Files[locale] = closureFile(`{"tests.x":"x","inputs.warehouses":"w","steps.run":"run","measures.m":"m","alerts.high":"high"}`)
	}
	closure.Modules["acme/x@v0"] = root
	digest, err := closure.Digest()
	require.NoError(t, err)
	s := newSim(t, closure, packruntest.Options{Metric: func(query string) (float64, bool) {
		return 20, query == "max(latency)"
	}})

	result, err := s.execute(t, simInput(digest, "0.1.0"), nil)
	require.Error(t, err)
	require.NotNil(t, result.Failure)
	require.Equal(t, spec.FailureTest, result.Failure.Type)
	require.Equal(t, "high", result.Failure.Key)
	require.Len(t, result.Alerts, 1)
	require.Equal(t, "run", result.Alerts[0].Step)
}

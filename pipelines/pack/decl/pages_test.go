package decl

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// pagesSrc is a test of four measures: the first and the third carry a
// series, the second and the fourth do not.
const pagesSrc = `
s = step("run", expected = minutes(1))
m1 = measure("m1", unit = "ms", better = "lower", series = metric("m1_series"))
m2 = measure("m2", unit = "ms", better = "lower")
m3 = measure("m3", unit = "ms", better = "lower", series = metric("m3_series"))
m4 = measure("m4", unit = "ms", better = "lower")
def stand(i, env):
    return [role("db")]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s)
`

// pagesOf evaluates pagesSrc with the pages the test declares.
func pagesOf(t *testing.T, pages string) map[string]*abi.Widget {
	t.Helper()

	src := pagesSrc + `x = test("acme/x", "0.1.0", inputs = [], stand = stand, steps = [s], measures = [m1, m2, m3, m4], run = run` + pages + ")"
	test, ok := TestOf(exec(t, src)["x"])
	require.True(t, ok)

	effective, err := Effective(test)
	require.NoError(t, err)

	return effective
}

// childKinds is the kinds of a widget's children.
func childKinds(widget *abi.Widget) []string {
	out := make([]string, 0, len(widget.Children))
	for _, child := range widget.Children {
		out = append(out, child.Kind+":"+child.Key)
	}

	return out
}

// The default row shows the first two measures only: a value each and a
// sparkline where the measure has a series.
func TestDefaultRowShowsTwoMeasures(t *testing.T) {
	t.Parallel()

	row := pagesOf(t, "")["row"]
	require.Equal(t, []string{"stat:m1", "sparkline:m1", "stat:m2"}, childKinds(row))
}

// Without pages the report is the default results, the same page.
func TestReportDefaultsToTheDefaultResults(t *testing.T) {
	t.Parallel()

	effective := pagesOf(t, "")
	require.Same(t, effective[abi.SurfaceResults], effective[abi.SurfaceReport])
	require.Equal(t, "results", effective[abi.SurfaceResults].Key)
}

// A declared results is what report defaults to: the public report shows
// the package's own results page, not the default one.
func TestReportDefaultsToTheDeclaredResults(t *testing.T) {
	t.Parallel()

	effective := pagesOf(t, `, pages = pages(results = section("custom", grid(stat(m4.value()))))`)
	require.Same(t, effective[abi.SurfaceResults], effective[abi.SurfaceReport])
	require.Equal(t, "custom", effective[abi.SurfaceReport].Key)
	stat := effective[abi.SurfaceReport].Children[0].Children[0]
	require.Equal(t, "stat", stat.Kind)
	require.Equal(t, "m4", stat.Sources[0].Measure)
}

// Measures without a series do not widen the row: still two of them.
func TestDefaultRowWithoutSeries(t *testing.T) {
	t.Parallel()

	src := `
s = step("run", expected = minutes(1))
a = measure("a", unit = "ms", better = "lower")
b = measure("b", unit = "ms", better = "lower")
c = measure("c", unit = "ms", better = "lower")
d = measure("d", unit = "ms", better = "lower")
def stand(i, env):
    return [role("db")]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s)
x = test("acme/x", "0.1.0", inputs = [], stand = stand, steps = [s], measures = [a, b, c, d], run = run)
`
	test, ok := TestOf(exec(t, src)["x"])
	require.True(t, ok)

	effective, err := Effective(test)
	require.NoError(t, err)
	require.Equal(t, []string{"stat:a", "stat:b"}, childKinds(effective[abi.SurfaceRow]))
}

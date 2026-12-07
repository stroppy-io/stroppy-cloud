package decl

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// fmtSrc is a fmt over every kind of argument a placeholder takes.
const fmtSrc = `
s_run = step("run", expected = minutes(1))
version = input.choice("version", ["17", "18"], default = "17")
tps = measure("tps", unit = "reqps", better = "higher", series = metric("sum(rate(tx_total[30s]))"), result = avg(over = s_run))
w = fmt("subject", version = version, value = tps.value(), series = tps.series(),
        peak = metric("max(tx_total)"), lit = {"measure": "fake"}, flag = True, n = 3)
`

// A fmt's remote dependencies are explicit: a measure's value and the
// sources are listed in the widget's sources under their placeholders and
// never written into the params; an input, a literal dict and a literal
// stay in the params, and nothing there is a query.
func TestFmtListsItsRemoteDependencies(t *testing.T) {
	t.Parallel()

	wid, err := WidgetOf(exec(t, fmtSrc)["w"])
	require.NoError(t, err)
	require.Equal(t, kindFmt, wid.Kind)
	require.Equal(t, "subject", wid.Key)

	require.Len(t, wid.Sources, 3, "a measure's value, a measure's series and a source")

	value, series, peak := wid.Sources[0], wid.Sources[1], wid.Sources[2]
	require.Equal(t, abi.SrcMeasureValue, value.Kind)
	require.Equal(t, "tps", value.Measure)
	require.Equal(t, "value", value.Placeholder)
	require.Equal(t, abi.SrcMeasureSeries, series.Kind)
	require.Equal(t, "tps", series.Measure)
	require.Equal(t, "series", series.Placeholder)
	require.Equal(t, abi.SrcMetric, peak.Kind)
	require.Equal(t, "max(tx_total)", peak.Expr)
	require.Equal(t, "peak", peak.Placeholder)

	require.Equal(t, map[string]any{
		"version": map[string]any{"input": "version"},
		"lit":     map[string]any{"measure": "fake"},
		"flag":    true,
		"n":       int64(3),
	}, wid.Params, "a literal dict stays a literal: the params carry no descriptor")

	for _, placeholder := range []string{"value", "series", "peak"} {
		_, inParams := wid.Params[placeholder]
		require.False(t, inParams, "%s is a remote dependency, not a param", placeholder)
	}
}

// On the wire a fmt's sources name the placeholder each fills, so a reader
// batches exactly them and fills the text from the answers.
func TestFmtSourcesOnTheWire(t *testing.T) {
	t.Parallel()

	wid, err := WidgetOf(exec(t, fmtSrc)["w"])
	require.NoError(t, err)

	raw, err := json.Marshal(wid)
	require.NoError(t, err)

	var decoded struct {
		Params  map[string]any `json:"params"`
		Sources []struct {
			Kind        string `json:"kind"`
			Expr        string `json:"expr"`
			Measure     string `json:"measure"`
			Placeholder string `json:"placeholder"`
		} `json:"sources"`
	}
	require.NoError(t, json.Unmarshal(raw, &decoded))

	require.Equal(t, map[string]any{"version": map[string]any{"input": "version"}, "lit": map[string]any{"measure": "fake"}, "flag": true, "n": float64(3)}, decoded.Params)
	require.Equal(t, []string{"value", "series", "peak"}, []string{decoded.Sources[0].Placeholder, decoded.Sources[1].Placeholder, decoded.Sources[2].Placeholder})
	require.Equal(t, abi.SrcMeasureValue, decoded.Sources[0].Kind)
	require.Equal(t, "tps", decoded.Sources[0].Measure)
	require.Equal(t, abi.SrcMeasureSeries, decoded.Sources[1].Kind)
	require.Equal(t, "tps", decoded.Sources[1].Measure, "a measure's series is a reference to the measure, not a copy of its expression")
	require.Equal(t, abi.SrcMetric, decoded.Sources[2].Kind)
	require.Equal(t, "max(tx_total)", decoded.Sources[2].Expr)
}

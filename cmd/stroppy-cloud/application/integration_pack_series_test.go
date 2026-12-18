//go:build integration

package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// seriesTexts are the texts the series module owes its step, measure and
// test, in either language.
const seriesTexts = `{"steps.run": "run", "measures.m": "m", "tests.x": "x"}`

// stdLatency is the latency series expression of the standard helpers
// package, loaded from the working tree's packs as a run loads it.
func stdLatency(t *testing.T, ctx context.Context) string {
	t.Helper()

	root := filepath.Join("..", "..", "..", "packs")
	std, err := version.ParseModule("stroppy/std@v0")
	require.NoError(t, err)

	files, err := resolve.ReadDir(filepath.Join(root, "stroppy", "std@v0"))
	require.NoError(t, err)

	resolved, err := resolve.Resolve(ctx, resolve.DirSource{Root: root}, std, files, nil)
	require.NoError(t, err)

	pkg, err := version.ParseModule("acme/series@v0")
	require.NoError(t, err)

	ver, err := version.Parse("0.1.0")
	require.NoError(t, err)

	module := map[string]host.File{}
	for name, content := range map[string]string{
		"pack.star": `pack(name = "acme/series", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "` + stdVersion(t) + `"}, exports = ["x.star"], locales = "locales")`,
		"x.star": `
load("stroppy/std@v0/stroppy.star", "stroppy")
s_run = step("run", expected = seconds(1))
m = measure("m", unit = "ms", better = "lower")
def stand(i, env):
    return [role("db", count = 1)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
x = test("x", inputs = [], stand = stand, steps = [s_run], measures = [m], run = run)
`,
		"locales/en.json": seriesTexts, "locales/ru.json": seriesTexts,
	} {
		file, err := host.NewFile(name, []byte(content))
		require.NoError(t, err)
		module[name] = file
	}

	resolved.Closure.Put(pkg, ver, module)

	h := host.New(nil, host.DefaultLimits(), nil)
	evaluated, err := h.Evaluate(ctx, resolved.Closure, pkg)
	require.NoError(t, err)
	require.Empty(t, evaluated.Diagnostics, "the series module evaluates")

	loaded, err := h.Load(ctx, resolved.Closure, pkg, "x", map[string]any{})
	require.NoError(t, err)
	t.Cleanup(loaded.Stop)

	moduleGlobals, err := loaded.Thread.Load(loaded.Thread, "stroppy/std@v0/stroppy.star")
	require.NoError(t, err)

	release, err := starlark.Call(loaded.Thread, moduleGlobals["release"], starlark.Tuple{starlark.String("6.6.0")}, nil)
	require.NoError(t, err)

	latency, err := release.(starlark.HasAttrs).Attr("latency_ms")
	require.NoError(t, err)

	text, ok := starlark.AsString(latency)
	require.True(t, ok, "latency_ms is a string, got %s", latency.Type())

	return text
}

// pushHistogram writes one cumulative sample of a latency histogram for
// every transaction, at Victoria's own clock: `count` iterations fell in
// the bucket (1, 10] so far, none below 1.
func pushHistogram(t *testing.T, base string, txs []string, count int) {
	t.Helper()

	lines := []string{}
	for _, tx := range txs {
		lines = append(lines,
			fmt.Sprintf(`stroppy_tx_total_duration_bucket{le="1",tx_name="%s"} 0`, tx),
			fmt.Sprintf(`stroppy_tx_total_duration_bucket{le="10",tx_name="%s"} %d`, tx, count),
			fmt.Sprintf(`stroppy_tx_total_duration_bucket{le="+Inf",tx_name="%s"} %d`, tx, count),
		)
	}

	res, err := http.Post(base+"/api/v1/import/prometheus", "text/plain", strings.NewReader(strings.Join(lines, "\n")+"\n"))
	require.NoError(t, err)
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "import: %s", body)
}

// querySeries asks Victoria for an expression until it answers series.
func querySeries(t *testing.T, base, expr string, want int) []struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value"`
} {
	t.Helper()

	var last []byte

	for attempt := 0; attempt < 20; attempt++ {
		res, err := http.Get(base + "/api/v1/query?query=" + url.QueryEscape(expr))
		require.NoError(t, err)

		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()

		var out struct {
			Data struct {
				Result []struct {
					Metric map[string]string `json:"metric"`
					Value  []any             `json:"value"`
				} `json:"result"`
			} `json:"data"`
		}

		require.NoError(t, json.Unmarshal(raw, &out), "victoria: %s", raw)
		if len(out.Data.Result) >= want {
			return out.Data.Result
		}

		last = raw
		time.Sleep(500 * time.Millisecond)
	}

	t.Fatalf("victoria never answered %d series for %s; its last answer: %s", want, expr, last)

	return nil
}

// The latency source of std answers one series per transaction and rank
// from a real Victoria, each labelled with its rank and carrying the
// histogram's quantile: with every iteration in the bucket (1, 10], the
// rank r is 1 + 9r.
func TestIntegrationLatencySeries(t *testing.T) {
	ctx := context.Background()
	// A test writes and asks at once: the instance shows samples from a
	// second old instead of its half-minute default.
	_, base, err := startStore(ctx, "victoriametrics/victoria-metrics:v1.151.0", "8428/tcp", "-search.latencyOffset=1s")
	require.NoError(t, err)

	// A rank's rate needs two samples: the histogram at zero, then the same
	// a few seconds on with the hundred iterations.
	txs := []string{"new_order", "payment"}
	pushHistogram(t, base, txs, 0)

	expr := stdLatency(t, ctx)
	time.Sleep(4 * time.Second)
	pushHistogram(t, base, txs, 100)

	series := querySeries(t, base, expr, len(txs)*4)
	require.Len(t, series, len(txs)*4, "a series per transaction and rank")

	ranks := map[string]float64{"0.5": 0.5, "0.9": 0.9, "0.95": 0.95, "0.99": 0.99}
	seen := map[string]bool{}
	for _, s := range series {
		tx, labelled := s.Metric["tx"]
		require.True(t, labelled, "a series keeps its transaction: %v", s.Metric)
		require.Contains(t, txs, tx)

		rank, labelled := s.Metric["quantile"]
		require.True(t, labelled, "a series carries its rank: %v", s.Metric)
		require.Contains(t, ranks, rank)

		text, ok := s.Value[1].(string)
		require.True(t, ok, "the value is a string in Victoria's JSON")
		value, err := strconv.ParseFloat(text, 64)
		require.NoError(t, err)
		require.InDelta(t, 1+9*ranks[rank], value, 0.05, "%s at rank %s", tx, rank)

		seen[tx+"/"+rank] = true
	}

	require.Len(t, seen, len(txs)*4, "every transaction carries every rank")
}

func TestIntegrationVictoriaFiltersBeforeAggregate(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	end := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	at := end.Add(-2 * time.Second).UnixMilli()
	sample := func(run string, value int) string {
		return fmt.Sprintf(`{"metric":{"__name__":"pack_scope_sample",%q:%q},"values":[%d],"timestamps":[%d]}`+"\n", spec.ScopeRun, run, value, at)
	}
	payload := sample("ours", 42) + sample("other", 999)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		victoriaMetricsURL+"/api/v1/import", strings.NewReader(payload))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusNoContent, response.StatusCode)

	expr, err := check.ScopeMetricQuery("last_over_time((sum(pack_scope_sample))[5s:1s])", map[string]string{spec.ScopeRun: "ours"})
	require.NoError(t, err)
	params := url.Values{"query": {expr}, "time": {end.Format(time.RFC3339Nano)}}

	// A fresh Victoria shows an import after about eight seconds.
	eventually(t, 30*time.Second, func() bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			victoriaMetricsURL+"/api/v1/query?"+params.Encode(), http.NoBody)
		require.NoError(t, err)
		res, err := client.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()

		var response struct {
			Data struct {
				Result []struct {
					Value []json.RawMessage `json:"value"`
				} `json:"result"`
			} `json:"data"`
		}
		require.Equal(t, http.StatusOK, res.StatusCode)
		require.NoError(t, json.NewDecoder(res.Body).Decode(&response))
		if len(response.Data.Result) == 0 {
			return false
		}
		require.Len(t, response.Data.Result, 1)
		require.Len(t, response.Data.Result[0].Value, 2)
		require.Equal(t, `"42"`, string(response.Data.Result[0].Value[1]))

		return true
	})
}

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

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// latencyPick is the latency expression the Metrics tab of the shipped TPC-C
// opens with, read from the working tree as a run loads it.
func latencyPick(t *testing.T, ctx context.Context) string {
	t.Helper()

	root := filepath.Join("..", "..", "..")
	module, resolved, err := resolve.Dir(ctx, resolve.DirSource{Root: filepath.Join(root, "packs")}, filepath.Join(root, "tests", "tpcc-postgres"))
	require.NoError(t, err)

	evaluated, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).Evaluate(ctx, resolved.Closure, module)
	require.NoError(t, err)
	require.NotNil(t, evaluated.Test)

	for _, pick := range evaluated.Test.Metrics {
		if pick.Key == "latency" {
			return pick.Expr
		}
	}

	t.Fatal("the shipped TPC-C opens its metrics without the latency")

	return ""
}

// pushHistogram writes one cumulative sample of two transactions' histograms
// at Victoria's own clock: `count` payments fell in the bucket (1, 10] so far
// and as many new orders in (10, 100], none elsewhere.
func pushHistogram(t *testing.T, base string, count int) {
	t.Helper()

	lines := []string{
		`stroppy_tpcc_payment_duration_bucket{le="1"} 0`,
		fmt.Sprintf(`stroppy_tpcc_payment_duration_bucket{le="10"} %d`, count),
		fmt.Sprintf(`stroppy_tpcc_payment_duration_bucket{le="100"} %d`, count),
		fmt.Sprintf(`stroppy_tpcc_payment_duration_bucket{le="+Inf"} %d`, count),
		`stroppy_tpcc_new_order_duration_bucket{le="1"} 0`,
		`stroppy_tpcc_new_order_duration_bucket{le="10"} 0`,
		fmt.Sprintf(`stroppy_tpcc_new_order_duration_bucket{le="100"} %d`, count),
		fmt.Sprintf(`stroppy_tpcc_new_order_duration_bucket{le="+Inf"} %d`, count),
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

// The latency pick answers one line per rank from a real Victoria, each
// labelled with its rank and carrying the quantile of all transactions
// together: the payments fill the lower half up to 10, the new orders the
// upper half, so a rank r from 0.5 up is 10 + 90(2r - 1).
func TestIntegrationLatencySeries(t *testing.T) {
	ctx := context.Background()
	// A test writes and asks at once: the instance shows samples from a
	// second old instead of its half-minute default.
	_, base, err := startStore(ctx, "victoriametrics/victoria-metrics:v1.151.0", "8428/tcp", "-search.latencyOffset=1s")
	require.NoError(t, err)

	// A rank's rate needs two samples: the histogram at zero, then the same
	// a few seconds on with a hundred of each transaction.
	pushHistogram(t, base, 0)

	expr := latencyPick(t, ctx)
	time.Sleep(4 * time.Second)
	pushHistogram(t, base, 100)

	ranks := map[string]float64{"0.5": 0.5, "0.95": 0.95, "0.99": 0.99}
	series := querySeries(t, base, expr, len(ranks))
	require.Len(t, series, len(ranks), "a line per rank")

	seen := map[string]bool{}
	for _, s := range series {
		rank, labelled := s.Metric["quantile"]
		require.True(t, labelled, "a line carries its rank: %v", s.Metric)
		require.Contains(t, ranks, rank)

		text, ok := s.Value[1].(string)
		require.True(t, ok, "the value is a string in Victoria's JSON")
		value, err := strconv.ParseFloat(text, 64)
		require.NoError(t, err)
		require.InDelta(t, 10+90*(2*ranks[rank]-1), value, 0.05, "rank %s", rank)

		seen[rank] = true
	}

	require.Len(t, seen, len(ranks), "every rank answers")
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

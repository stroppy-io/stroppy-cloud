package api

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/packpages"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// A test's picks reach the contract as they were declared: a name with how
// it is read, or an expression alone.
func TestPackTestManifestCarriesItsPicks(t *testing.T) {
	t.Parallel()
	manifest := &abi.TestManifest{Key: "t", Metrics: []abi.PickM{
		{Key: "tx", Name: "stroppy_transactions_total", Fn: "rate", By: []string{"tx_name"}, Agg: "max"},
		{Key: "p95", Expr: "histogram_quantile(0.95, sum by (le) (rate(x[1m])))"},
	}}

	out := packTestManifestOf(manifest)

	require.Equal(t, []oas.PackMetricPick{
		{
			Key: "tx", Name: oas.NewOptString("stroppy_transactions_total"),
			Fn: oas.NewOptMetricSeriesFn("rate"), By: []string{"tx_name"}, Agg: oas.NewOptMetricSeriesAgg("max"),
		},
		{Key: "p95", Expr: oas.NewOptString("histogram_quantile(0.95, sum by (le) (rate(x[1m])))")},
	}, out.Metrics)
}

// A run's picks answer with their word and what to read.
func TestMetricPicksOfARun(t *testing.T) {
	t.Parallel()

	out := metricPicksOf([]packpages.Pick{
		{Key: "tx", Title: "Transactions per second", Source: abi.PickM{Key: "tx", Name: "stroppy_transactions_total", Fn: "rate"}},
	})

	require.Equal(t, []oas.RunMetricPick{{
		Key: "tx", Title: "Transactions per second",
		Source: oas.PackMetricPick{Key: "tx", Name: oas.NewOptString("stroppy_transactions_total"), Fn: oas.NewOptMetricSeriesFn("rate")},
	}}, out)
}

package packs_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// workloadMetrics are the blocks every workload's Metrics tab opens with.
var workloadMetrics = []string{
	"metrics_throughput", "metrics_transactions", "metrics_latency", "metrics_errors", "metrics_cpu", "metrics_memory",
}

var (
	pgMetrics        = []string{"metrics_pg_sessions", "metrics_pg_cache", "metrics_pg_rows", "metrics_pg_lag"}
	mysqlMetrics     = []string{"metrics_mysql_threads", "metrics_mysql_cache", "metrics_mysql_slow"}
	cockroachMetrics = []string{"metrics_crdb_transactions", "metrics_crdb_statements", "metrics_crdb_latency", "metrics_crdb_cpu"}
)

// Every workload test opens its Metrics tab on the package's own page: the
// workload's blocks, then its engine's.
func TestWorkloadTestsCarryAMetricsPage(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"stroppy/postgres-tpcc@v0/tpcc":             pgMetrics,
		"stroppy/postgres-tpcc@v0/tpcc_orioledb":    pgMetrics,
		"stroppy/postgres-tpcds@v0/tpcds_greenplum": pgMetrics,
		"stroppy/postgres-tpcc@v0/tpcc_mysql":       mysqlMetrics,
		"stroppy/postgres-tpcb@v0/tpcb_mariadb":     mysqlMetrics,
		"stroppy/postgres-tpcc@v0/tpcc_cockroach":   cockroachMetrics,
		"stroppy/postgres-tpcc@v0/tpcc_ydb":         {"metrics_ydb_load"},
		"stroppy/postgres-tpcc@v0/tpcc_picodata": {
			"metrics_pico_queries", "metrics_pico_latency", "metrics_pico_conflicts",
		},
	}
	for address, engine := range cases {
		t.Run(address, func(t *testing.T) {
			t.Parallel()

			path, key, found := strings.Cut(address, "@v0/")
			require.True(t, found)

			pkg, err := version.ParseModule(path + "@v0")
			require.NoError(t, err)

			files, err := resolve.ReadDir(filepath.FromSlash(path + "@v0"))
			require.NoError(t, err)

			resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: "."}, pkg, files, nil)
			require.NoError(t, err)

			report, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).Evaluate(t.Context(), resolved.Closure, pkg)
			require.NoError(t, err)

			index := slices.IndexFunc(report.Tests, func(test *abi.TestManifest) bool { return test.Key == key })
			require.NotEqual(t, -1, index, "no test %s", key)

			got := sectionKeys(report.Tests[index].Pages[abi.SurfaceMetrics])
			require.Equal(t, append(slices.Clone(workloadMetrics), engine...), got)
		})
	}
}

// sectionKeys are the keys of a widget tree's sections, in reading order.
func sectionKeys(widget *abi.Widget) []string {
	if widget == nil {
		return nil
	}

	out := []string{}
	if widget.Kind == "section" {
		out = append(out, widget.Key)
	}

	for _, child := range widget.Children {
		out = append(out, sectionKeys(child)...)
	}

	return out
}

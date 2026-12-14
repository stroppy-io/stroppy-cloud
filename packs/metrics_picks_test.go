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

// workloadMetrics are the picks every workload's Metrics tab opens with, in order.
var workloadMetrics = []string{"tps", "qps", "transactions", "latency", "errors", "cpu", "memory"}

// linesOf are the values of the label that tells the lines of an expression
// apart. A Starlark `or` between two string literals answers the first one:
// an expression meant to draw three lines drew one, and nothing said so.
var linesOf = map[string][]string{
	"latency":           {"0.5", "0.95", "0.99"},
	"errors":            {"terminal", "failed query"},
	"pg_rows":           {"returned", "fetched", "written"},
	"mysql_threads":     {"running", "connected"},
	"crdb_transactions": {"commit", "abort"},
	"crdb_statements":   {"select", "insert", "update", "delete"},
}

var (
	pgMetrics        = []string{"pg_sessions", "pg_cache", "pg_rows", "pg_lag"}
	mysqlMetrics     = []string{"mysql_threads", "mysql_cache", "mysql_slow"}
	cockroachMetrics = []string{"crdb_transactions", "crdb_statements", "crdb_latency", "crdb_cpu"}
)

// Every workload test declares the picks of its Metrics tab: the workload's,
// then its engine's; each reads a stored name with its settings or a whole
// expression, never both.
func TestWorkloadTestsDeclareTheirPicks(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"stroppy/postgres-tpcc@v0/tpcc":             pgMetrics,
		"stroppy/postgres-tpcc@v0/tpcc_orioledb":    pgMetrics,
		"stroppy/postgres-tpcds@v0/tpcds_greenplum": pgMetrics,
		"stroppy/postgres-tpcc@v0/tpcc_mysql":       mysqlMetrics,
		"stroppy/postgres-tpcb@v0/tpcb_mariadb":     mysqlMetrics,
		"stroppy/postgres-tpcc@v0/tpcc_cockroach":   cockroachMetrics,
		"stroppy/postgres-tpcc@v0/tpcc_ydb":         {"ydb_load"},
		"stroppy/postgres-tpcc@v0/tpcc_picodata":    {"pico_queries", "pico_latency", "pico_conflicts"},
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

			picks := report.Tests[index].Metrics
			got := make([]string, 0, len(picks))
			for _, pick := range picks {
				got = append(got, pick.Key)
				require.Equal(t, 1, sources(pick), "%s: one of name or expr: %+v", pick.Key, pick)
				if pick.Expr != "" {
					require.Empty(t, pick.Fn)
					require.Empty(t, pick.By)
					require.Empty(t, pick.Agg)

					for _, value := range linesOf[pick.Key] {
						require.Contains(t, pick.Expr, `"`+value+`"`, "%s: every line is in the expression", pick.Key)
					}
				}
			}
			require.Equal(t, append(slices.Clone(workloadMetrics), engine...), got)
		})
	}
}

func sources(pick abi.PickM) int {
	n := 0
	if pick.Name != "" {
		n++
	}
	if pick.Expr != "" {
		n++
	}
	return n
}

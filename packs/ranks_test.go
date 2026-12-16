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

// A workload ranks runs against runs of the same stand: the inputs the
// engine's stand name reads (version, topology), then the workload's scale.
// PostgreSQL 16 and 17, or one node against three, never share a table.
func TestWorkloadRanksCompareTheStand(t *testing.T) {
	t.Parallel()

	cases := map[string][]string{
		"stroppy/postgres-tpcc@v0/tpcc":           {"version", "replicas", "ha", "pgbouncer", "warehouses"},
		"stroppy/postgres-tpcc@v0/tpcc_orioledb":  {"image_tag", "replicas", "warehouses"},
		"stroppy/postgres-tpcc@v0/tpcc_mysql":     {"version", "replication", "replicas", "proxysql", "warehouses"},
		"stroppy/postgres-tpcc@v0/tpcc_mariadb":   {"version", "replication", "galera_nodes", "replicas", "proxysql", "maxscale", "warehouses"},
		"stroppy/postgres-tpcc@v0/tpcc_cockroach": {"version", "nodes", "haproxy", "warehouses"},
		"stroppy/postgres-tpcc@v0/tpcc_ydb":       {"version", "fault_tolerance", "storage_nodes", "warehouses"},
		"stroppy/postgres-tpcc@v0/tpcc_picodata":  {"version", "nodes", "haproxy", "warehouses"},
		"stroppy/postgres-tpch@v0/tpch_full":      {"version", "replicas", "ha", "pgbouncer", "scale_factor"},
		"stroppy/postgres-tpcds@v0/tpcds":         {"version", "replicas", "ha", "pgbouncer", "scale_factor"},
	}
	for address, want := range cases {
		t.Run(address, func(t *testing.T) {
			t.Parallel()

			test := manifestOf(t, address)
			require.Len(t, test.Ranks, 1)

			got := slices.Clone(test.Ranks[0].CompareBy)
			slices.Sort(got)
			expected := slices.Clone(want)
			slices.Sort(expected)
			require.Equal(t, expected, got)
		})
	}
}

// manifestOf evaluates the package of a test address and answers the test.
func manifestOf(t *testing.T, address string) *abi.TestManifest {
	t.Helper()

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

	return report.Tests[index]
}

package packs_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// A launch field keeps the bounds the v0.7 form gave it — stroppy itself
// states fewer, and runs a TPC-C with no warehouses or a negative number of
// workers to its own confusion — and the form states before anything is
// provisioned what stroppy refuses at define time.
func TestLaunchFormOfScriptParameters(t *testing.T) {
	t.Parallel()

	cases := []struct {
		test  string
		key   string
		value any
		refus bool
	}{
		{"stroppy/postgres-tpcc@v0/tpcc", "warehouses", 100000, false},
		{"stroppy/postgres-tpcc@v0/tpcc", "warehouses", 100001, true},
		{"stroppy/postgres-tpcc@v0/tpcc", "warehouse_start", 1, false},
		{"stroppy/postgres-tpcc@v0/tpcc", "warehouse_start", 0, true},
		{"stroppy/postgres-tpcc@v0/tpcc", "warehouse_start", 100001, true},
		{"stroppy/postgres-tpcc@v0/tpcc", "retry_attempts", 1, false},
		{"stroppy/postgres-tpcc@v0/tpcc", "retry_attempts", 100, false},
		{"stroppy/postgres-tpcc@v0/tpcc", "retry_attempts", 0, true},
		{"stroppy/postgres-tpcc@v0/tpcc", "retry_attempts", 101, true},
		{"stroppy/postgres-tpcc@v0/tpcc", "load_workers", 0, false},
		{"stroppy/postgres-tpcc@v0/tpcc", "load_workers", 1024, false},
		{"stroppy/postgres-tpcc@v0/tpcc", "load_workers", -1, true},
		{"stroppy/postgres-tpcc@v0/tpcc", "load_workers", 1025, true},
		{"stroppy/postgres-tpcb@v0/tpcb", "branches", 100000, false},
		{"stroppy/postgres-tpcb@v0/tpcb", "branches", 100001, true},
		{"stroppy/postgres-tpch@v0/tpch", "scale_factor", 10000.0, false},
		{"stroppy/postgres-tpch@v0/tpch", "scale_factor", 10001.0, true},
		{"stroppy/postgres-tpch@v0/tpch", "streams", 64, true}, // the default run measures for a duration
		{"stroppy/postgres-tpch@v0/tpch", "streams", map[string]any{
			"streams": 4, "runs": []any{map[string]any{"executor": "constant-vus", "vus": 8, "duration": "1m"}},
		}, true},
		{"stroppy/postgres-tpcc@v0/tpcc", "terminal_model", map[string]any{"terminal_model": "strict"}, false},
		{"stroppy/postgres-tpcc@v0/tpcc", "terminal_model", map[string]any{
			"terminal_model": "strict", "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 8, "iterations": 1}},
		}, true},
		{"stroppy/postgres-tpch@v0/tpch", "streams", 65, true},
		{"stroppy/postgres-tpch@v0/tpch", "query_seed", map[string]any{
			"query_seed": 2147483646, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 1, "iterations": 1}},
		}, false},
		{"stroppy/postgres-tpch@v0/tpch", "streams", map[string]any{
			"streams": 64, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 64, "iterations": 64}},
		}, false},
		{"stroppy/postgres-tpch@v0/tpch", "streams", map[string]any{
			"streams": 64, "query_stream": 1, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 64, "iterations": 64}},
		}, true},
		{"stroppy/external@v0/tpcc_pg", "driver", map[string]any{"driver": map[string]any{"default_insert_method": "columnar"}}, false},
		{"stroppy/external@v0/tpcc_pg", "pg_unlogged", true, false},
		{"stroppy/postgres-tpch@v0/tpch", "query_seed", 2147483647, true},
		{"stroppy/postgres-tpcds@v0/tpcds", "scale_factor", 10000.0, false},
		{"stroppy/postgres-tpcds@v0/tpcds", "scale_factor", 10001.0, true},
		{"stroppy/postgres-tpcds@v0/tpcds", "streams", 64, false},
		{"stroppy/postgres-tpcds@v0/tpcds", "streams", 65, true},
		{"stroppy/external@v0/tpcc_pg", "warehouses", 100000, false},
		{"stroppy/external@v0/tpcc_pg", "warehouses", 100001, true},
		{"stroppy/postgres-tpcds@v0/tpcds", "ydb_store_mode", "diagonal", true},
		// The PostgreSQL topology rules of the v0.7 form.
		{"stroppy/postgres-tpcb@v0/tpcb", "sync_replicas", map[string]any{"sync_replicas": 3, "replicas": 1}, true},
		{"stroppy/postgres-tpcb@v0/tpcb", "sync_replicas", map[string]any{"sync_replicas": 1, "replicas": 1}, false},
		{"stroppy/postgres-tpcb@v0/tpcb", "ha", map[string]any{"ha": "patroni", "replicas": 0}, true},
		{"stroppy/postgres-tpcb@v0/tpcb", "ha", map[string]any{"ha": "patroni", "replicas": 1}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_picodata", "tiers", map[string]any{"tiers": []any{
			map[string]any{"name": "default"}, map[string]any{"name": "default"},
		}}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_picodata", "tiers", map[string]any{"tiers": []any{map[string]any{"name": "other"}}}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_picodata", "tiers", map[string]any{"tiers": []any{map[string]any{"name": "default", "instances": 65}}}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_picodata", "tiers", map[string]any{"tiers": []any{
			map[string]any{"name": "default"}, map[string]any{"name": "cold", "can_vote": false},
		}}, false},
		// A new row of a list of steps names no step until one is chosen.
		{"stroppy/postgres-tpcb@v0/tpcb", "runs", map[string]any{
			"runs": []any{map[string]any{"executor": "constant-vus", "vus": 8, "duration": "1m", "steps": []any{nil}}},
		}, true},
		{"stroppy/postgres-tpcb@v0/tpcb", "runs", map[string]any{
			"runs": []any{map[string]any{"executor": "constant-vus", "vus": 8, "duration": "1m", "steps": []any{"workload"}}},
		}, false},
		// What stroppy refuses at define time.
		{"stroppy/postgres-tpch@v0/tpch", "streams", 64, true}, // the run brings constant VUs
		{"stroppy/external@v0/tpcc_mysql", "driver", map[string]any{"driver": map[string]any{"default_insert_method": "columnar"}}, true},
		{"stroppy/postgres-tpch@v0/tpch", "refresh_set", 2, true}, // without the refresh functions
	}

	for _, tc := range cases {
		t.Run(tc.test+"/"+tc.key, func(t *testing.T) {
			t.Parallel()

			// A case gives one field, or a whole launch where a rule reads more.
			var inputs map[string]any

			switch value := tc.value.(type) {
			case map[string]any:
				inputs = value
			default:
				inputs = map[string]any{tc.key: value}
			}

			line, key, found := strings.Cut(tc.test, "@v0/")
			require.True(t, found, tc.test)

			dir := line + "@v0"

			pkg, err := version.ParseModule(dir)
			require.NoError(t, err)

			files, err := resolve.ReadDir(filepath.FromSlash(dir))
			require.NoError(t, err)

			resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: "."}, pkg, files, nil)
			require.NoError(t, err)

			report, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).Evaluate(t.Context(), resolved.Closure, pkg)
			require.NoError(t, err)

			var schema schemapb.Schema

			found = false

			for _, test := range report.Tests {
				if test.Key == key {
					found = true
					require.NoError(t, (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(test.Schema, &schema))
				}
			}

			require.True(t, found, "the test %s: %v", key, report.Diagnostics)

			require.NotNil(t, schema.GetFields(), "the test's form")

			_, validation, err := schema.Bake(inputs)
			require.NoError(t, err)
			require.Equal(t, tc.refus, validation.Blocking(), "%s = %v: %s", tc.key, tc.value, validation.String())
		})
	}
}

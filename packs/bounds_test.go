package packs_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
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
		// The seed and the stream ids together stay under stroppy's modulus.
		{"stroppy/postgres-tpch@v0/tpch", "query_seed", map[string]any{
			"query_seed": 2147483646, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 1, "iterations": 1}},
		}, true},
		{"stroppy/postgres-tpch@v0/tpch", "query_seed", map[string]any{
			"query_seed": 2147483645, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 1, "iterations": 1}},
		}, false},
		// The single stream of the refresh functions has the id 0.
		{"stroppy/postgres-tpch@v0/tpch", "query_seed", map[string]any{
			"query_seed": 2147483646, "refresh_functions": true, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 1, "iterations": 1}},
		}, false},
		{"stroppy/postgres-tpch@v0/tpch", "query_seed", map[string]any{
			"query_seed": 2147483641, "query_stream": 5, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 1, "iterations": 1}},
		}, false},
		{"stroppy/postgres-tpch@v0/tpch", "query_seed", map[string]any{
			"query_seed": 2147483642, "query_stream": 5, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 1, "iterations": 1}},
		}, true},
		{"stroppy/postgres-tpch@v0/tpch", "refresh_functions", map[string]any{
			"refresh_functions": true, "query_stream": 0, "refresh_set": 999, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 1, "iterations": 1}},
		}, false},
		{"stroppy/postgres-tpch@v0/tpch", "query_seed", map[string]any{
			"query_seed": 2147483640, "streams": 8, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 8, "iterations": 8}},
		}, true},
		// The refresh functions take the power order, and leave room for their sets.
		{"stroppy/postgres-tpch@v0/tpch", "refresh_functions", map[string]any{
			"refresh_functions": true, "query_stream": 1, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 1, "iterations": 1}},
		}, true},
		{"stroppy/postgres-tpch@v0/tpch", "refresh_functions", map[string]any{
			"refresh_functions": true, "streams": 8, "refresh_set": 995, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 8, "iterations": 8}},
		}, true},
		{"stroppy/postgres-tpch@v0/tpch", "refresh_functions", map[string]any{
			"refresh_functions": true, "streams": 8, "refresh_set": 992, "runs": []any{map[string]any{"executor": "shared-iterations", "vus": 8, "iterations": 8}},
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
		// The topologies the engines refuse, stated by the form as the stand
		// would: MySQL's and MariaDB's replications and routers.
		{"stroppy/postgres-tpcb@v0/tpcb_mysql", "replicas", map[string]any{"replication": "async", "replicas": 0}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_mysql", "replicas", map[string]any{"replication": "semi_sync", "replicas": 0}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_mysql", "replicas", map[string]any{"replication": "semi_sync", "replicas": 1}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_mysql", "replicas", map[string]any{"replication": "group", "replicas": 1}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_mysql", "replicas", map[string]any{"replication": "group", "replicas": 2}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_mysql", "semi_sync_wait_for_slave_count", map[string]any{
			"replication": "semi_sync", "replicas": 1, "semi_sync_wait_for_slave_count": 2,
		}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_mysql", "semi_sync_wait_for_slave_count", map[string]any{
			"replication": "semi_sync", "replicas": 1, "semi_sync_wait_for_slave_count": 1,
		}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_mariadb", "replicas", map[string]any{"replication": "semi_sync", "replicas": 0}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_mariadb", "replicas", map[string]any{"replication": "semi_sync", "replicas": 1}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_mariadb", "galera_nodes", map[string]any{"replication": "galera"}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_mariadb", "galera_nodes", map[string]any{"replication": "galera", "galera_nodes": 4}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_mariadb", "galera_nodes", map[string]any{"replication": "galera", "replicas": 1}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_mariadb", "maxscale", map[string]any{"maxscale": true}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_mariadb", "maxscale", map[string]any{"maxscale": true, "proxysql": 1}, true},
		// CockroachDB's and YDB's shapes.
		{"stroppy/postgres-tpcb@v0/tpcb_cockroach", "nodes", map[string]any{"nodes": 3}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_cockroach", "nodes", map[string]any{"nodes": 4}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_ydb", "storage_nodes", map[string]any{"storage_nodes": 1}, false},
		// Storage without erasure is any number of nodes, as the v0.7 stands did.
		{"stroppy/postgres-tpcb@v0/tpcb_ydb", "storage_nodes", map[string]any{"storage_nodes": 2}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_ydb", "storage_nodes", map[string]any{"fault_tolerance": "block-4-2", "storage_nodes": 7}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_ydb", "storage_nodes", map[string]any{"fault_tolerance": "block-4-2", "storage_nodes": 8}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_ydb", "storage_nodes", map[string]any{"fault_tolerance": "mirror-3-dc", "storage_nodes": 8}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_ydb", "storage_nodes", map[string]any{"fault_tolerance": "mirror-3-dc", "storage_nodes": 9}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_ydb", "storage_nodes", map[string]any{"storage_nodes": 3}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_ydb", "storage_nodes", map[string]any{"fault_tolerance": "mirror-3-dc", "storage_nodes": 10}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_ydb", "storage_nodes", map[string]any{"fault_tolerance": "mirror-3-dc", "storage_nodes": 12}, false},
		// A Picodata tier is whole replica sets, and the modes of 26.2 are its own.
		{"stroppy/postgres-tpcb@v0/tpcb_picodata", "tiers", map[string]any{"tiers": []any{
			map[string]any{"name": "default", "instances": 4, "replication_factor": 3},
		}}, true},
		{"stroppy/postgres-tpcb@v0/tpcb_picodata", "tiers", map[string]any{"tiers": []any{
			map[string]any{"name": "default", "instances": 6, "replication_factor": 3},
		}}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_picodata", "tiers", map[string]any{"tiers": []any{
			map[string]any{"name": "default", "wal_mode": "fsync"},
		}}, true}, // 26.1
		{"stroppy/postgres-tpcb@v0/tpcb_picodata", "tiers", map[string]any{"version": "26.2", "tiers": []any{
			map[string]any{"name": "default", "wal_mode": "fsync"},
		}}, false},
		{"stroppy/postgres-tpcb@v0/tpcb_picodata", "tiers", map[string]any{"version": "25.3", "tiers": []any{
			map[string]any{"name": "default", "replication_mode": "sync"},
		}}, true},
		// Every engine's scale bounds are the v0.7 form's.
		{"stroppy/noop@v0/tpcc", "warehouses", 100000, false},
		{"stroppy/noop@v0/tpcc", "warehouses", 100001, true},
		{"stroppy/noop@v0/tpch", "scale_factor", 10000.0, false},
		{"stroppy/noop@v0/tpch", "scale_factor", 10001.0, true},
		{"stroppy/noop@v0/tpch", "scale_factor", 0.0009, true},
		{"stroppy/noop@v0/tpcds", "scale_factor", 10001.0, true},
		{"stroppy/ydb-managed@v0/tpcc_dedicated", "warehouses", 100000, false},
		{"stroppy/ydb-managed@v0/tpcc_dedicated", "warehouses", 100001, true},
		{"stroppy/ydb-managed@v0/tpch_dedicated", "scale_factor", 10000.0, false},
		{"stroppy/ydb-managed@v0/tpch_dedicated", "scale_factor", 10001.0, true},
		{"stroppy/ydb-managed@v0/tpcb_serverless", "location_id", "", true},
		{"stroppy/custom@v0/tpcb_mysql", "data_dir", "var/lib", true},
		{"stroppy/custom@v0/tpcb_mysql", "data_dir", "/var/lib/mysql", false},
	}

	for _, tc := range cases {
		t.Run(tc.test+"/"+tc.key, func(t *testing.T) {
			t.Parallel()

			// A case gives one field, or a whole launch where a rule reads more.
			inputs := map[string]any{tc.key: tc.value}
			if whole, ok := tc.value.(map[string]any); ok {
				inputs = whole
			}

			validation := bakeForm(t, tc.test, inputs)
			require.Equal(t, tc.refus, validation.Blocking(), "%s = %v: %s", tc.key, tc.value, validation.String())
		})
	}
}

// A form starts empty, and a row of a list is typed field by field. No rule
// of any package fails to evaluate on such a launch: a failed rule hides
// every other finding of the form.
func TestLaunchFormRulesSurviveAnUnfinishedLaunch(t *testing.T) {
	t.Parallel()

	dirs, err := filepath.Glob("stroppy/*@v0")
	require.NoError(t, err)
	require.NotEmpty(t, dirs)

	for _, dir := range dirs {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()

			// An engine package has no test of its own.
			for key, form := range packageForms(t, dir) {
				for _, launch := range unfinishedLaunches(form) {
					inputs := launch()
					_, validation, err := form.Bake(inputs)
					require.NoError(t, err)

					for _, found := range validation.GetErrors() {
						require.NotEqual(t, schemapb.ErrorCode_ERROR_CODE_EXPR_ERROR, found.GetCode(),
							"%s: rule %s: %s", key, found.GetRuleId(), found.GetMessage())
					}
				}
			}
		})
	}
}

// unfinishedLaunches builds an empty launch, one with every field at its
// default, and both with every list of rows holding a row in each state of
// being typed: empty, and one field given. Each call bakes a fresh copy:
// baking fills a launch with its defaults in place.
func unfinishedLaunches(form *schemapb.Schema) []func() map[string]any {
	typed := func() map[string]any {
		launch := map[string]any{}
		for _, field := range form.GetFields() {
			if value := sample(field); value != nil {
				launch[field.GetName()] = value
			}
		}

		return launch
	}

	launches := []func() map[string]any{
		func() map[string]any { return map[string]any{} },
		typed,
	}

	for _, field := range form.GetFields() {
		for _, item := range field.GetList().GetItems() {
			if item.GetObject() == nil {
				continue
			}

			rows := []func() map[string]any{func() map[string]any { return map[string]any{} }}
			for _, part := range item.GetObject().GetSchema().GetFields() {
				if sample(part) == nil {
					continue
				}

				rows = append(rows, func() map[string]any {
					return map[string]any{part.GetName(): sample(part)}
				})
			}

			for _, row := range rows {
				launches = append(launches, row, func() map[string]any {
					launch := typed()
					launch[field.GetName()] = []any{nil, row()}

					return launch
				})
			}
		}
	}

	return launches
}

// sample is a value of a field's kind: the field's default where it has one.
func sample(field *schemapb.Schema_Field) any {
	switch kind := field.GetKind().(type) {
	case *schemapb.Schema_Field_String_:
		return kind.String_.GetDefault()
	case *schemapb.Schema_Field_Bool_:
		return kind.Bool.GetDefault()
	case *schemapb.Schema_Field_Int32_:
		return kind.Int32.GetDefault()
	case *schemapb.Schema_Field_Int64_:
		return kind.Int64.GetDefault()
	case *schemapb.Schema_Field_Uint32:
		return kind.Uint32.GetDefault()
	case *schemapb.Schema_Field_Uint64:
		return kind.Uint64.GetDefault()
	case *schemapb.Schema_Field_Float_:
		return kind.Float.GetDefault()
	case *schemapb.Schema_Field_Double_:
		return kind.Double.GetDefault()
	case *schemapb.Schema_Field_Choice_:
		return kind.Choice.GetDefault().ToGo()
	case *schemapb.Schema_Field_Duration_:
		return kind.Duration.GetDefault().AsDuration()
	case *schemapb.Schema_Field_List_:
		items := make([]any, 0, len(kind.List.GetItems()))
		for _, item := range kind.List.GetItems() {
			if value := sample(item); value != nil {
				items = append(items, value)
			}
		}

		return items
	case *schemapb.Schema_Field_Object_:
		return map[string]any{}
	}

	return nil
}

// bakeForm bakes a launch through the real form of a test, as the server does
// before a run.
func bakeForm(t *testing.T, test string, inputs map[string]any) *schemapb.ValidationResult {
	t.Helper()

	line, key, found := strings.Cut(test, "@v0/")
	require.True(t, found, test)

	form := packageForms(t, line+"@v0")[key]
	require.NotNil(t, form, "the form of %s", key)

	_, validation, err := form.Bake(inputs)
	require.NoError(t, err)

	return validation
}

// packageForms evaluates a package and returns the launch form of each of
// its tests by test key.
func packageForms(t *testing.T, dir string) map[string]*schemapb.Schema {
	t.Helper()

	pkg, err := version.ParseModule(dir)
	require.NoError(t, err)

	files, err := resolve.ReadDir(filepath.FromSlash(dir))
	require.NoError(t, err)

	resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: "."}, pkg, files, nil)
	require.NoError(t, err)

	report, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).Evaluate(t.Context(), resolved.Closure, pkg)
	require.NoError(t, err)

	var errors []string
	for _, diagnostic := range report.Diagnostics {
		if diagnostic.Severity == check.SevError {
			errors = append(errors, diagnostic.String())
		}
	}
	require.Empty(t, errors, "%s does not evaluate", dir)

	forms := make(map[string]*schemapb.Schema, len(report.Tests))
	for _, test := range report.Tests {
		var form schemapb.Schema
		require.NoError(t, (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(test.Schema, &form))
		require.NotNil(t, form.GetFields(), "the form of %s: %v", test.Key, report.Diagnostics)
		forms[test.Key] = &form
	}

	return forms
}

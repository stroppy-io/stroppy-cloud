// Package examples is the read-only gallery shipped with the server: tests
// of the stroppy packages under inputs chosen to start as they are. A
// tenant clones an example into its presets or launches it without
// cloning. The gallery carries no prose: its ids and uses are vocabulary,
// the SPA names them. Nothing here belongs to a tenant.
package examples

import "strings"

const (
	tpccPostgres  = "stroppy/postgres-tpcc@v0/tpcc"
	tpcbMySQL     = "stroppy/postgres-tpcb@v0/tpcb_mysql"
	tpcbCockroach = "stroppy/postgres-tpcb@v0/tpcb_cockroach"
	tpchPostgres  = "stroppy/postgres-tpch@v0/tpch"
	banking       = "stroppy/banking@v0/banking_postgres"

	// smoke, benchmark and analytics are what an example is for.
	smoke     = "smoke"
	benchmark = "benchmark"
	analytics = "analytics"

	noReplicas         = 0
	twoReplicas        = 2
	smokeWarehouses    = 10
	standardWarehouses = 50
	haWarehouses       = 100
	sizeSmall          = "s"
	sizeMedium         = "m"
)

// Example is one entry of the gallery.
type Example struct {
	ID string
	// Use says what the example is for: smoke, benchmark or analytics.
	Use string
	// Test is the package test's address; a major line tracks the stable
	// releases of the package.
	Test   string
	Inputs map[string]any
}

// Gallery is the list.
var Gallery = []Example{
	{
		ID: "tpcc-postgres-smoke", Use: smoke, Test: tpccPostgres,
		Inputs: tpcc(noReplicas, sizeSmall, smokeWarehouses, "1m", "5m"),
	},
	{
		ID: "tpcc-postgres-standard", Use: benchmark, Test: tpccPostgres,
		Inputs: tpcc(noReplicas, sizeMedium, standardWarehouses, "5m", "30m"),
	},
	{
		ID: "tpcc-postgres-ha", Use: benchmark, Test: tpccPostgres,
		Inputs: tpcc(twoReplicas, sizeMedium, haWarehouses, "5m", "30m"),
	},
	{
		ID: "tpcb-mysql", Use: benchmark, Test: tpcbMySQL,
		Inputs: map[string]any{"branches": tpcbBranches},
	},
	{
		ID: "tpcb-cockroach", Use: benchmark, Test: tpcbCockroach,
		Inputs: map[string]any{"branches": tpcbBranches},
	},
	{
		ID: "tpch-postgres", Use: analytics, Test: tpchPostgres,
		Inputs: map[string]any{"scale_factor": 1},
	},
	{ID: "banking-postgres", Use: benchmark, Test: banking},
}

// tpcbBranches is the scale of both TPC-B examples.
const tpcbBranches = 10

// tpcc is what the TPC-C examples give the test: PostgreSQL 17, with the
// replicas, the database machine's class, the warehouses, and one run with
// its warm-up and measurement.
func tpcc(replicas int, size string, warehouses int, warmup, measure string) map[string]any {
	return map[string]any{
		"version": "17", "replicas": replicas, "db_size": size, "db_replica_size": size, "warehouses": warehouses,
		"runs": []any{map[string]any{"name": "main", "executor": "constant-vus", "warmup": warmup, "duration": measure}},
	}
}

// Get finds an example.
func Get(id string) (Example, bool) {
	for _, example := range Gallery {
		if example.ID == id {
			return example, true
		}
	}

	return Example{}, false
}

// Pack is the package the example runs a test of: owner/name.
func (e Example) Pack() string {
	pack, _, _ := strings.Cut(e.Test, "@")

	return pack
}

// List is the gallery, narrowed to a package (owner/name) when one is named.
func List(pack string) []Example {
	out := make([]Example, 0, len(Gallery))
	for _, example := range Gallery {
		if pack == "" || example.Pack() == pack {
			out = append(out, example)
		}
	}

	return out
}

// Uses are what an example is for.
func Uses() []string {
	return []string{smoke, benchmark, analytics}
}

// Package examples is the read-only gallery shipped with the server: tests
// of the stroppy packages under inputs chosen to start as they are. A
// tenant clones an example into its presets or launches it without
// cloning. The gallery carries no prose: its ids and uses are vocabulary,
// the SPA names them. Nothing here belongs to a tenant.
package examples

import (
	"strings"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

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
)

// The machines of the examples: a small one for a smoke, a medium one for
// a benchmark, the runner as large as the database; 4 GB per vCPU.
const (
	smallVCPU  = 4
	mediumVCPU = 8
	gbPerVCPU  = 4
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
	// Machines are the machines the example orders for the test's roles; a
	// role the test does not declare is not ordered.
	Machines map[string]spec.MachineBinding
}

// Gallery is the list.
var Gallery = []Example{
	{
		ID: "tpcc-postgres-smoke", Use: smoke, Test: tpccPostgres,
		Inputs: tpcc(noReplicas, smokeWarehouses, "1m", "5m"), Machines: every(smallVCPU),
	},
	{
		ID: "tpcc-postgres-standard", Use: benchmark, Test: tpccPostgres,
		Inputs: tpcc(noReplicas, standardWarehouses, "5m", "30m"), Machines: every(mediumVCPU),
	},
	{
		ID: "tpcc-postgres-ha", Use: benchmark, Test: tpccPostgres,
		Inputs: tpcc(twoReplicas, haWarehouses, "5m", "30m"), Machines: every(mediumVCPU),
	},
	{
		ID: "tpcb-mysql", Use: benchmark, Test: tpcbMySQL,
		Inputs: map[string]any{"branches": tpcbBranches}, Machines: every(mediumVCPU),
	},
	{
		ID: "tpcb-cockroach", Use: benchmark, Test: tpcbCockroach,
		Inputs: map[string]any{"branches": tpcbBranches}, Machines: every(mediumVCPU),
	},
	{
		ID: "tpch-postgres", Use: analytics, Test: tpchPostgres,
		Inputs: map[string]any{"scale_factor": 1}, Machines: every(mediumVCPU),
	},
	{ID: "banking-postgres", Use: benchmark, Test: banking, Machines: every(mediumVCPU)},
}

// tpcbBranches is the scale of both TPC-B examples.
const tpcbBranches = 10

// every orders a machine of this many vCPU for each role an example's tests
// declare.
func every(vcpu int) map[string]spec.MachineBinding {
	machine := spec.MachineBinding{VCPU: vcpu, RAMGB: float64(vcpu * gbPerVCPU)}

	out := map[string]spec.MachineBinding{}
	for _, role := range []string{"db", "db_replica", "proxy", "etcd", "runner"} {
		out[role] = machine
	}

	return out
}

// tpcc is what the TPC-C examples give the test: PostgreSQL 17, with the
// replicas, the warehouses, and one run with its warm-up and measurement.
func tpcc(replicas, warehouses int, warmup, measure string) map[string]any {
	return map[string]any{
		"version": "17", "replicas": replicas, "warehouses": warehouses,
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

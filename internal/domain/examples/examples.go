// Package examples is the read-only gallery shipped with the server:
// stroppy's tests under inputs chosen to start as they are. A
// tenant clones an example into its presets or launches it without
// cloning. The gallery carries no prose: its ids and uses are vocabulary,
// the SPA names them. Nothing here belongs to a tenant.
package examples

import (
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const (
	tpcc        = "stroppy/tpcc-server@v1"
	tpccPatroni = "stroppy/tpcc-patroni@v1"
	tpcb        = "stroppy/tpcb-server@v1"
	tpch        = "stroppy/tpch-server@v1"
	banking     = "stroppy/banking-server@v1"

	// smoke, benchmark and analytics are what an example is for.
	smoke     = "smoke"
	benchmark = "benchmark"
	analytics = "analytics"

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
	// Test is the test's address; a major line tracks its stable releases.
	Test   string
	Inputs map[string]any
	// Machines are the machines the example orders for the test's roles.
	Machines map[string]spec.MachineBinding
}

// Gallery is the list.
var Gallery = []Example{
	{
		ID: "tpcc-postgres-smoke", Use: smoke, Test: tpcc,
		Inputs:   map[string]any{databaseInput: postgres, scaleInput: smokeWarehouses, durationInput: "5m"},
		Machines: server(smallVCPU),
	},
	{
		ID: "tpcc-postgres-standard", Use: benchmark, Test: tpcc,
		Inputs:   map[string]any{databaseInput: postgres, scaleInput: standardWarehouses, durationInput: "30m"},
		Machines: server(mediumVCPU),
	},
	{
		ID: "tpcc-postgres-ha", Use: benchmark, Test: tpccPatroni,
		Inputs:   map[string]any{"version": "17", scaleInput: haWarehouses, durationInput: "30m"},
		Machines: every(mediumVCPU, "db", "quorum", "front", "runner"),
	},
	{
		ID: "tpcb-mysql", Use: benchmark, Test: tpcb,
		Inputs: map[string]any{databaseInput: "mysql"}, Machines: server(mediumVCPU),
	},
	{
		ID: "tpcb-cockroach", Use: benchmark, Test: tpcb,
		Inputs: map[string]any{databaseInput: "cockroach"}, Machines: server(mediumVCPU),
	},
	{
		ID: "tpch-postgres", Use: analytics, Test: tpch,
		Inputs: map[string]any{databaseInput: postgres, "scale_factor": 1}, Machines: server(mediumVCPU),
	},
	{
		ID: "banking-postgres", Use: benchmark, Test: banking,
		Inputs: map[string]any{databaseInput: postgres}, Machines: server(mediumVCPU),
	},
}

// databaseInput is the input of the tests on one server that names the
// database, postgres the choice most examples make; durationInput is how
// long a load runs, scaleInput the size of a TPC-C.
const (
	databaseInput = "database"
	durationInput = "duration"
	scaleInput    = "warehouses"
	postgres      = "postgres-17"
)

// server are the machines of a test on one server.
func server(vcpu int) map[string]spec.MachineBinding { return every(vcpu, "db", "runner") }

// every orders a machine of this many vCPU for each role of the test.
func every(vcpu int, roles ...string) map[string]spec.MachineBinding {
	out := make(map[string]spec.MachineBinding, len(roles))
	for _, role := range roles {
		out[role] = spec.MachineBinding{VCPU: vcpu, RAMGB: float64(vcpu * gbPerVCPU)}
	}

	return out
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

// Name is the test's owner/name.
func (e Example) Name() string { return packages.TestName(e.Test) }

// List is the gallery, narrowed to a test (owner/name) when one is named.
func List(test string) []Example {
	out := make([]Example, 0, len(Gallery))
	for _, example := range Gallery {
		if test == "" || example.Name() == test {
			out = append(out, example)
		}
	}

	return out
}

// Uses are what an example is for.
func Uses() []string {
	return []string{smoke, benchmark, analytics}
}

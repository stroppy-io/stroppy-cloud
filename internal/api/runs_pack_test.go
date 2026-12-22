package api

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
)

// The plan reaches the page whole: the machines of a role with what was
// ordered for them, every component where it runs, and the links.
func TestPackTopologyOf(t *testing.T) {
	t.Parallel()

	got := packTopologyOf(&bind.Plan{
		Roles: []bind.RolePlan{
			{
				Key: "db", Count: 2, Created: 2, VCPU: 8, RAMGB: 32, Platform: "standard-v3", Machines: []string{"db-1", "db-2"},
				Disks: []bind.DiskPlan{{Key: "data", GB: 465, Type: "network-ssd-nonreplicated"}},
			},
			{Key: "runner", Count: 1, Machines: []string{"runner-1"}, Load: true},
		},
		Components: []bind.ComponentPlan{
			{Key: "server", Machines: []string{"db-1", "db-2"}, Image: "db:1", Ports: []int{5432}, Scrape: "/metrics"},
			{Key: "manager", Machines: []string{"db-1", "db-2"}, Within: "server"},
			{Key: "node-exporter", Machines: []string{"db-1"}, Platform: true},
		},
		Resources: []string{},
		Links:     []bind.LinkPlan{{From: "manager", To: "server", Protocol: "tcp", Port: 5432, Local: true}},
	})

	require.Equal(t, []oas.PackRunTopologyRolesItem{
		{
			Key: "db", Count: 2, Created: 2, Vcpu: oas.NewOptInt(8), RAMGB: oas.NewOptFloat64(32), Platform: oas.NewOptString("standard-v3"),
			Machines: []string{"db-1", "db-2"},
			Disks:    []oas.PackRunTopologyRolesItemDisksItem{{Key: "data", GB: 465, Type: oas.NewOptString("network-ssd-nonreplicated")}},
		},
		{Key: "runner", Count: 1, Machines: []string{"runner-1"}, Load: oas.NewOptBool(true)},
	}, got.Roles)
	require.Equal(t, []oas.PackRunTopologyComponentsItem{
		{
			Key: "server", Machines: []string{"db-1", "db-2"}, Image: oas.NewOptString("db:1"), Ports: []int{5432},
			Scrape: oas.NewOptString("/metrics"),
		},
		{Key: "manager", Machines: []string{"db-1", "db-2"}, Within: oas.NewOptString("server")},
		{Key: "node-exporter", Machines: []string{"db-1"}, Platform: oas.NewOptBool(true)},
	}, got.Components)
	require.Equal(t, []oas.PackRunTopologyLinksItem{
		{From: "manager", To: "server", Protocol: oas.NewOptString("tcp"), Port: oas.NewOptInt(5432), Local: oas.NewOptBool(true)},
	}, got.Links)
}

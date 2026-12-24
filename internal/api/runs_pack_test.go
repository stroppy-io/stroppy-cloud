package api

import (
	"cmp"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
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

// A container is told by its service and its machine, whichever run created
// it, with the image and the addresses the plan and the machine know.
func TestOverviewTellsEveryContainerByItsService(t *testing.T) {
	t.Parallel()

	r := run.Run{ID: uuid.New()}
	r.Snapshot.Pack = &run.PackSnapshot{Topology: &bind.Plan{Components: []bind.ComponentPlan{
		{Key: "server", Machines: []string{"db-1"}, Image: "db:1", Ports: []int{5432, 8008}, Scrape: ":8008/metrics"},
		{Key: "manager", Machines: []string{"db-1"}, Within: "server"},
	}}}
	r.State.Machines = map[string]run.MachineState{"db-1": {Role: "db", PrivateIP: "10.0.0.5"}}
	r.State.Containers = map[string]run.ContainerState{
		uuid.NewString() + "-db-1-server":        {Role: "db", Machine: "db-1", Status: "ready"},
		r.ID.String() + "-db-1-unknown-exporter": {Role: "db", Machine: "db-1", Status: "ready"},
	}

	got := overviewOf(r, false).Components
	slices.SortFunc(got, func(a, b oas.RunOverviewComponentsItem) int { return cmp.Compare(a.ID, b.ID) })

	at := oas.NewOptString("10.0.0.5")
	require.Equal(t, []oas.RunOverviewComponentsItem{
		{
			ID: "db-1-server", Role: "db", Machine: "db-1", Status: "ready", Image: oas.NewOptString("db:1"), Scrape: oas.NewOptString(":8008/metrics"),
			Endpoints: []oas.RunOverviewComponentsItemEndpointsItem{{Address: at, Port: oas.NewOptInt(5432)}, {Address: at, Port: oas.NewOptInt(8008)}},
		},
		{ID: "db-1-unknown-exporter", Role: "db", Machine: "db-1", Status: "ready"},
	}, got)
}

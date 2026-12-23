package bind

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A database whose container runs a manager beside the server, its exporter,
// and a proxy that asks the manager.
const componentsSrc = `
def stand(i, env):
    db = role("db", count = 2, disks = [disk("data", need = 10, cls = "ssd", mount = "/data")])
    runner = role("runner", generator = True)
    server = service("server", on = db, image = "db:1", ports = [5432, 8008], scrape = ":8008/metrics")
    manager = process("manager", server, 8008)
    proxy = service("proxy", on = runner, image = "proxy:1", ports = [5000], scrape = "/metrics")
    return [db, runner, server, proxy, link(runner, proxy), link(proxy, server),
            link(proxy, manager, protocol = "http", label = "health"), link(manager, server, port = 5432, local = True)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("acme/x", "0.1.0", inputs = [], stand = stand, run = run)
`

// The plan draws the stand whole: every component by the machines it runs
// on, a process apart from the service that runs it with the port and the
// metrics that are its own, and the platform's exporter on every machine.
// A disk is named as it is ordered: the size and the type it is allocated by.
func TestPreviewNamesTheComponents(t *testing.T) {
	t.Parallel()

	l, _ := loadedWith(t, componentsSrc, nil)
	plan, err := Preview(l.Thread, l.Test, l.Inputs, &spec.PackRun{
		Provider: spec.Provider{Kind: spec.ProviderYandex},
		Limits:   spec.PackLimits{MaxMachines: 10},
		Binding:  machines(),
	})
	require.NoError(t, err)

	require.Equal(t, []ComponentPlan{
		{Key: "server", Machines: []string{"db-1", "db-2"}, Image: "db:1", Ports: []int{5432}},
		{
			Key: "manager", Machines: []string{"db-1", "db-2"}, Image: "db:1", Ports: []int{8008},
			Scrape: ":8008/metrics", Within: "server",
		},
		{Key: "proxy", Machines: []string{"runner-1"}, Image: "proxy:1", Ports: []int{5000}, Scrape: "/metrics"},
		{
			Key: spec.NodeExporterKey, Machines: []string{"db-1", "db-2", "runner-1"}, Image: spec.NodeExporterImage,
			Ports: []int{spec.NodeExporterPort}, Scrape: "/metrics", Platform: true,
		},
	}, plan.Components)

	require.Equal(t, []string{"db-1", "db-2"}, plan.Roles[0].Machines)
	require.Equal(t, []DiskPlan{{Key: "data", GB: plan.Machines[0].Disks[0].GB, Type: spec.YandexDiskNonreplicated}}, plan.Roles[0].Disks)
	require.False(t, plan.Roles[0].Load)
	require.True(t, plan.Roles[1].Load)

	require.Equal(t, LinkPlan{From: "proxy", To: "manager", Protocol: "http", Port: 8008, Label: "health"}, plan.Links[2])
	require.Equal(t, LinkPlan{From: "manager", To: "server", Protocol: "tcp", Port: 5432, Local: true}, plan.Links[3])
}

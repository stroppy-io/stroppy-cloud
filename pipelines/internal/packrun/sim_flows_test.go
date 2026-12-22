package packrun

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
)

// Two storage nodes that talk to each other, and a client machine whose
// server reaches the storage through a proxy beside it.
const flowStand = `
def stand(i, env):
    db = role("db", count = 2)
    runner = role("runner", count = 2)
    store = service("store", on = db, image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], ports = [9000, 3001])
    near = service("near", on = runner, image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], ports = [9101])
    sql = service("sql", on = runner, image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], ports = [8080])
    return [db, runner, store, near, sql,
            link(store, store, port = 3001, label = "raft"),
            link(near, store, protocol = "http"),
            link(sql, near, protocol = "http", label = "s3", local = True),
            link(runner, sql)]
`

// The links of a stand reach Graphene as the flows of the containers they
// start from, machine by machine.
func TestSimulatedLinksAreFlows(t *testing.T) {
	t.Parallel()

	closure := mountClosure("0.1.0", mountModule(flowStand))
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})
	_, werr := s.execute(t, simInput(digest, "0.1.0"), nil)
	require.NoError(t, werr)

	type edge struct {
		from, to, protocol, label string
		port                      int
	}

	// A container is told by its machine and service, without the run's id.
	short := func(ref string) string {
		for _, machine := range []string{"db-", "runner-"} {
			if at := strings.LastIndex(ref, machine); at >= 0 {
				return ref[at:]
			}
		}

		return ref
	}

	var got []edge

	for _, record := range s.w.Resources() {
		for _, flow := range record.Flows {
			got = append(got, edge{short(string(record.Ref)), short(flow.To), string(flow.Protocol), flow.Label, flow.Port})
			require.True(t, strings.HasPrefix(flow.To, "docker/"), flow.To)
		}
	}

	require.ElementsMatch(t, []edge{
		{"db-1-store", "db-2-store", "tcp", "raft", 3001},
		{"db-2-store", "db-1-store", "tcp", "raft", 3001},
		{"runner-1-near", "db-1-store", "http", "store", 9000},
		{"runner-1-near", "db-2-store", "http", "store", 9000},
		{"runner-2-near", "db-1-store", "http", "store", 9000},
		{"runner-2-near", "db-2-store", "http", "store", 9000},
		{"runner-1-sql", "runner-1-near", "http", "s3", 9101},
		{"runner-2-sql", "runner-2-near", "http", "s3", 9101},
	}, got)
}

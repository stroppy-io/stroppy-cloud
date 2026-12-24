package packrun

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/graphene-ci/pipeline/pkg/id"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The stand of a database with two ports the runner is linked to and an
// exporter nobody declared a link to.
const netStand = `
def stand(i, env):
    db = role("db", count = 1)
    runner = role("runner", count = 1)
    svc = service("svc", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], ports = [5432, 8008])
    exporter = service("exporter", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], ports = [9187])
    return [db, runner, svc, exporter, link(runner, svc)]
`

// refusing is a probe that refuses one port dialed from one machine and
// passes every other path.
func refusing(from string, port int) func(id.AgentId, activities.NetTarget) activities.NetPairResult {
	return func(agent id.AgentId, target activities.NetTarget) activities.NetPairResult {
		if strings.HasSuffix(string(agent), "-"+from) && target.Port == port {
			return activities.NetPairResult{NetTarget: target, Outcome: activities.NetRefused, Error: "connection refused"}
		}

		return activities.NetPairResult{NetTarget: target, Outcome: activities.NetOK, LatencyMs: 1, Attempts: 1}
	}
}

// failedPaths are the failed paths of the last connectivity report.
func failedPaths(t *testing.T, s *sim) (map[string]any, []map[string]any) {
	t.Helper()

	checked := s.lastPayloadOf(t, events.NetworkChecked)
	raw, ok := checked["pairs"].([]any)
	require.True(t, ok, "the failed paths: %v", checked["pairs"])

	paths := make([]map[string]any, 0, len(raw))

	for _, entry := range raw {
		path, isMap := entry.(map[string]any)
		require.True(t, isMap)

		paths = append(paths, path)
	}

	return checked, paths
}

// A link's serving port refused ends the deploy.
func TestSimulatedNetcheckLinkFails(t *testing.T) {
	t.Parallel()

	closure := mountClosure("0.1.0", mountModule(netStand))
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{Probe: refusing("runner-1", 5432)})
	result, _ := s.execute(t, simInput(digest, "0.1.0"), nil)

	failure := typedFailure(t, result)
	require.Equal(t, spec.FailLink, failure.Key)

	checked, paths := failedPaths(t, s)
	require.EqualValues(t, 1, checked["critical"])
	require.Len(t, paths, 1)
	require.Equal(t, "runner-1", paths[0]["from"])
	require.Equal(t, "db-1", paths[0]["to"])
	require.EqualValues(t, 5432, paths[0]["port"])
	require.Equal(t, true, paths[0]["critical"])
	require.Equal(t, "svc", paths[0]["container"])
}

// A port no link dials is still dialed from every other machine, softly —
// another port of a linked service or a service nobody links to: its
// failure is reported, snapshotted and warned of, and the run goes on.
func TestSimulatedNetcheckSoftPathWarns(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, container string
		port            int
	}{
		{"another port of a linked service", "svc", 8008},
		{"a service no link names", "exporter", 9187},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			softPath(t, tc.port, tc.container)
		})
	}
}

func softPath(t *testing.T, port int, container string) {
	t.Helper()

	closure := mountClosure("0.1.0", mountModule(netStand))
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{Probe: refusing("runner-1", port)})
	result, werr := s.execute(t, simInput(digest, "0.1.0"), nil)
	require.NoError(t, werr)
	require.Len(t, result.Steps, 1, "the test ran")

	checked, paths := failedPaths(t, s)
	require.EqualValues(t, 1, checked["failed"])
	require.EqualValues(t, 0, checked["critical"])
	require.Len(t, paths, 1)
	require.EqualValues(t, port, paths[0]["port"])
	require.Equal(t, false, paths[0]["critical"])
	require.Equal(t, container, paths[0]["container"])
	requireSnapshots(t, s, checked, "probe", "db-1", "runner-1")
	require.EqualValues(t, 3, checked["total"], "the runner dials 5432, 8008 and 9187; nothing listens on the runner")
}

// A link that stays on its machine is dialed as its two ends talk, over
// loopback too: an admin port listens nowhere else.
func TestSimulatedNetcheckLocalLink(t *testing.T) {
	t.Parallel()

	stand := strings.Replace(netStand, "link(runner, svc)]", "link(runner, svc), link(exporter, svc, port = 8008, local = True)]", 1)
	closure := mountClosure("0.1.0", mountModule(stand))
	digest, err := closure.Digest()
	require.NoError(t, err)

	var (
		guard  sync.Mutex
		dialed = map[string]bool{}
	)

	s := newSim(t, closure, packruntest.Options{Probe: func(agent id.AgentId, target activities.NetTarget) activities.NetPairResult {
		guard.Lock()
		defer guard.Unlock()

		dialed[fmt.Sprintf("%s %d", string(agent)[strings.Index(string(agent), "-")+1:], target.Port)] = target.Local

		return activities.NetPairResult{NetTarget: target, Outcome: activities.NetOK, LatencyMs: 1, Attempts: 1}
	}})
	_, werr := s.execute(t, simInput(digest, "0.1.0"), nil)
	require.NoError(t, werr)

	require.Equal(t, map[string]bool{"db-1 8008": true, "runner-1 5432": false, "runner-1 8008": false, "runner-1 9187": false}, dialed)
}

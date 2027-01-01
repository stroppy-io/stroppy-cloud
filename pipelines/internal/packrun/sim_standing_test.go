package packrun

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The stand of a database with a replica nobody dials and an exporter that
// only reads the database for its metrics.
const replicaStand = `
def stand(i, env):
    db = role("db", count = 2)
    svc = service("svc", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], ports = [5432])
    replica = service("replica", on = db.rest(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], ports = [5432])
    exporter = service("exporter", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], ports = [9187], scrape = ":9187/metrics")
    return [db, svc, replica, exporter, link(db, svc), link(replica, svc), link(exporter, svc)]
`

// isUp is a container as the deployment left it.
func isUp(container string) activities.ContainerState {
	return activities.ContainerState{Container: container, Running: true, StartedAt: "2027-01-01T15:56:00Z"}
}

// later answers for the named container as it is before the test and, from
// the second time on, the given way; the others stay up.
func later(
	name string, then func(workflow.Context) (activities.ContainerState, error),
) func(workflow.Context, string) (activities.ContainerState, error) {
	asked := 0

	return func(ctx workflow.Context, container string) (activities.ContainerState, error) {
		if !strings.HasSuffix(container, name) {
			return isUp(container), nil
		}

		asked++
		if asked == 1 {
			return isUp(container), nil
		}

		state, err := then(ctx)
		state.Container = container

		return state, err
	}
}

// changed is a container found in another state.
func changed(state activities.ContainerState) func(workflow.Context) (activities.ContainerState, error) {
	return func(workflow.Context) (activities.ContainerState, error) { return state, nil }
}

// silent is a machine whose agent is gone: the question waits for it.
func silent(ctx workflow.Context) (activities.ContainerState, error) {
	return activities.ContainerState{}, workflow.Sleep(ctx, 24*time.Hour)
}

// A measurement counts on the whole stand alone: a service of the system
// that stopped or came back during the test, or a machine that no longer
// answers, ends the run as failed; an exporter that came back does not.
func TestSimulatedStandOutlivesTheTest(t *testing.T) {
	t.Parallel()

	const again = "2027-01-01T15:59:00Z"

	for _, tc := range []struct {
		name       string
		containers func(workflow.Context, string) (activities.ContainerState, error)
		key        string
		params     map[string]string
	}{
		{name: "the stand as it was"},
		{
			name:       "the server came back",
			containers: later("db-1-svc", changed(activities.ContainerState{Running: true, StartedAt: again, ExitCode: 137, OOMKilled: true})),
			key:        spec.FailServiceDied, params: map[string]string{"service": "svc", "machine": "db-1", "exit_code": "137", "reason": "out of memory"},
		},
		{
			name:       "a replica nobody dials stopped",
			containers: later("db-2-replica", changed(activities.ContainerState{StartedAt: "2027-01-01T15:56:00Z", ExitCode: 1})),
			key:        spec.FailServiceDied, params: map[string]string{"service": "replica", "machine": "db-2"},
		},
		{
			name:       "the exporter came back",
			containers: later("db-1-exporter", changed(activities.ContainerState{Running: true, StartedAt: again})),
		},
		{
			name:       "a machine does not answer",
			containers: later("db-2-replica", silent),
			key:        spec.FailAgent, params: map[string]string{"machine": "db-2"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			closure := mountClosure("0.1.0", mountModule(replicaStand))
			digest, err := closure.Digest()
			require.NoError(t, err)

			s := newSim(t, closure, packruntest.Options{Containers: tc.containers})
			result, werr := s.execute(t, simInput(digest, "0.1.0"), nil)

			if tc.key == "" {
				require.NoError(t, werr)
				require.Nil(t, result.Failure)

				return
			}

			failure := typedFailure(t, result)
			require.Equal(t, spec.FailurePlatform, failure.Type)
			require.Equal(t, tc.key, failure.Key)

			for name, value := range tc.params {
				require.Equal(t, value, failure.Params[name], name)
			}

			require.NotEmpty(t, result.Rows, "what the test recorded stays to be read")
			require.True(t, s.hasEvent(events.PhaseFailed))
		})
	}
}

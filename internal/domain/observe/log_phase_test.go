package observe

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

func observedLogPhases() []run.PhaseState {
	start := time.Unix(100, 0)
	gap := start.Add(time.Minute)
	work := gap.Add(time.Minute)

	return []run.PhaseState{
		{ID: run.PhaseProvisioning, StartedAt: &start, FinishedAt: &gap},
		{ID: run.PhaseDeploying, StartedAt: &gap, FinishedAt: &work},
		{ID: run.PhaseWorkload, StartedAt: &work},
		{ID: run.PhaseCollecting},
	}
}

func TestLogPhaseWindowsKeepGaps(t *testing.T) {
	t.Parallel()

	phases := observedLogPhases()
	windows := logPhaseWindows(phases, []string{"workload", "provisioning", "collecting"})
	require.Equal(t, []Window{
		{Start: *phases[0].StartedAt, End: *phases[0].FinishedAt},
		{Start: *phases[2].StartedAt},
	}, windows)
}

func TestLogPhaseOwnsStartButNotEnd(t *testing.T) {
	t.Parallel()

	phases := observedLogPhases()
	require.Empty(t, logPhaseAt(phases, phases[0].StartedAt.Add(-time.Second)))
	require.Equal(t, "provisioning", logPhaseAt(phases, *phases[0].StartedAt))
	require.Equal(t, "deploying", logPhaseAt(phases, *phases[0].FinishedAt))
	require.Equal(t, "workload", logPhaseAt(phases, phases[2].StartedAt.Add(time.Hour)))
}

func BenchmarkLogPhaseAt(b *testing.B) {
	phases := observedLogPhases()
	at := phases[0].StartedAt.Add(time.Second)

	for b.Loop() {
		_ = logPhaseAt(phases, at)
	}
}

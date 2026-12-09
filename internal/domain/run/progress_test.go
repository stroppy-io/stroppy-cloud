package run_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

func TestProgressPct(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 10, 5, 0, 0, time.UTC)
	steps := []run.Step{{Status: "completed"}, {Status: "running"}, {Status: "skipped"}, {Status: "pending"}}
	for _, tc := range []struct {
		name         string
		run          run.Run
		total, phase float64
	}{
		{"finished keeps the stored value", run.Run{Status: run.StatusCompleted, Summary: run.Summary{ProgressPct: 77}}, 77, 100},
		{"failed phase is zero", run.Run{Status: run.StatusFailed, Summary: run.Summary{ProgressPct: 30}}, 30, 0},
		{
			"running counts finished steps of its phase",
			run.Run{Status: run.StatusRunning, Phase: run.PhaseDeploying, State: run.State{Phases: []run.PhaseState{{ID: run.PhaseDeploying, Steps: steps}}}},
			(&run.State{}).Progress(run.PhaseDeploying), 50,
		},
		{"phase without steps is zero", run.Run{Status: run.StatusRunning, Phase: run.PhaseWorkload}, (&run.State{}).Progress(run.PhaseWorkload), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.InDelta(t, tc.total, tc.run.ProgressPct(now), 1e-9)
			require.InDelta(t, tc.phase, tc.run.PhaseProgressPct(now), 1e-9)
		})
	}
}

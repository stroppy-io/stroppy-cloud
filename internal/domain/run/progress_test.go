package run_test

import (
	"testing"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

func workloadRun(np *run.NativeProgress) run.Run {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	return run.Run{
		Status:  run.StatusRunning,
		Phase:   run.PhaseWorkload,
		State:   run.State{Phases: []run.PhaseState{{ID: run.PhaseWorkload, StartedAt: &start}}},
		Summary: run.Summary{NativeProgress: np},
	}
}

// stroppy's own ratio drives the workload share of the run progress, ahead
// of the elapsed-time heuristic.
func TestProgressPctUsesNativeRatio(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 10, 5, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		ratio float64
		want  float64
	}{
		{"quarter", 0.25, 52.5}, // workload base 40 + 50*0.25
		{"half", 0.5, 65},
		{"clamped above one", 1.5, 90},
		{"clamped below zero", -0.2, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := workloadRun(&run.NativeProgress{Ratio: tc.ratio, At: now})
			if got := r.ProgressPct(now); got != tc.want {
				t.Errorf("ProgressPct = %v, want %v", got, tc.want)
			}
			if got := r.PhaseProgressPct(now); got != min(max(tc.ratio, 0), 1)*100 {
				t.Errorf("PhaseProgressPct = %v", got)
			}
		})
	}
}

// Without a native ratio and without a planned window the workload sits at
// its phase base, not a fabricated share.
func TestProgressPctFallsBackWithoutNative(t *testing.T) {
	t.Parallel()
	r := workloadRun(nil)
	now := time.Date(2026, 12, 1, 10, 5, 0, 0, time.UTC)
	if got := r.ProgressPct(now); got != 40 {
		t.Errorf("ProgressPct without native or plan = %v, want the workload base 40", got)
	}
}

// The native ratio gives a coarse finish estimate even for an
// iteration-bounded workload that declares no duration.
func TestNativeFinishAtWorksWithoutDuration(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	now := start.Add(100 * time.Second)
	r := run.Run{
		Status:  run.StatusRunning,
		Phase:   run.PhaseWorkload,
		State:   run.State{Phases: []run.PhaseState{{ID: run.PhaseWorkload, StartedAt: &start}}},
		Summary: run.Summary{NativeProgress: &run.NativeProgress{Ratio: 0.25, At: now}},
	}
	at := r.ExpectedFinishAt(now)
	if at == nil {
		t.Fatal("no finish estimate for an iteration-bounded run with a native ratio")
	}
	want := start.Add(400 * time.Second) // 100s elapsed / 0.25
	if !at.Equal(want) {
		t.Errorf("finish = %v, want %v", at, want)
	}
}

// A zero or complete ratio yields no native estimate; with no planned
// segments either, there is no finish to predict.
func TestNativeFinishAtNeedsMeaningfulRatio(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 10, 5, 0, 0, time.UTC)
	for _, ratio := range []float64{0, 0.005, 1, 1.2} {
		r := workloadRun(&run.NativeProgress{Ratio: ratio, At: now})
		if at := r.ExpectedFinishAt(now); at != nil {
			t.Errorf("ratio %v gave a finish estimate %v", ratio, at)
		}
	}
}

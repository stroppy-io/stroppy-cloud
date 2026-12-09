package run

import "time"

// ProgressPct is the run's progress at now by its phase weight
// (State.Progress). A finished run keeps its stored value.
func (r Run) ProgressPct(_ time.Time) float64 {
	if r.Status.Terminal() {
		return r.Summary.ProgressPct
	}

	return r.State.Progress(r.Phase)
}

// PhaseProgressPct is how far the current phase is by its finished steps:
// zero for a phase with nothing to count yet, 100 once the run completed.
func (r Run) PhaseProgressPct(_ time.Time) float64 {
	if r.Status == StatusCompleted {
		return 100
	}

	if r.Status.Terminal() {
		return 0
	}

	for _, p := range r.State.Phases {
		if p.ID != r.Phase || len(p.Steps) == 0 {
			continue
		}

		done := 0
		for _, st := range p.Steps {
			if st.Status == "completed" || st.Status == "failed" || st.Status == "skipped" {
				done++
			}
		}

		return 100 * float64(done) / float64(len(p.Steps))
	}

	return 0
}

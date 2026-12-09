package observe

import (
	"slices"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

func logPhaseWindows(phases []run.PhaseState, selected []string) []Window {
	var out []Window

	for i := range phases {
		phase := &phases[i]
		if phase.StartedAt == nil || !slices.Contains(selected, string(phase.ID)) {
			continue
		}

		window := Window{Start: *phase.StartedAt}
		if phase.FinishedAt != nil {
			if !phase.FinishedAt.After(window.Start) {
				continue
			}

			window.End = *phase.FinishedAt
		}

		out = append(out, window)
	}

	return out
}

func logPhaseAt(phases []run.PhaseState, timestamp time.Time) string {
	for i := len(phases) - 1; i >= 0; i-- {
		phase := &phases[i]
		if phase.StartedAt == nil || timestamp.Before(*phase.StartedAt) {
			continue
		}

		if phase.FinishedAt == nil || timestamp.Before(*phase.FinishedAt) {
			return string(phase.ID)
		}
	}

	return ""
}

func enrichLogs(lines []LogLine, id identities, phases []run.PhaseState) {
	for i := range lines {
		line := &lines[i]
		id.enrich(line)

		if phase := logPhaseAt(phases, line.Time); phase != "" {
			line.Phase = phase
		}
	}
}

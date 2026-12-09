package run

import (
	"encoding/json"
	"math"
	"time"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// PackStepProgress is live telemetry for one package step, not a percent of
// the whole run. Missing samples do not mean zero progress.
type PackStepProgress struct {
	Key        string   `json:"step"`
	Ratio      *float64 `json:"ratio,omitempty"`
	Activities *float64 `json:"activities,omitempty"`
}

// PackStepClock advances the step's active start by the time spent paused.
// The step's actual wall start stays in its recorded timeline window.
type PackStepClock struct {
	ActiveSince time.Time `json:"active_since,omitzero"`
	PausedAt    time.Time `json:"paused_at,omitzero"`
}

type CurrentPackStep struct {
	spec.StepWindow
	PackStepClock
	Ratio      *float64
	Activities *float64
}

func (st *State) CurrentPackStep() (CurrentPackStep, bool) {
	if len(st.PackSteps) == 0 {
		return CurrentPackStep{}, false
	}

	step := st.PackSteps[len(st.PackSteps)-1]
	if !step.FinishedAt.IsZero() {
		return CurrentPackStep{}, false
	}

	clock := st.PackClock
	if clock.ActiveSince.IsZero() {
		clock.ActiveSince = step.StartedAt
	}

	current := CurrentPackStep{StepWindow: step, PackStepClock: clock}
	if st.PackProgress.Key == step.Key {
		current.Ratio, current.Activities = st.PackProgress.Ratio, st.PackProgress.Activities
	}

	return current, true
}

func (st *State) applyPackPause(key string, eventAt time.Time, pausing bool) {
	step, ok := st.CurrentPackStep()
	if !ok || step.Key != key || eventAt.Before(step.StartedAt) {
		return
	}

	clock := step.PackStepClock
	switch {
	case pausing && clock.PausedAt.IsZero():
		clock.PausedAt = eventAt
	case !pausing && !clock.PausedAt.IsZero() && !eventAt.Before(clock.PausedAt):
		clock.ActiveSince = clock.ActiveSince.Add(eventAt.Sub(clock.PausedAt))
		clock.PausedAt = time.Time{}
	}

	st.PackClock = clock
}

func (st *State) applyPackProgress(event RawEvent) {
	var sample PackStepProgress
	if err := json.Unmarshal(event.Input, &sample); err != nil {
		return
	}

	current, ok := st.CurrentPackStep()
	if !ok || sample.Key != current.Key || event.At.Before(current.StartedAt) {
		return
	}

	if sample.Ratio != nil && !finiteBetween(*sample.Ratio, 0, 1) {
		sample.Ratio = nil
	}

	if sample.Activities != nil && !finiteBetween(*sample.Activities, 0, math.MaxFloat64) {
		sample.Activities = nil
	}

	st.PackProgress = sample
}

func finiteBetween(value, lower, upper float64) bool {
	return value >= lower && value <= upper
}

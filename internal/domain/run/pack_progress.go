package run

import (
	"encoding/json"
	"math"
	"slices"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// PackStepProgress is live telemetry for one package step, not a percent of
// the whole run. Missing samples do not mean zero progress.
type PackStepProgress struct {
	Key        string   `json:"step"`
	Name       string   `json:"name,omitempty"`
	Ratio      *float64 `json:"ratio,omitempty"`
	Activities *float64 `json:"activities,omitempty"`
}

// CurrentPackStep is the open step with its last live sample.
type CurrentPackStep struct {
	spec.StepWindow
	Ratio      *float64
	Activities *float64
}

// CurrentPackStep is the window opened last among the open ones: windows
// of a run may overlap (a background job's next to a host command).
func (st *State) CurrentPackStep() (CurrentPackStep, bool) {
	for _, step := range slices.Backward(st.PackSteps) {
		if step.FinishedAt.IsZero() {
			return st.withProgress(step), true
		}
	}

	return CurrentPackStep{}, false
}

// withProgress is the open window with its last live sample.
func (st *State) withProgress(step spec.StepWindow) CurrentPackStep {
	current := CurrentPackStep{StepWindow: step}
	if st.PackProgress.Key == step.Key && st.PackProgress.Name == step.Name {
		current.Ratio, current.Activities = st.PackProgress.Ratio, st.PackProgress.Activities
	}

	return current
}

func (st *State) applyPackProgress(event RawEvent) {
	var sample PackStepProgress
	if err := json.Unmarshal(event.Input, &sample); err != nil {
		return
	}

	current, ok := st.CurrentPackStep()
	if !ok || sample.Key != current.Key || sample.Name != current.Name || event.At.Before(current.StartedAt) {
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

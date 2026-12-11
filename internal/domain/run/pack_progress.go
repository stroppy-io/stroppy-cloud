package run

import (
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// CurrentPackStep is the open window with the expressions its progress is
// read by (Ratio, Activities) while it is open.
type CurrentPackStep struct {
	spec.StepWindow
}

// CurrentPackStep is the window opened last among the open ones: windows
// of a run may overlap (a background job's next to a host command).
func (st *State) CurrentPackStep() (CurrentPackStep, bool) {
	for i := len(st.PackSteps) - 1; i >= 0; i-- {
		if st.PackSteps[i].FinishedAt.IsZero() {
			return CurrentPackStep{StepWindow: st.PackSteps[i]}, true
		}
	}

	return CurrentPackStep{}, false
}

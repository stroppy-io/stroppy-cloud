package packrun

import (
	"slices"
	"sync"
	"time"

	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Milestones of a pack run (the `name` of its entity notes).
const (
	StepStarted       = "step.started"
	StepFinished      = "step.finished"
	RunProgress       = "run.progress"
	MeasureRecorded   = "measure.recorded"
	FileSaved         = "file.saved"
	RunPaused         = "run.paused"
	RunContinued      = "run.continued"
	RunFailed         = "run.failed"
	RunRefused        = "run.refused"
	PlatformCalibrate = "platform.calibrate"
	MachineMeasured   = "machine.measured"
	PlatformDeploy    = "platform.deploy"
	PlatformNetcheck  = "platform.netcheck"
	PlatformCollect   = "platform.collect"
	PlatformTeardown  = "platform.teardown"
)

// noStep is the index of "no step open".
const noStep = -1

// state is what the run collects, shared by the workflow goroutines the
// ctx primitives run in: the steps' windows, the rows, the files.
type state struct {
	mu      sync.Mutex
	now     func() time.Time
	steps   []spec.StepWindow
	current int
	rows    []spec.Row
	alerts  []spec.AlertHit
	files   []spec.FileRef
	// artifacts are the saved files' records in Graphene, to outlive the run.
	artifacts []pipeline.Resource[pipeline.ArtifactState]
	records   int
	maxRows   int
	// lastClosed is the step the last step() or close() closed, for its milestone.
	lastClosed *spec.StepWindow
}

func newState(now func() time.Time, maxRows int) *state {
	return &state{now: now, current: noStep, maxRows: maxRows}
}

// step opens a step and closes the one before it; it returns the window
// and whether the step is new (a step named twice continues the first).
func (s *state) step(key string, expected time.Duration) (spec.StepWindow, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	if s.current != noStep {
		s.steps[s.current].FinishedAt = now
		s.lastClosed = &s.steps[s.current]
	}

	for i := range s.steps {
		if s.steps[i].Key == key {
			s.current = i

			return s.steps[i], false
		}
	}

	window := spec.StepWindow{Key: key, StartedAt: now, ExpectedMS: expected.Milliseconds()}
	s.steps = append(s.steps, window)
	s.current = len(s.steps) - 1

	return window, true
}

// close ends the open step.
func (s *state) close() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.current != noStep {
		s.steps[s.current].FinishedAt = s.now()
		s.lastClosed = &s.steps[s.current]
		s.current = noStep
	}
}

// takeClosed is the step closed by the last step() or close(), once.
func (s *state) takeClosed() *spec.StepWindow {
	s.mu.Lock()
	defer s.mu.Unlock()

	closed := s.lastClosed
	s.lastClosed = nil

	return closed
}

// currentStep is the open step's key ("" when none).
func (s *state) currentStep() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.current == noStep {
		return ""
	}

	return s.steps[s.current].Key
}

// timedOut marks the open step as the one that ran out of time.
func (s *state) timedOut() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.current != noStep {
		s.steps[s.current].TimedOut = true
		s.steps[s.current].FinishedAt = s.now()
		s.current = noStep
	}
}

// record adds the rows of one ctx.record, under the open step.
func (s *state) record(values map[string]float64, labels map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.records >= s.maxRows {
		return
	}

	step := ""
	if s.current != noStep {
		step = s.steps[s.current].Key
	}

	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	for _, key := range keys {
		s.rows = append(s.rows, spec.Row{Measure: key, Value: values[key], Labels: labels, Step: step, At: s.now()})
		s.records++
	}
}

// save notes a saved file and the artifact record its bytes went to.
func (s *state) save(ref spec.FileRef, artifact pipeline.Resource[pipeline.ArtifactState]) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.files = append(s.files, ref)
	s.artifacts = append(s.artifacts, artifact)
}

// saved are the artifact records of the saved files, in order.
func (s *state) saved() []pipeline.Resource[pipeline.ArtifactState] {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]pipeline.Resource[pipeline.ArtifactState](nil), s.artifacts...)
}

// result is the collected result of the run.
func (s *state) result() spec.PackResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	steps := append([]spec.StepWindow(nil), s.steps...)
	rows := append([]spec.Row(nil), s.rows...)
	files := append([]spec.FileRef(nil), s.files...)

	return spec.PackResult{Steps: steps, Rows: rows, Files: files, Alerts: append([]spec.AlertHit(nil), s.alerts...)}
}

// stepPayload is a step milestone's payload: the step's window.
func stepPayload(window spec.StepWindow) events.Payload {
	return events.Payload{
		wordKey: window.Key, "expected_ms": window.ExpectedMS, "timed_out": window.TimedOut,
		"started_at": window.StartedAt, "finished_at": window.FinishedAt,
	}
}

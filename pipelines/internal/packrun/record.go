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
	MeasureRecorded   = "measure.recorded"
	FileSaved         = "file.saved"
	RunFailed         = "run.failed"
	RunRefused        = "run.refused"
	PlatformCalibrate = "platform.calibrate"
	MachineMeasured   = "machine.measured"
	PlatformDeploy    = "platform.deploy"
	PlatformNetcheck  = "platform.netcheck"
	PlatformCollect   = "platform.collect"
	PlatformTeardown  = "platform.teardown"
)

// state is what the run collects, shared by the workflow goroutines the
// ctx primitives run in: the steps' windows, the rows, the files.
type state struct {
	mu    sync.Mutex
	now   func() time.Time
	steps []spec.StepWindow
	// open are the indexes of the open windows, in the order they opened;
	// last is the window opened last, open or not (-1: none).
	open   []int
	last   int
	rows   []spec.Row
	alerts []spec.AlertHit
	files  []spec.FileRef
	// artifacts are the saved files' records in Graphene, to outlive the run.
	artifacts []pipeline.Resource[pipeline.ArtifactState]
	records   int
	maxRows   int
}

func newState(now func() time.Time, maxRows int) *state {
	return &state{now: now, maxRows: maxRows, last: -1}
}

// openWindow opens a window of a step; windows of one step may follow or
// overlap each other. ratio and activities are the expressions the server
// reads the open step's progress by. It returns the window's index.
func (s *state) openWindow(
	key, name string, expected time.Duration, ratio, activities string,
) (int, spec.StepWindow) {
	s.mu.Lock()
	defer s.mu.Unlock()

	window := spec.StepWindow{
		Key: key, Name: name, StartedAt: s.now(), ExpectedMS: expected.Milliseconds(),
		Ratio: ratio, Activities: activities,
	}
	s.steps = append(s.steps, window)
	s.open = append(s.open, len(s.steps)-1)
	s.last = len(s.steps) - 1

	return len(s.steps) - 1, window
}

// closeWindow ends an open window; ok is false when it was already closed.
func (s *state) closeWindow(i int) (spec.StepWindow, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	at := slices.Index(s.open, i)
	if at < 0 {
		return spec.StepWindow{}, false
	}

	s.open = slices.Delete(s.open, at, at+1)
	s.steps[i].FinishedAt = s.now()

	return s.steps[i], true
}

// closeAll ends every open window, in the order they opened.
func (s *state) closeAll() []spec.StepWindow {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]spec.StepWindow, 0, len(s.open))

	for _, i := range s.open {
		s.steps[i].FinishedAt = s.now()
		out = append(out, s.steps[i])
	}

	s.open = nil

	return out
}

// latest is where the run is: the window opened last among the open ones,
// else the window opened last at all (a failure after a measurement
// belongs to it).
func (s *state) latest() spec.StepWindow {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.latestLocked()
}

func (s *state) latestLocked() spec.StepWindow {
	switch {
	case len(s.open) > 0:
		return s.steps[s.open[len(s.open)-1]]
	case s.last >= 0:
		return s.steps[s.last]
	default:
		return spec.StepWindow{}
	}
}

// currentStep is the key of the latest window ("" when none): where a
// failure or a record belongs.
func (s *state) currentStep() string {
	window := s.latest()

	return window.Key
}

// timeOutAll marks every open window as out of time and ends it: the run
// ran out of time.
func (s *state) timeOutAll() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, i := range s.open {
		s.steps[i].TimedOut = true
		s.steps[i].FinishedAt = s.now()
	}

	s.open = nil
}

// timedOut marks a window as the one that ran out of time and ends it.
func (s *state) timedOut(i int) (spec.StepWindow, bool) {
	s.mu.Lock()
	s.steps[i].TimedOut = true
	s.mu.Unlock()

	return s.closeWindow(i)
}

// record adds the rows of one ctx.record, under the open step.
func (s *state) record(values map[string]float64, labels map[string]string, run string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.records >= s.maxRows {
		return
	}

	latest := s.latestLocked()
	step, window := latest.Key, latest.Name

	if run == "" {
		run = window
	}

	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	for _, key := range keys {
		s.rows = append(s.rows, spec.Row{Measure: key, Value: values[key], Labels: labels, Step: step, Run: run, At: s.now()})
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

// stepPayload is a step milestone's payload: the step's window, with the
// expressions the server reads its progress by while it is open.
func stepPayload(window spec.StepWindow) events.Payload {
	return events.Payload{
		wordKey: window.Key, wordName: window.Name, "expected_ms": window.ExpectedMS, "timed_out": window.TimedOut,
		"started_at": window.StartedAt, "finished_at": window.FinishedAt,
		"ratio": window.Ratio, "activities": window.Activities,
	}
}

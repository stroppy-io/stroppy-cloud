package packpages

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// ResultRow is a recorded value and its pinned measure metadata.
type ResultRow struct {
	Measure    string            `json:"measure"`
	Value      float64           `json:"value"`
	Unit       string            `json:"unit"`
	Better     string            `json:"better"`
	Labels     map[string]string `json:"labels"`
	Step       string            `json:"step,omitempty"`
	Run        string            `json:"run,omitempty"`
	RecordedAt time.Time         `json:"recorded_at"`
}

// ResultPage lists the rows actually recorded, without synthetic zeros.
type ResultPage struct {
	Items []ResultRow `json:"items"`
}

// Results reads labeled results, including partial records on failure.
func (s *Service) Results(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (ResultPage, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	snap, err := s.load(ctx, actor, tenantID, id)
	if err != nil {
		return ResultPage{}, err
	}

	rows, err := snap.resultRows(measuresOf(snap.test))

	return ResultPage{Items: rows}, err
}

func measuresOf(test *abi.TestManifest) map[string]abi.MeasureM {
	out := make(map[string]abi.MeasureM, len(test.Measures))
	for _, measure := range test.Measures {
		out[measure.Key] = measure
	}

	return out
}

func (snap *snapshot) resultRows(measures map[string]abi.MeasureM) ([]ResultRow, error) {
	rows := make([]ResultRow, 0, len(snap.output.Rows))
	for _, row := range snap.output.Rows {
		measure, ok := measures[row.Measure]
		if !ok {
			return nil, errs.New(errs.CodeInternal, "recorded measure is absent from the pinned test")
		}

		labels := make(map[string]string, len(row.Labels))
		maps.Copy(labels, row.Labels)
		rows = append(rows, ResultRow{
			Measure: row.Measure, Value: row.Value, Unit: measure.Unit, Better: measure.Better,
			Labels: labels, Step: row.Step, Run: row.Run, RecordedAt: row.At,
		})
	}

	return rows, nil
}

// windowOf is a result's step window on the timeline: what happened and
// when, without the expressions the console reads a live step's progress by.
func windowOf(step spec.StepWindow) StepWindow {
	return StepWindow{
		Key: step.Key, Name: step.Name, StartedAt: step.StartedAt, FinishedAt: step.FinishedAt,
		ExpectedMS: step.ExpectedMS, TimedOut: step.TimedOut,
	}
}

// StepWindow uses an absent end for an open step.
type StepWindow struct {
	Key        string    `json:"key"`
	Name       string    `json:"name,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	ExpectedMS int64     `json:"expected_ms,omitempty"`
	TimedOut   bool      `json:"timed_out,omitempty"`
}

// PhaseWindow describes a persisted platform phase and its activities.
type PhaseWindow struct {
	ID         run.Phase        `json:"id"`
	Status     string           `json:"status"`
	StartedAt  *time.Time       `json:"started_at,omitempty"`
	FinishedAt *time.Time       `json:"finished_at,omitempty"`
	Activities []ActivityWindow `json:"activities"`
}

// ActivityWindow exposes platform timing without raw activity errors.
type ActivityWindow struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Status     string     `json:"status"`
	Attempt    int        `json:"attempt,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// Failure is a safe projection of the pipeline's failure: of its parameters
// only those the test's declaration names — the ones its text fills — or,
// for a failure the platform raised, the platform's own.
type Failure struct {
	Type string `json:"type"`
	Key  string `json:"key"`
	// Platform is the key when the platform raised the failure: the SPA owns
	// its text.
	Platform string            `json:"platform,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
	Step     string            `json:"step,omitempty"`
	Attempt  int               `json:"attempt,omitempty"`
}

// Refusal is a refusal of the pipeline with the parameters its declaration
// names; nothing else a package passed along reaches a page.
type Refusal struct {
	Key    string            `json:"key"`
	Field  string            `json:"field,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	// Platform names the platform's own refusal: the SPA words it, and it
	// declares no parameters of a package's text — its own are kept.
	Platform string `json:"platform,omitempty"`
}

// TimelinePage is the persisted run timeline.
type TimelinePage struct {
	Steps   []StepWindow    `json:"steps"`
	Alerts  []spec.AlertHit `json:"alerts,omitempty"`
	Phases  []PhaseWindow   `json:"phases"`
	Failure *Failure        `json:"failure,omitempty"`
	Refusal *Refusal        `json:"refusal,omitempty"`
}

// Timeline reads persisted platform and test timing, without inventing events.
func (s *Service) Timeline(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (TimelinePage, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	current, err := s.authorized(ctx, actor, tenantID, id)
	if err != nil {
		return TimelinePage{}, err
	}

	snap, err := decodeRun(&current)
	if err != nil {
		return TimelinePage{}, err
	}

	// An enrollment pins no test: its timeline is the platform's alone.
	if snap.input.Test == "" {
		return timelineOf(&snap.output, nil, current.State.Phases), nil
	}

	snap, err = s.loadRow(ctx, &current)
	if err != nil {
		return TimelinePage{}, err
	}

	return timelineOf(&snap.output, snap.test, snap.run.State.Phases), nil
}

func timelineOf(result *spec.PackResult, test *abi.TestManifest, phases []run.PhaseState) TimelinePage {
	page := TimelinePage{
		Steps: make([]StepWindow, 0, len(result.Steps)), Phases: phaseWindows(phases), Alerts: result.Alerts,
	}
	for i := range result.Steps {
		page.Steps = append(page.Steps, windowOf(result.Steps[i]))
	}

	if failure := result.Failure; failure != nil {
		page.Failure = &Failure{
			Type: failure.Type, Key: failure.Key, Step: failure.Step, Attempt: failure.Attempt,
			Params: declaredParams(failureDecls(test), failure.Key, failure.Params),
		}

		if platformRaised(failure) {
			page.Failure.Platform, page.Failure.Params = failure.Key, maps.Clone(failure.Params)
		}

		if refusal := failure.Refusal; refusal != nil {
			page.Refusal = refusalOf(test, refusal)
		}
	}

	if refusal := result.Refusal; refusal != nil {
		page.Refusal = refusalOf(test, refusal)
	}

	return page
}

// refusalOf projects a refusal with the parameters its declaration names;
// the platform's own keeps its parameters as it raised them.
func refusalOf(test *abi.TestManifest, refusal *spec.Refusal) *Refusal {
	out := &Refusal{Key: refusal.Key, Field: refusal.Field}

	if refusal.Platform != "" {
		out.Platform = refusal.Platform
		out.Params = errs.DisplayParams(refusal.Params)

		return out
	}

	declared := []abi.KeyedM{}

	if test != nil {
		for _, refusal := range test.Refusals {
			declared = append(declared, refusal.KeyedM)
		}
	}

	out.Params = declaredParams(declared, refusal.Key, refusal.Params)

	return out
}

// failureDecls are the failure declarations of the test.
func failureDecls(test *abi.TestManifest) []abi.KeyedM {
	if test == nil {
		return nil
	}

	return test.Failures
}

// declaredParams keeps of the values only those the declaration of the key
// names; a key the test does not declare carries none.
func declaredParams(declared []abi.KeyedM, key string, values map[string]string) map[string]string {
	for _, declaration := range declared {
		if declaration.Key != key || len(declaration.Params) == 0 {
			continue
		}

		out := make(map[string]string, len(declaration.Params))

		for _, name := range declaration.Params {
			if value, ok := values[name]; ok {
				out[name] = value
			}
		}

		if len(out) > 0 {
			return out
		}
	}

	return nil
}

func phaseWindows(phases []run.PhaseState) []PhaseWindow {
	out := make([]PhaseWindow, 0, len(phases))
	for _, phase := range phases {
		activities := make([]ActivityWindow, 0, len(phase.Steps))
		for _, step := range phase.Steps {
			activities = append(activities, ActivityWindow{
				ID: step.ID, Title: step.Title, Status: step.Status,
				Attempt: step.Attempt, StartedAt: step.StartedAt, FinishedAt: step.FinishedAt,
			})
		}

		out = append(out, PhaseWindow{
			ID: phase.ID, Status: phase.Status, StartedAt: phase.StartedAt,
			FinishedAt: phase.FinishedAt, Activities: activities,
		})
	}

	return out
}

// platformRaised tells a failure the platform raised from a test's or a
// tool's: only those two carry the test's own keys.
func platformRaised(failure *spec.Failure) bool {
	return failure.Type != spec.FailureTest && failure.Type != spec.FailureTool &&
		slices.Contains(spec.PlatformFailures(), failure.Key)
}

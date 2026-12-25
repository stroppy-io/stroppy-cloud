// Package observe reads a run's logs and metrics from the installation's
// telemetry stores (§16.6): typed filters and raw LogsQL/PromQL, always
// inside the run's scope, over a window that defaults to the run (or one
// of its segments). The stores sit behind ports; an installation without
// them answers "unavailable", never an empty page.
package observe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// LogQuery is the typed log filter.
type LogQuery struct {
	RunID      uuid.UUID
	Roles      []string
	Machines   []string
	Containers []string
	Streams    []string
	Phases     []string
	Levels     []string
	Segment    string
	Start, End time.Time
	Text       string
	Cursor     string
	Direction  string // older | newer
	Limit      int
	// Resolved by the service from the run: where its telemetry is and
	// which agents/entities the role, machine and container filters mean.
	Scope        Scope
	Agents       []string
	Entities     []string
	Jobs         []string
	PhaseWindows []Window
	// Origin is the instant the run's seqs count from; the store sets the
	// seq of every line it answers (AssignSeqs).
	Origin time.Time
	// Anchor is set when the cursor is a line's seq: an older page ends
	// with that line, a newer page starts with it, and the page carries
	// the cursor the other way from it (the line itself excluded).
	Anchor LineAnchor
}

// LogLine is one entry.
type LogLine struct {
	Time      time.Time
	Seq       int
	Message   string
	Level     string
	Stream    string
	Role      string
	Machine   string
	Container string
	Phase     string
	Segment   string
	Fields    map[string]string
}

// LogPage is a page with cursors both ways.
type LogPage struct {
	Lines     []LogLine
	Older     string
	Newer     string
	Truncated bool
}

// Logs is the log store port.
type Logs interface {
	Query(ctx context.Context, q LogQuery) (LogPage, error)
	Raw(ctx context.Context, scope Scope, query string, start, end time.Time, limit int) (LogPage, error)
	// Facets counts the values of the stream, level, agent and entity fields.
	Facets(ctx context.Context, scope Scope, start, end time.Time) ([]run.Facet, error)
}

// Metrics is the metric store port.
type Metrics interface {
	Raw(ctx context.Context, scope Scope, query string, start, end time.Time, step time.Duration) (json.RawMessage, error)
	// Series lists the run's series from the store's index, grouped.
	Series(ctx context.Context, scope Scope, query *IndexQuery) ([]SeriesGroup, error)
}

// IndexQuery asks which series a run has in a window; the store may round
// the window to whole days.
type IndexQuery struct {
	Start, End time.Time
	// By are the labels that tell the groups apart.
	By []string
	// Labels narrow the list to series whose label equals the value; an
	// empty value takes the series without the label.
	Labels map[string]string
}

// SeriesGroup is the series that share the values of the asked labels.
type SeriesGroup struct {
	Labels map[string]string
	Series int
}

// Runs resolves runs with access.
type Runs interface {
	Get(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (run.Run, error)
}

// Window is the resolved time range.
type Window struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Segment string    `json:"segment,omitempty"`
}

// Service is the use cases.
type Service struct {
	runs    Runs
	logs    Logs
	metrics Metrics
	traces  Traces
}

// NewService wires the use cases; nil stores answer unavailable.
func NewService(runs Runs, logs Logs, metrics Metrics) *Service {
	return &Service{runs: runs, logs: logs, metrics: metrics}
}

// stepWindow is the package window a segment names: "key" is the step's
// last window, "key/name" its named one.
func stepWindow(steps []spec.StepWindow, segment string) (spec.StepWindow, bool) {
	key, name, named := strings.Cut(segment, "/")
	for i := len(steps) - 1; i >= 0; i-- {
		if steps[i].Key == key && (!named || steps[i].Name == name) {
			return steps[i], true
		}
	}

	return spec.StepWindow{}, false
}

// WindowOf resolves the window: explicit bounds, else the package step's
// window segment names — "key" for its last window, "key/name" for a
// named one — else the run's own span (open runs end now).
func WindowOf(r run.Run, segment string, start, end time.Time) (Window, error) {
	w := Window{Segment: segment}
	if segment != "" {
		step, found := stepWindow(r.State.PackSteps, segment)
		if !found {
			return Window{}, errs.Newf(errs.CodeNotFound, "segment %s not found", segment).
				Because("segment_not_found", "segment", segment)
		}

		w.Start, w.End = step.StartedAt, step.FinishedAt
	}
	if w.Start.IsZero() {
		switch {
		case r.StartedAt != nil:
			w.Start = *r.StartedAt
		default:
			w.Start = r.CreatedAt
		}
	}
	if w.End.IsZero() {
		switch {
		case r.State.Close != nil && !r.State.Close.At.IsZero():
			w.End = r.State.Close.At
		case r.FinishedAt != nil:
			w.End = *r.FinishedAt
		default:
			w.End = time.Now().UTC()
		}
	}
	if !start.IsZero() {
		w.Start = start
	}
	if !end.IsZero() {
		w.End = end
	}
	if !w.End.After(w.Start) {
		w.End = w.Start.Add(time.Minute)
	}
	return w, nil
}

// Logs answers the typed filter.
func (s *Service) Logs(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, q LogQuery) (LogPage, Window, error) {
	if s.logs == nil {
		return LogPage{}, Window{}, errs.New(errs.CodeUnavailable, "logs store is not connected").Because("logs_store_is_not_connected")
	}
	r, err := s.runs.Get(ctx, actor, tenantID, q.RunID)
	if err != nil {
		return LogPage{}, Window{}, err
	}

	window, err := WindowOf(r, q.Segment, q.Start, q.End)
	if err != nil {
		return LogPage{}, Window{}, err
	}

	if len(q.Phases) > 0 {
		q.PhaseWindows = logPhaseWindows(r.State.Phases, q.Phases)
		if len(q.PhaseWindows) == 0 {
			return LogPage{}, window, nil
		}
	}

	q.Start, q.End = window.Start, window.End
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	id := identitiesOf(r)
	q.Scope, q.Agents, q.Entities = ScopeOf(r), id.agents(q.Roles, q.Machines), id.entities(q.Containers)
	q.Jobs = id.jobs(q.Containers)
	q.Origin = SeqOrigin(r)
	if a, ok := ParseSeq(q.Origin, q.Cursor); ok {
		q.Anchor, q.Cursor = a, ""
	}
	page, err := s.logs.Query(ctx, q)
	enrichLogs(page.Lines, id, r.State.Phases)

	return page, window, err
}

// RawLogs runs a LogsQL fragment inside the run scope.
func (s *Service) RawLogs(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, query string, start, end time.Time, limit int) (LogPage, error) {
	if s.logs == nil {
		return LogPage{}, errs.New(errs.CodeUnavailable, "logs store is not connected").Because("logs_store_is_not_connected")
	}
	if strings.TrimSpace(query) == "" {
		return LogPage{}, errs.Invalid("query is required").Because("query_is_required")
	}
	r, err := s.runs.Get(ctx, actor, tenantID, runID)
	if err != nil {
		return LogPage{}, err
	}
	w, err := WindowOf(r, "", start, end)
	if err != nil {
		return LogPage{}, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	page, err := s.logs.Raw(ctx, ScopeOf(r), query, w.Start, w.End, limit)
	// A raw answer is one page, newest first, with no cursor to continue.
	AssignSeqs(SeqOrigin(r), page.Lines, false, nil)
	enrichLogs(page.Lines, identitiesOf(r), r.State.Phases)

	return page, err
}

// LogFacets are the filter values seen in the run's logs.
func (s *Service) LogFacets(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID) ([]run.Facet, error) {
	if s.logs == nil {
		return nil, errs.New(errs.CodeUnavailable, "logs store is not connected").Because("logs_store_is_not_connected")
	}
	r, err := s.runs.Get(ctx, actor, tenantID, runID)
	if err != nil {
		return nil, err
	}
	w, err := WindowOf(r, "", time.Time{}, time.Time{})
	if err != nil {
		return nil, err
	}
	raw, err := s.logs.Facets(ctx, ScopeOf(r), w.Start, w.End)
	if err != nil {
		return nil, err
	}
	return identitiesOf(r).facets(raw), nil
}

// SharedRuns validates a share token and returns only its authorized run.
type SharedRuns interface {
	MetricsRun(context.Context, string) (run.Run, error)
}

// RawMetrics runs PromQL inside the run scope (the label matcher is
// injected by the store).
func (s *Service) RawMetrics(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, query string, start, end time.Time, step time.Duration) (json.RawMessage, error) {
	if s.metrics == nil {
		return nil, errs.New(errs.CodeUnavailable, "metrics store is not connected").Because("metrics_store_is_not_connected")
	}
	if strings.TrimSpace(query) == "" {
		return nil, errs.Invalid("query is required").Because("query_is_required")
	}
	r, err := s.runs.Get(ctx, actor, tenantID, runID)
	if err != nil {
		return nil, err
	}

	if start.IsZero() || end.IsZero() {
		bounds, boundsErr := WindowOf(r, "", time.Time{}, time.Time{})
		if boundsErr != nil {
			return nil, boundsErr
		}

		if start.IsZero() {
			start = bounds.Start
		}

		if end.IsZero() {
			end = bounds.End
		}
	}

	if !end.After(start) {
		return nil, errs.Invalid("end must be after start").Because("end_must_be_after_start")
	}
	if step <= 0 {
		step = stepFor(end.Sub(start))
	}
	return s.metrics.Raw(ctx, ScopeOf(r), query, start, end, step)
}

// stepFor picks a step giving ~300 points.
func stepFor(span time.Duration) time.Duration {
	step := span / 300
	switch {
	case step < 5*time.Second:
		return 5 * time.Second
	case step < time.Minute:
		return step.Round(5 * time.Second)
	default:
		return step.Round(time.Minute)
	}
}

// Matchers are the label matchers of the scope: Graphene's attributes
// (the scraped component series) and Stroppy's own spelling (native
// workload series).
func (s Scope) Matchers() (component, native string) {
	component = fmt.Sprintf(`%q=%q,%q=%q`, spec.AttrNamespace, s.Namespace, spec.AttrRun, s.Run)
	native = fmt.Sprintf(`%s=%q,%s=%q`, spec.LabelNativeNamespace, s.Namespace, spec.LabelNativeRun, s.Run)
	return component, native
}

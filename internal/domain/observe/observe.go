// Package observe reads a run's logs and metrics from the installation's
// telemetry stores (§16.6): typed filters and raw LogsQL/PromQL, always
// inside the run's scope, over a window that defaults to the run (or one
// of its segments). The stores sit behind ports; an installation without
// them answers "unavailable", never an empty page.
package observe

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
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
	Scope    Scope
	Agents   []string
	Entities []string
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

// MetricQuery selects catalog metrics over a window.
type MetricQuery struct {
	Scope      Scope
	Start, End time.Time
	Step       time.Duration
	Metrics    []catalog.Metric
}

// Series is one metric line.
type Series struct {
	Key, Title, Unit, Role, Machine string
	Points                          [][2]float64
	Avg, Min, Max, Last, P95        float64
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
	Query(ctx context.Context, q MetricQuery) ([]Series, []error, error)
	Raw(ctx context.Context, scope Scope, query string, start, end time.Time, step time.Duration) (json.RawMessage, error)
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
	catalog *catalog.Catalog
	stages  stages
}

// NewService wires the use cases; nil stores answer unavailable.
func NewService(runs Runs, logs Logs, metrics Metrics, cat *catalog.Catalog) *Service {
	return &Service{runs: runs, logs: logs, metrics: metrics, catalog: cat}
}

// WindowOf resolves the window: explicit bounds, else the segment, else
// the run's own span (open runs end now).
func WindowOf(r run.Run, segment string, start, end time.Time) (Window, error) {
	w := Window{Segment: segment}
	if segment != "" {
		found := false
		for _, s := range r.State.Segments {
			if s.Name == segment {
				found = true
				if s.StartedAt != nil {
					w.Start = *s.StartedAt
				}
				if s.FinishedAt != nil {
					w.End = *s.FinishedAt
				}
			}
		}
		if !found {
			return Window{}, errs.Newf(errs.CodeNotFound, "segment %s not found", segment).Because("segment_not_found", "segment", segment)
		}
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
	start, end := q.Start, q.End
	if len(q.Phases) > 0 && start.IsZero() && end.IsZero() {
		start, end = phaseSpan(r, q.Phases)
	}
	w, err := WindowOf(r, q.Segment, start, end)
	if err != nil {
		return LogPage{}, Window{}, err
	}
	q.Start, q.End = w.Start, w.End
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	id := identitiesOf(r)
	q.Scope, q.Agents, q.Entities = ScopeOf(r), id.agents(q.Roles, q.Machines), id.entities(q.Containers)
	q.Origin = SeqOrigin(r)
	if a, ok := ParseSeq(q.Origin, q.Cursor); ok {
		q.Anchor, q.Cursor = a, ""
	}
	page, err := s.logs.Query(ctx, q)
	for i := range page.Lines {
		id.enrich(&page.Lines[i])
	}
	return page, w, err
}

// phaseSpan is the time the phases named took (telemetry carries no
// phase: a phase is a window).
func phaseSpan(r run.Run, phases []string) (start, end time.Time) {
	for _, p := range r.State.Phases {
		for _, want := range phases {
			if string(p.ID) != want || p.StartedAt == nil {
				continue
			}
			if start.IsZero() || p.StartedAt.Before(start) {
				start = *p.StartedAt
			}
			if p.FinishedAt != nil && p.FinishedAt.After(end) {
				end = *p.FinishedAt
			}
		}
	}
	return start, end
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
	id := identitiesOf(r)
	for i := range page.Lines {
		id.enrich(&page.Lines[i])
	}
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

// Metrics answers catalog keys over a window.
func (s *Service) Metrics(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, keys []string, segment string, start, end time.Time, step time.Duration) ([]Series, []error, Window, error) {
	if s.metrics == nil {
		return nil, nil, Window{}, errs.New(errs.CodeUnavailable, "metrics store is not connected").Because("metrics_store_is_not_connected")
	}
	r, err := s.runs.Get(ctx, actor, tenantID, runID)
	if err != nil {
		return nil, nil, Window{}, err
	}
	return s.metricsForRun(ctx, r, keys, segment, start, end, step)
}

// SharedRuns validates a share token and returns only its authorized run.
type SharedRuns interface {
	MetricsRun(context.Context, string) (run.Run, error)
}

// SharedMetrics exposes only catalog metrics inside the published run window.
// Public callers cannot select another run, namespace or a raw expression.
func (s *Service) SharedMetrics(ctx context.Context, shares SharedRuns, token string, start, end time.Time) ([]Series, []error, Window, error) {
	r, err := shares.MetricsRun(ctx, token)
	if err != nil {
		return nil, nil, Window{}, err
	}
	bounds, err := WindowOf(r, "", time.Time{}, time.Time{})
	if err != nil {
		return nil, nil, Window{}, err
	}
	if start.IsZero() || start.Before(bounds.Start) {
		start = bounds.Start
	}
	if end.IsZero() || end.After(bounds.End) {
		end = bounds.End
	}
	if !end.After(start) {
		return nil, nil, Window{}, errs.Invalid("window does not overlap the shared run").Because("window_does_not_overlap_the_shared_run")
	}
	return s.metricsForRun(ctx, r, nil, "", start, end, 0)
}

func (s *Service) metricsForRun(ctx context.Context, r run.Run, keys []string, segment string, start, end time.Time, step time.Duration) ([]Series, []error, Window, error) {
	if s.metrics == nil {
		return nil, nil, Window{}, errs.New(errs.CodeUnavailable, "metrics store is not connected").Because("metrics_store_is_not_connected")
	}
	w, err := WindowOf(r, segment, start, end)
	if err != nil {
		return nil, nil, Window{}, err
	}
	defs := s.catalog.MetricsFor(catalog.DatabaseKind(r.Summary.DBKind))
	if len(keys) > 0 {
		want := map[string]bool{}
		for _, k := range keys {
			want[k] = true
		}
		filtered := defs[:0:0]
		for _, d := range defs {
			if want[d.Key] {
				filtered = append(filtered, d)
			}
		}
		if len(filtered) == 0 {
			return nil, nil, w, errs.Invalid("no known metric keys among "+strings.Join(keys, ",")).Because("metrics_unknown", "keys", strings.Join(keys, ", "))
		}
		defs = filtered
	}
	// A number of the result only has no series to draw.
	drawn := defs[:0:0]
	for _, d := range defs {
		if d.Expr != "" {
			drawn = append(drawn, d)
		}
	}
	defs = drawn
	if step <= 0 {
		step = stepFor(w.End.Sub(w.Start))
	}
	series, perKey, err := s.metrics.Query(ctx, MetricQuery{Scope: ScopeOf(r), Start: w.Start, End: w.End, Step: step, Metrics: defs})
	id := identitiesOf(r)
	for i := range series {
		id.series(&series[i])
	}
	return series, perKey, w, err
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

// KeyExpr renders a catalog expression for Graphene's scoped Metrics RPC.
// Graphene applies namespace/run constraints to every selector. Keeping a
// second spelling-specific constraint here would hide otherwise valid OTLP.
func KeyExpr(m catalog.Metric, _ Scope) string {
	return strings.NewReplacer("$run,", "", ",$run", "", "$run", "", "$native,", "", ",$native", "", "$native", "").Replace(m.Expr)
}

// QPSSeries samples the run's queries per second (the catalog's
// `queries_per_second` series, in the run's native scope) over [from, to]
// at step, summed across the runner processes that report it, as
// [unix_ms, value] points in time order. It implements run.Telemetry; no
// actor check — the caller is the server itself.
func (s *Service) QPSSeries(ctx context.Context, r run.Run, from, to time.Time, step time.Duration) ([]run.Point, error) {
	if s.metrics == nil {
		return nil, errs.New(errs.CodeUnavailable, "metrics store is not connected").Because("metrics_store_is_not_connected")
	}
	var def catalog.Metric
	for _, m := range s.catalog.Metrics {
		if m.Key == "queries_per_second" {
			def = m
		}
	}
	if def.Expr == "" {
		return nil, errs.New(errs.CodeInternal, "catalog has no queries_per_second series").Because("catalog_no_qps_series")
	}
	series, failures, err := s.metrics.Query(ctx, MetricQuery{Scope: ScopeOf(r), Start: from, End: to, Step: step, Metrics: []catalog.Metric{def}})
	if err != nil {
		return nil, err
	}
	if len(failures) > 0 {
		return nil, failures[0]
	}
	return sumSeries(series), nil
}

// Progress reads stroppy's own workload progress (6.5.0, PR #299) from the
// metric store: the run-level ratio gauge and the per-activity sources that
// are active right now. The second result is false when the store has no
// progress series for the run (an older stroppy, or a phase before workload).
func (s *Service) Progress(ctx context.Context, r run.Run) (run.NativeProgress, bool) {
	if s.metrics == nil {
		return run.NativeProgress{}, false
	}
	end := time.Now()
	start, step := end.Add(-time.Minute), 15*time.Second
	scope := ScopeOf(r)
	rows := func(query string) []promRow {
		raw, err := s.metrics.Raw(ctx, scope, query, start, end, step)
		if err != nil {
			return nil
		}
		out, err := promMatrix(raw)
		if err != nil {
			return nil
		}
		return out
	}
	last := func(query string) map[string]float64 {
		out := map[string]float64{}
		for _, row := range rows(query) {
			_, _, _, v, _ := aggregatesOf(row.points)
			out[sourceKey(row.labels)] = v
		}
		return out
	}
	ratioRows := rows("stroppy_progress_ratio")
	if len(ratioRows) == 0 {
		return run.NativeProgress{}, false
	}
	_, _, _, ratio, _ := aggregatesOf(ratioRows[0].points)
	np := run.NativeProgress{Ratio: ratio, At: end}
	current, total := last("stroppy_progress_current"), last("stroppy_progress_total")
	for _, row := range rows("stroppy_progress_activity_active") {
		_, _, _, active, _ := aggregatesOf(row.points)
		if active < 1 {
			continue
		}
		l := row.labels
		src := run.ProgressSource{Step: l["step"], Activity: l["activity"], Unit: l["unit"], Active: true, Current: current[sourceKey(l)]}
		if w, err := strconv.Atoi(l["worker"]); err == nil {
			src.Worker = w
		}
		if t, ok := total[sourceKey(l)]; ok {
			src.Total = &t
		}
		np.Sources = append(np.Sources, src)
	}
	return np, true
}

// sourceKey identifies one progress source across the current/total/active
// gauges, which share the step/worker/unit/activity labels.
func sourceKey(l map[string]string) string {
	return l["step"] + "\x00" + l["worker"] + "\x00" + l["unit"] + "\x00" + l["activity"]
}

// sumSeries folds parallel series into one line: values at the same
// timestamp add up. Timestamps are unix seconds in, unix ms out.
func sumSeries(series []Series) []run.Point {
	sum := map[int64]float64{}
	for _, s := range series {
		for _, p := range s.Points {
			sum[int64(p[0]*1000)] += p[1]
		}
	}
	out := make([]run.Point, 0, len(sum))
	for t, v := range sum {
		out = append(out, run.Point{T: t, V: v})
	}
	slices.SortFunc(out, func(a, b run.Point) int { return cmp.Compare(a.T, b.T) })
	return out
}

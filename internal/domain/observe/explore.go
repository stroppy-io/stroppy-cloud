package observe

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Every metric a run stored, not only the catalog's: the explorer lists the
// names and draws any one of them by its own labels.

// MetricOrigin is where a metric comes from.
type MetricOrigin string

// Origins (the contract's MetricOrigin mirrors them).
const (
	// OriginExporter: a container's own Prometheus endpoint.
	OriginExporter MetricOrigin = "exporter"
	// OriginWorkload: stroppy.
	OriginWorkload MetricOrigin = "workload"
	// OriginContainer: the container statistics the agent samples.
	OriginContainer MetricOrigin = "container"
	// OriginPipeline: the pipeline's own telemetry.
	OriginPipeline MetricOrigin = "pipeline"
)

// MetricOrigins lists every origin.
var MetricOrigins = []MetricOrigin{OriginExporter, OriginWorkload, OriginContainer, OriginPipeline}

// MetricKind is what a value means over time.
type MetricKind string

// Kinds (the contract's MetricKind mirrors them).
const (
	KindCounter MetricKind = "counter"
	KindGauge   MetricKind = "gauge"
	KindUnknown MetricKind = "unknown"
)

// MetricKinds lists every kind.
func MetricKinds() []MetricKind { return []MetricKind{KindCounter, KindGauge, KindUnknown} }

// MetricName is one stored name and where its series are.
type MetricName struct {
	Name                        string
	Origin                      MetricOrigin
	Kind                        MetricKind
	Series                      int
	Machines, Roles, Containers []string
}

// SeriesQuery draws one name.
type SeriesQuery struct {
	Name string
	// Fn: "value" or "rate"; empty picks rate for counters.
	Fn string
	// Expr is a MetricsQL expression read in place of the name, as a test
	// declared it: it aggregates by itself, so Fn, By and Agg do not apply.
	Expr string
	// By groups the series; "machine" and "container" group by origin.
	By []string
	// Agg combines grouped series: sum (default), avg, max, min.
	Agg                         string
	Roles, Machines, Containers []string
	Segment                     string
	Start, End                  time.Time
	Step                        time.Duration
}

// LabeledSeries is one drawn series with the metric's own labels.
type LabeledSeries struct {
	Labels                   map[string]string
	Machine, Role, Container string
	Points                   [][2]float64
	Avg, Min, Max, Last, P95 float64
}

// SeriesResult is a drawn name.
type SeriesResult struct {
	Window    Window
	Name, Fn  string
	Labels    []string
	Total     int
	Truncated bool
	Series    []LabeledSeries
}

// attrRole is the pipeline's role of a series: machine (scraped) or
// workload (stroppy's own).
const attrRole = "graphene.role"

// maxSeries bounds a drawn name: the highest averages win.
const maxSeries = 100

// Labels the pipeline and the OTLP SDK stamp on every series; the
// explorer shows the metric's own labels only.
var internalLabel = regexp.MustCompile(`^(__name__|graphene\..*|graphene_.*|scope\..*|service\..*|telemetry\..*|` +
	`stroppy\.run\.id|stroppy_run_id|stroppy\.tenant|stroppy_tenant|job|instance)$`)

// OwnLabels are a series' labels as the reader named them: the metric's
// own, without those the pipeline and the SDK stamp on every series.
func OwnLabels(labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels))
	for name, value := range labels {
		if !internalLabel.MatchString(name) {
			out[name] = value
		}
	}

	return out
}

// A label the explorer may group by: a plain Prometheus or OTLP name.
var labelName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]{0,127}$`)

// KindOf guesses the kind from the name alone: Prometheus counters end in
// _total, histogram and summary parts in _count/_sum/_bucket. Exporters
// also keep counters without the suffix (pg_stat_database_xact_commit),
// so the stored data decides the rest (kindsOf).
func KindOf(name string) MetricKind {
	for _, suffix := range []string{"_total", "_count", "_sum", "_bucket", "_created", ".total", ".count"} {
		if strings.HasSuffix(name, suffix) {
			return KindCounter
		}
	}
	return KindGauge
}

// MetricNames lists every metric of the run over the window.
func (s *Service) MetricNames(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, segment string, start, end time.Time) ([]MetricName, Window, error) {
	if s.metrics == nil {
		return nil, Window{}, errs.New(errs.CodeUnavailable, "metrics store is not connected").Because("metrics_store_is_not_connected")
	}
	r, err := s.runs.Get(ctx, actor, tenantID, runID)
	if err != nil {
		return nil, Window{}, err
	}
	w, err := WindowOf(r, segment, start, end)
	if err != nil {
		return nil, Window{}, err
	}
	return s.namesOf(ctx, r, w)
}

// SharedMetricNames lists the metrics of a shared run.
func (s *Service) SharedMetricNames(ctx context.Context, shares SharedRuns, token string, start, end time.Time) ([]MetricName, Window, error) {
	r, w, err := s.sharedWindow(ctx, shares, token, start, end)
	if err != nil {
		return nil, Window{}, err
	}
	names, w, err := s.namesOf(ctx, r, w)
	return publicNames(names), w, err
}

// publicNames is what a public share shows: the run's own telemetry
// (database exporters, containers, the workload), never Graphene's
// internals (its activities, the agent's calls to the docker socket).
func publicNames(names []MetricName) []MetricName {
	out := make([]MetricName, 0, len(names))
	for _, n := range names {
		if n.Origin != OriginPipeline {
			out = append(out, n)
		}
	}
	return out
}

// MetricSeries draws one name of the run.
func (s *Service) MetricSeries(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, q SeriesQuery) (SeriesResult, error) {
	if s.metrics == nil {
		return SeriesResult{}, errs.New(errs.CodeUnavailable, "metrics store is not connected").Because("metrics_store_is_not_connected")
	}
	r, err := s.runs.Get(ctx, actor, tenantID, runID)
	if err != nil {
		return SeriesResult{}, err
	}
	w, err := WindowOf(r, q.Segment, q.Start, q.End)
	if err != nil {
		return SeriesResult{}, err
	}

	return s.seriesOf(ctx, &r, w, q, false)
}

// SharedMetricSeries draws one name of a shared run.
func (s *Service) SharedMetricSeries(ctx context.Context, shares SharedRuns, token string, q SeriesQuery) (SeriesResult, error) {
	r, w, err := s.sharedWindow(ctx, shares, token, q.Start, q.End)
	if err != nil {
		return SeriesResult{}, err
	}
	names, _, err := s.namesOf(ctx, r, w)
	if err != nil {
		return SeriesResult{}, err
	}
	if !slices.ContainsFunc(publicNames(names), func(n MetricName) bool { return n.Name == strings.TrimSpace(q.Name) }) {
		return SeriesResult{}, errs.NotFound("metric")
	}

	return s.seriesOf(ctx, &r, w, q, true)
}

// sharedWindow is the share's run and the asked window clipped to it.
func (s *Service) sharedWindow(ctx context.Context, shares SharedRuns, token string, start, end time.Time) (run.Run, Window, error) {
	if s.metrics == nil {
		return run.Run{}, Window{}, errs.New(errs.CodeUnavailable, "metrics store is not connected").Because("metrics_store_is_not_connected")
	}
	r, err := shares.MetricsRun(ctx, token)
	if err != nil {
		return run.Run{}, Window{}, err
	}
	bounds, err := WindowOf(r, "", time.Time{}, time.Time{})
	if err != nil {
		return run.Run{}, Window{}, err
	}
	if start.IsZero() || start.Before(bounds.Start) {
		start = bounds.Start
	}
	if end.IsZero() || end.After(bounds.End) {
		end = bounds.End
	}
	if !end.After(start) {
		return run.Run{}, Window{}, errs.Invalid("window does not overlap the shared run").Because("window_does_not_overlap_the_shared_run")
	}
	return r, Window{Start: start, End: end}, nil
}

// kindsOf preserves the legacy explorer's inference for exporters that name
// counters without _total. The store does not report metric types, and a
// monotonically increasing package gauge is not evidence of a counter.
func (s *Service) kindsOf(ctx context.Context, r run.Run, w Window, selector string) map[string]MetricKind {
	if r.Snapshot.Pack != nil {
		return nil
	}

	span := int(w.End.Sub(w.Start).Seconds())
	if span < 60 {
		span = 60
	}
	at, step := w.End.Add(-time.Second), w.End.Sub(w.Start)
	read := func(fn string) map[string]float64 {
		raw, err := s.metrics.Raw(ctx, ScopeOf(r), fmt.Sprintf("max by (__name__) (%s(%s[%ds]) keep_metric_names)", fn, selector, span), at, w.End, step)
		if err != nil {
			return nil
		}
		rows, err := promMatrix(raw)
		if err != nil {
			return nil
		}
		out := map[string]float64{}
		for _, row := range rows {
			if len(row.points) > 0 {
				out[row.labels["__name__"]] = row.points[len(row.points)-1][1]
			}
		}
		return out
	}
	resets, changes := read("resets"), read("changes")
	kinds := map[string]MetricKind{}
	for name, moved := range changes {
		if KindOf(name) == KindCounter || (moved > 2 && resets[name] == 0) {
			kinds[name] = KindCounter
		} else {
			kinds[name] = KindGauge
		}
	}
	return kinds
}

// observedMetricKind is the store's word on the name, else what the name
// itself says. A package run gets no word from the store: there a counter's
// suffix is taken from the name, and a name without one stays unknown.
func observedMetricKind(name string, kinds map[string]MetricKind) MetricKind {
	if kind, known := kinds[name]; known {
		return kind
	}

	if kinds == nil {
		if KindOf(name) == KindCounter {
			return KindCounter
		}

		return KindUnknown
	}

	return KindOf(name)
}

// agentsPerRead is how many machines one read of the names covers: a host
// alone gives more than a thousand names, and Graphene refuses an answer
// over 8 MiB.
const agentsPerRead = 4

// nameSelectors split the run's series into reads of a few machines each,
// the last one for what belongs to no known machine.
func nameSelectors(agents []string) []string {
	const every = `__name__=~".+"`

	if len(agents) <= agentsPerRead {
		return []string{"{" + every + "}"}
	}

	out := make([]string, 0, len(agents))
	for part := range slices.Chunk(agents, agentsPerRead) {
		out = append(out, fmt.Sprintf("{%s,%q=~%q}", every, spec.AttrAgent, alternatives(part)))
	}

	return append(out, fmt.Sprintf("{%s,%q!~%q}", every, spec.AttrAgent, alternatives(agents)))
}

// alternatives is a pattern that matches exactly one of the values.
func alternatives(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = regexp.QuoteMeta(value)
	}

	return strings.Join(quoted, "|")
}

// nameGroups counts the run's series by name and where they are.
func (s *Service) nameGroups(
	ctx context.Context, held *run.Run, window Window, ids identities, step time.Duration,
) ([]promRow, error) {
	selectors := nameSelectors(slices.Sorted(maps.Keys(ids.machineOf)))
	parts := make([][]promRow, len(selectors))
	reads, ctx := errgroup.WithContext(ctx)

	for i, selector := range selectors {
		reads.Go(func() error {
			query := fmt.Sprintf(`count by (__name__, %q, %q, %q, %q) (%s)`,
				spec.AttrAgent, spec.AttrEntity, attrRole, "service.name", selector)

			raw, err := s.metrics.Raw(ctx, ScopeOf(*held), query, window.Start, window.End, step)
			if err != nil {
				return err
			}

			parts[i], err = promMatrix(raw)
			if err != nil {
				return errs.Wrap(errs.CodeUnavailable, "metric names", err).Because("metrics_snapshot_invalid")
			}

			return nil
		})
	}

	if err := reads.Wait(); err != nil {
		return nil, fmt.Errorf("metric names: %w", err)
	}

	return slices.Concat(parts...), nil
}

func (s *Service) namesOf(ctx context.Context, r run.Run, w Window) ([]MetricName, Window, error) {
	// A range query at a coarse step: every name present at some point of
	// the window shows up (an instant query sees only one moment).
	step := max(w.End.Sub(w.Start)/20, time.Minute)
	ids := identitiesOf(r)

	groups, err := s.nameGroups(ctx, &r, w, ids, step)
	if err != nil {
		return nil, w, err
	}
	kinds := s.kindsOf(ctx, r, w, `{__name__=~".+"}`)
	type acc struct {
		MetricName
		machines, roles, containers map[string]bool
	}
	byName := map[string]*acc{}
	for _, g := range groups {
		name := g.labels["__name__"]
		if name == "" {
			continue
		}
		a, ok := byName[name]
		if !ok {
			a = &acc{
				MetricName: MetricName{Name: name, Kind: observedMetricKind(name, kinds), Origin: originOf(name, g.labels)},
				machines:   map[string]bool{}, roles: map[string]bool{}, containers: map[string]bool{},
			}
			byName[name] = a
		}
		// A name the agent shares with an exporter (go_*, process_*) reads as
		// the run's own: a name is pipeline only when every group is.
		if o := originOf(name, g.labels); a.Origin == OriginPipeline && o != OriginPipeline {
			a.Origin = o
		}
		count := 0
		for _, p := range g.points {
			count = max(count, int(p[1]))
		}
		a.Series += count

		machine := ids.machineOf[g.labels[spec.AttrAgent]]

		if c, known := ids.containerOf[g.labels[spec.AttrEntity]]; known {
			a.containers[c] = true
			if machine == "" {
				machine = ids.hostOf[c]
			}
		}
		if machine != "" {
			a.machines[machine] = true
			if role := ids.roleOf[machine]; role != "" {
				a.roles[role] = true
			}
		}
	}
	out := make([]MetricName, 0, len(byName))
	for _, a := range byName {
		a.Machines, a.Roles, a.Containers = keysOf(a.machines), keysOf(a.roles), keysOf(a.containers)
		out = append(out, a.MetricName)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, w, nil
}

// seriesExpr is the PromQL of one drawn name: its selector (narrowed to the
// run's own series for a public share), rate for counters, and the group-by.
func seriesExpr(name string, matchers []string, fn string, step time.Duration, groupBy []string, agg string, public bool) (string, error) {
	selectors := []string{"{" + strings.Join(matchers, ",") + "}"}
	if public && !strings.HasPrefix(name, "docker.container.") {
		selectors = ownSelectors(name, matchers)
	}
	parts := make([]string, len(selectors))
	for i, sel := range selectors {
		parts[i] = sel
		if fn == "rate" {
			parts[i] = fmt.Sprintf("rate(%s[%ds])", sel, int(max(2*step, time.Minute).Seconds()))
		}
	}
	expr := strings.Join(parts, " or ")
	if len(groupBy) > 0 {
		by := make([]string, 0, len(groupBy))
		for _, l := range groupBy {
			switch l {
			case "machine":
				by = append(by, strconv.Quote(spec.AttrAgent))
			case "container":
				by = append(by, strconv.Quote(spec.AttrEntity))
			default:
				if !labelName.MatchString(l) || internalLabel.MatchString(l) {
					return "", errs.Invalid("cannot group by "+l).Because("metric_label_unknown", "label", l)
				}
				by = append(by, strconv.Quote(l))
			}
		}
		expr = fmt.Sprintf("%s by (%s) (%s)", agg, strings.Join(by, ", "), expr)
	}
	return expr, nil
}

// ownSelectors narrow a selector to the run's own series, the same split
// originOf makes: an exporter's (scraped from a container), or the
// workload's. One selector per kind, joined with `or` by the caller.
func ownSelectors(name string, matchers []string) []string {
	base := strings.Join(matchers, ",")
	workload := []string{
		fmt.Sprintf("{%s,%q=%q}", base, attrRole, "workload"),
		fmt.Sprintf("{%s,%q=%q}", base, "service.name", "stroppy"),
	}
	// As originOf: an agent name is never an exporter's, whatever entity it carries.
	if agentName(name) {
		return workload
	}
	return append([]string{fmt.Sprintf("{%s,%q=~%q}", base, spec.AttrEntity, "docker/.+")}, workload...)
}

// agentName is a name of the agent's own instruments (its activities, its
// HTTP and RPC clients): never the run's, whatever entity it carries.
func agentName(name string) bool {
	return strings.HasPrefix(name, "graphene.") || strings.HasPrefix(name, "http.") || strings.HasPrefix(name, "rpc.")
}

// originOf tells where a name comes from by the labels its series carry.
func originOf(name string, labels map[string]string) MetricOrigin {
	switch {
	case labels["service.name"] == "stroppy" || labels[attrRole] == "workload":
		return OriginWorkload
	// The agent's own instruments (its activities, its HTTP and RPC
	// clients) carry the container entity they act on: the name tells them
	// apart from what the container's exporter served.
	case agentName(name):
		return OriginPipeline
	case strings.HasPrefix(name, "docker.container."):
		return OriginContainer
	case strings.HasPrefix(labels[spec.AttrEntity], "docker/"):
		return OriginExporter
	default:
		return OriginPipeline
	}
}

// How a name is read: its stored value, or the per-second rate of a counter.
const (
	fnValue = "value"
	fnRate  = "rate"
)

// seriesRead is one series request resolved into the query the store reads.
type seriesRead struct {
	query string
	// name is the stored name read, or the key of the test's pick that declared the expression.
	name string
	// fn is how a stored name is read; an expression aggregates by its own query.
	fn string
	// bounded: the store itself keeps the maxSeries highest averages. A
	// declared expression is read as it is.
	bounded bool
}

// seriesQuery resolves one series request: a stored name is read with fn, by
// and agg, an expression aggregates by itself. public keeps only the run's
// own series (exporters, containers, the workload): the agent's series of a
// shared name never reach a public share, also not inside a sum, and an
// expression names any series by itself, so it is read on the run's own
// pages only.
func (s *Service) seriesQuery(
	ctx context.Context, held *run.Run, window Window, ids identities, asked SeriesQuery,
	step time.Duration, public bool,
) (seriesRead, error) {
	name := strings.TrimSpace(asked.Name)
	expr := strings.TrimSpace(asked.Expr)

	switch {
	case name == "" && expr == "":
		return seriesRead{}, errs.Invalid("name is required").Because("metric_name_required")
	case expr != "" && public:
		return seriesRead{}, errs.Invalid("an expression is not read through a public share").Because("metric_expr_public")
	case expr != "":
		return seriesRead{query: expr, name: name, fn: fnValue}, nil
	}

	// The fn asked for needs no word on the name's kind.
	kind := KindUnknown

	if asked.Fn == "" {
		kinds := s.kindsOf(ctx, *held, window, fmt.Sprintf("{__name__=%q}", name))
		kind = observedMetricKind(name, kinds)
	}

	readAs, agg, err := readOf(asked, kind)
	if err != nil {
		return seriesRead{}, err
	}

	query, err := seriesExpr(name, matchersOf(name, ids, asked), readAs, step, asked.By, agg, public)
	if err != nil {
		return seriesRead{}, err
	}

	return seriesRead{query: query, name: name, fn: readAs, bounded: true}, nil
}

// readOf is how a stored name is read: the fn asked for, else the one its
// kind calls for; the aggregation asked for, else the sum.
func readOf(asked SeriesQuery, kind MetricKind) (string, string, error) {
	readAs := asked.Fn
	if readAs == "" {
		readAs = fnValue

		if kind == KindCounter {
			readAs = fnRate
		}
	}

	if readAs != fnValue && readAs != fnRate {
		return "", "", errs.Invalid("fn is value or rate").Because("metric_fn_unknown", "fn", readAs)
	}

	agg := asked.Agg
	if agg == "" {
		agg = "sum"
	}

	if !slices.Contains([]string{"sum", "avg", "max", "min"}, agg) {
		return "", "", errs.Invalid("agg is sum, avg, max or min").Because("metric_agg_unknown", "agg", agg)
	}

	return readAs, agg, nil
}

// matchersOf is one series request as Prometheus matchers: the stored name
// and the scope asked around it.
func matchersOf(name string, ids identities, asked SeriesQuery) []string {
	matchers := []string{fmt.Sprintf("__name__=%q", name)}

	if agents := ids.agents(asked.Roles, asked.Machines); agents != nil {
		matchers = append(matchers, fmt.Sprintf("%q=~%q", spec.AttrAgent, anyOf(agents)))
	}

	if entities := ids.entities(asked.Containers); entities != nil {
		matchers = append(matchers, fmt.Sprintf("%q=~%q", spec.AttrEntity, anyOf(entities)))
	}

	return matchers
}

// labeledSeriesOf draws the store's rows as the explorer's series: the labels
// that are the metric's own, the machine and the container each belongs to,
// and its aggregates. The second value is the set of the metric's own labels.
func labeledSeriesOf(rows []promRow, ids identities) ([]LabeledSeries, map[string]bool) {
	series := make([]LabeledSeries, 0, len(rows))
	own := map[string]bool{}

	for _, row := range rows {
		one := LabeledSeries{Labels: map[string]string{}, Points: row.points}

		for k, v := range row.labels {
			if !internalLabel.MatchString(k) {
				one.Labels[k] = v
				own[k] = true
			}
		}

		one.Machine = ids.machineOf[row.labels[spec.AttrAgent]]

		if container, ok := ids.containerOf[row.labels[spec.AttrEntity]]; ok {
			one.Container = container

			if one.Machine == "" {
				one.Machine = ids.hostOf[container]
			}
		}

		one.Role = ids.roleOf[one.Machine]
		one.Avg, one.Min, one.Max, one.Last, one.P95 = aggregatesOf(row.points)
		series = append(series, one)
	}

	return series, own
}

// seriesOf draws one stored name, or reads the expression a test declared.
func (s *Service) seriesOf(
	ctx context.Context, held *run.Run, window Window, asked SeriesQuery, public bool,
) (SeriesResult, error) {
	step := asked.Step
	if step <= 0 {
		step = stepFor(window.End.Sub(window.Start))
	}

	ids := identitiesOf(*held)

	read, err := s.seriesQuery(ctx, held, window, ids, asked, step, public)
	if err != nil {
		return SeriesResult{}, err
	}

	query := read.query
	if read.bounded {
		query = fmt.Sprintf("topk_avg(%d, %s)", maxSeries, query)
	}

	raw, err := s.metrics.Raw(ctx, ScopeOf(*held), query, window.Start, window.End, step)
	if err != nil {
		return SeriesResult{}, err
	}

	rows, err := promMatrix(raw)
	if err != nil {
		return SeriesResult{}, errs.Wrap(errs.CodeUnavailable, "metric series", err).Because("metrics_snapshot_invalid")
	}

	found := len(rows)
	if read.bounded && found >= maxSeries {
		if found, err = s.countOf(ctx, held, window, read.query); err != nil {
			return SeriesResult{}, err
		}
	}

	truncated := found > len(rows)

	series, own := labeledSeriesOf(mergeRows(rows), ids)

	out := SeriesResult{
		Window: window, Name: read.name, Fn: read.fn, Total: len(series), Truncated: truncated, Series: series,
	}
	if truncated {
		out.Total = found
	}

	// The metric's own labels, from an ungrouped look when grouped.
	out.Labels = keysOf(own)

	if len(asked.By) > 0 {
		out.Labels = s.labelsOf(ctx, held, window, read.name, public)
	}

	sort.SliceStable(out.Series, func(i, j int) bool { return out.Series[i].Avg > out.Series[j].Avg })

	if len(out.Series) > maxSeries {
		out.Series, out.Truncated = out.Series[:maxSeries], true
	}

	return out, nil
}

// countOf is the most series the query has at any moment of the window.
func (s *Service) countOf(ctx context.Context, held *run.Run, window Window, query string) (int, error) {
	step := stepFor(window.End.Sub(window.Start))

	raw, err := s.metrics.Raw(ctx, ScopeOf(*held), "count("+query+")", window.Start, window.End, step)
	if err != nil {
		return 0, err
	}

	rows, err := promMatrix(raw)
	if err != nil {
		return 0, errs.Wrap(errs.CodeUnavailable, "metric series", err).Because("metrics_snapshot_invalid")
	}

	most := 0

	for _, row := range rows {
		for _, point := range row.points {
			most = max(most, int(point[1]))
		}
	}

	return most, nil
}

// labelProbes is how many times a window is read to learn a metric's own labels.
const labelProbes = 10

// labelsOf are the metric's own label names.
func (s *Service) labelsOf(ctx context.Context, held *run.Run, window Window, name string, public bool) []string {
	query := fmt.Sprintf("{__name__=%q}", name)

	if public && !strings.HasPrefix(name, "docker.container.") {
		query = strings.Join(ownSelectors(name, []string{fmt.Sprintf("__name__=%q}", name)}), " or ")
	}

	span := window.End.Sub(window.Start)
	step := max(span/labelProbes, time.Minute)

	raw, err := s.metrics.Raw(ctx, ScopeOf(*held), query, window.Start, window.End, step)
	if err != nil {
		return []string{}
	}

	rows, err := promMatrix(raw)
	if err != nil {
		return []string{}
	}

	own := map[string]bool{}

	for _, row := range rows {
		for k := range row.labels {
			if !internalLabel.MatchString(k) {
				own[k] = true
			}
		}
	}

	return keysOf(own)
}

// mergeRows joins the rows that differ only in the pipeline's own labels
// (an attempt, the activity that sampled — the last sample before a
// container is removed comes from another one): to the reader they are one
// series. Points at the same moment keep the larger value.
func mergeRows(rows []promRow) []promRow {
	index := map[string]int{}
	out := make([]promRow, 0, len(rows))
	for _, row := range rows {
		parts := make([]string, 0, len(row.labels))
		for k, v := range row.labels {
			if k == spec.AttrAgent || k == spec.AttrEntity || !internalLabel.MatchString(k) {
				parts = append(parts, k+"="+v)
			}
		}
		sort.Strings(parts)
		key := strings.Join(parts, "\x00")
		i, ok := index[key]
		if !ok {
			index[key] = len(out)
			out = append(out, row)
			continue
		}
		byT := map[float64]float64{}
		for _, p := range out[i].points {
			byT[p[0]] = p[1]
		}
		for _, p := range row.points {
			if v, seen := byT[p[0]]; !seen || p[1] > v {
				byT[p[0]] = p[1]
			}
		}
		merged := make([][2]float64, 0, len(byT))
		for t, v := range byT {
			merged = append(merged, [2]float64{t, v})
		}
		sort.Slice(merged, func(a, b int) bool { return merged[a][0] < merged[b][0] })
		out[i].points = merged
	}
	return out
}

type promRow struct {
	labels map[string]string
	points [][2]float64
}

// promMatrix reads a Prometheus range-query answer: [unix_ms, value]
// points, NaN and Inf dropped.
func promMatrix(raw json.RawMessage) ([]promRow, error) {
	var body struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Data   struct {
			Result []struct {
				Metric map[string]string `json:"metric"`
				Values [][2]any          `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	if body.Status != "success" {
		return nil, fmt.Errorf("%s", body.Error)
	}
	out := make([]promRow, 0, len(body.Data.Result))
	for _, r := range body.Data.Result {
		row := promRow{labels: r.Metric}
		for _, v := range r.Values {
			ts, ok := v[0].(float64)
			str, ok2 := v[1].(string)
			if !ok || !ok2 {
				continue
			}
			f, err := strconv.ParseFloat(str, 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				continue
			}
			row.points = append(row.points, [2]float64{ts * 1000, f})
		}
		out = append(out, row)
	}
	return out, nil
}

func aggregatesOf(points [][2]float64) (avg, lo, hi, last, p95 float64) {
	if len(points) == 0 {
		return 0, 0, 0, 0, 0
	}
	values := make([]float64, len(points))
	sum := 0.0
	lo, hi = points[0][1], points[0][1]
	for i, p := range points {
		values[i] = p[1]
		sum += p[1]
		lo, hi = min(lo, p[1]), max(hi, p[1])
	}
	sort.Float64s(values)
	return sum / float64(len(points)), lo, hi, points[len(points)-1][1], values[(len(values)-1)*95/100]
}

// anyOf is an anchored regexp matching exactly the values.
func anyOf(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = regexp.QuoteMeta(v)
	}
	return strings.Join(quoted, "|")
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

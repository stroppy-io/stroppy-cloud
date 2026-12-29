package observe

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

type exploreRuns struct{ r run.Run }

func (f exploreRuns) Get(context.Context, auth.Actor, uuid.UUID, uuid.UUID) (run.Run, error) {
	return f.r, nil
}

// exploreStore records the PromQL it is asked and answers canned matrices.
type exploreStore struct {
	mu      sync.Mutex
	queries []string
	answer  func(query string) string
	series  map[string][]SeriesGroup // by agent
	asked   []*IndexQuery
}

func (s *exploreStore) Series(_ context.Context, _ Scope, query *IndexQuery) ([]SeriesGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.asked = append(s.asked, query)

	if role := query.Labels["graphene.role"]; role != "" {
		return s.series[role], nil
	}

	return s.series[query.Labels["graphene.agent"]], nil
}

func (s *exploreStore) Raw(_ context.Context, _ Scope, query string, _, _ time.Time, _ time.Duration) (json.RawMessage, error) {
	// The kind probes: pg_stat_database_xact_commit only grows, pg_up flips once.
	switch {
	case strings.HasPrefix(query, "max by (__name__) (resets("):
		return json.RawMessage(matrix(`{"metric":{"__name__":"pg_stat_database_xact_commit"},"values":[[1800000600,"0"]]}`, `{"metric":{"__name__":"pg_up"},"values":[[1800000600,"0"]]}`)), nil
	case strings.HasPrefix(query, "max by (__name__) (changes("):
		return json.RawMessage(matrix(`{"metric":{"__name__":"pg_stat_database_xact_commit"},"values":[[1800000600,"30"]]}`, `{"metric":{"__name__":"pg_up"},"values":[[1800000600,"1"]]}`)), nil
	}

	s.mu.Lock()
	s.queries = append(s.queries, query)
	s.mu.Unlock()

	return json.RawMessage(s.answer(query)), nil
}

func exploreRun(t *testing.T) run.Run {
	t.Helper()
	runID := "fa7f5b0c-00c3-4a10-ab14-f1a1dbafc9f7"
	spec, _ := json.Marshal(spec.Run{RunID: runID, Machines: []spec.Machine{{Name: "db-1", Role: "db"}, {Name: "runner-1", Role: "runner"}}, Containers: []spec.Container{{Name: "db-1-node-exporter", Machine: "db-1"}, {Name: "db-1-postgres-exporter", Machine: "db-1"}}})
	started := time.Unix(1_800_000_000, 0).UTC()
	finished := started.Add(10 * time.Minute)
	return run.Run{ID: uuid.MustParse(runID), GrapheneNamespace: "t-acme", RunSpec: spec, StartedAt: &started, FinishedAt: &finished, Status: run.StatusCompleted}
}

func matrix(rows ...string) string {
	return `{"status":"success","data":{"resultType":"matrix","result":[` + strings.Join(rows, ",") + `]}}`
}

func TestMetricNamesGroupEveryStoredName(t *testing.T) {
	const (
		node     = "docker/fa7f5b0c-00c3-4a10-ab14-f1a1dbafc9f7-db-1-node-exporter"
		postgres = "docker/fa7f5b0c-00c3-4a10-ab14-f1a1dbafc9f7-db-1-postgres-exporter"
	)

	group := func(series int, name, agent, entity, role, service string) SeriesGroup {
		return SeriesGroup{Series: series, Labels: map[string]string{
			"__name__": name, "graphene.agent": agent, "graphene.entity": entity, "graphene.role": role, "service.name": service,
		}}
	}
	store := &exploreStore{answer: func(string) string { return matrix() }, series: map[string][]SeriesGroup{
		"fa7f5b0c-db-1": {
			group(16, "node_cpu_seconds_total", "fa7f5b0c-db-1", node, "machine", ""),
			group(1, "pg_up", "fa7f5b0c-db-1", postgres, "machine", ""),
			group(3, "pg_stat_database_xact_commit", "fa7f5b0c-db-1", postgres, "machine", ""),
			group(2, "docker.container.cpu.percent", "fa7f5b0c-db-1", node, "", ""),
		},
		"fa7f5b0c-runner-1": {group(1, "stroppy_iterations_total", "fa7f5b0c-runner-1", "", "workload", "stroppy")},
		"run":               {group(114, "graphene.activity.duration", "", "run/fa7f5b0c", "run", "graphene-pipeline")},
	}}
	r := exploreRun(t)
	svc := NewService(exploreRuns{r}, nil, store)
	names, _, err := svc.MetricNames(context.Background(), auth.Actor{}, uuid.New(), r.ID, "", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]MetricName{}
	for _, n := range names {
		by[n.Name] = n
	}
	// What runs on no machine is asked for by what it has, never by a label it lacks.
	for _, q := range store.asked {
		for label, value := range q.Labels {
			if value == "" {
				t.Fatalf("a read asks for series without %s", label)
			}
		}
	}
	if by["graphene.activity.duration"].Series != 114 {
		t.Fatalf("the pipeline's own %+v", by["graphene.activity.duration"])
	}
	cpu := by["node_cpu_seconds_total"]
	if cpu.Origin != OriginExporter || cpu.Kind != KindCounter || cpu.Series != 16 || len(cpu.Machines) != 1 || cpu.Machines[0] != "db-1" || cpu.Roles[0] != "db" || cpu.Containers[0] != "db-1-node-exporter" {
		t.Fatalf("node cpu %+v", cpu)
	}
	// An exporter counter without _total is told by its data.
	if by["pg_stat_database_xact_commit"].Kind != KindCounter {
		t.Fatalf("xact_commit %+v", by["pg_stat_database_xact_commit"])
	}
	if by["pg_up"].Kind != KindGauge || by["pg_up"].Containers[0] != "db-1-postgres-exporter" {
		t.Fatalf("pg_up %+v", by["pg_up"])
	}
	if w := by["stroppy_iterations_total"]; w.Origin != OriginWorkload || w.Machines[0] != "runner-1" || len(w.Containers) != 0 {
		t.Fatalf("workload %+v", w)
	}
	if by["docker.container.cpu.percent"].Origin != OriginContainer {
		t.Fatalf("container stats %+v", by["docker.container.cpu.percent"])
	}
}

func TestMetricSeriesJoinsPipelineDuplicates(t *testing.T) {
	store := &exploreStore{answer: func(string) string {
		return matrix(
			`{"metric":{"__name__":"node_load1","graphene.agent":"fa7f5b0c-db-1","graphene.activity":"docker.container.observe"},"values":[[1800000060,"3"],[1800000120,"4"]]}`,
			`{"metric":{"__name__":"node_load1","graphene.agent":"fa7f5b0c-db-1","graphene.activity":"docker.container.remove"},"values":[[1800000180,"2"]]}`,
		)
	}}
	r := exploreRun(t)
	svc := NewService(exploreRuns{r}, nil, store)
	res, err := svc.MetricSeries(context.Background(), auth.Actor{}, uuid.New(), r.ID, SeriesQuery{Name: "node_load1", Fn: "value"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Series[0].Points) != 3 || res.Series[0].Last != 2 {
		t.Fatalf("series %+v", res.Series)
	}
}

func TestMetricSeriesBuildsTheQuery(t *testing.T) {
	store := &exploreStore{answer: func(q string) string {
		return matrix(
			`{"metric":{"graphene.agent":"fa7f5b0c-db-1","mode":"user"},"values":[[1800000060,"0.5"],[1800000120,"1.5"]]}`,
			`{"metric":{"graphene.agent":"fa7f5b0c-db-1","mode":"idle"},"values":[[1800000060,"3"],[1800000120,"5"]]}`,
		)
	}}
	r := exploreRun(t)
	svc := NewService(exploreRuns{r}, nil, store)
	res, err := svc.MetricSeries(context.Background(), auth.Actor{}, uuid.New(), r.ID, SeriesQuery{Name: "node_cpu_seconds_total", By: []string{"machine", "mode"}, Machines: []string{"db-1"}})
	if err != nil {
		t.Fatal(err)
	}
	// A counter is drawn as its rate, grouped, scoped to the machine's agent.
	q := store.queries[0]
	for _, part := range []string{`sum by ("graphene.agent", "mode")`, `rate({__name__="node_cpu_seconds_total","graphene.agent"=~"fa7f5b0c-db-1"}[`} {
		if !strings.Contains(q, part) {
			t.Fatalf("query %s lacks %s", q, part)
		}
	}
	if res.Fn != "rate" || res.Total != 2 || res.Series[0].Labels["mode"] != "idle" || res.Series[0].Machine != "db-1" || res.Series[0].Role != "db" {
		t.Fatalf("series %+v", res)
	}
	if res.Series[0].Avg != 4 || res.Series[0].Last != 5 || res.Series[0].Points[0][0] != 1_800_000_060_000 {
		t.Fatalf("aggregates/points %+v", res.Series[0])
	}
	// Labels outside the metric's own set are refused, not passed to PromQL.
	if _, err := svc.MetricSeries(context.Background(), auth.Actor{}, uuid.New(), r.ID, SeriesQuery{Name: "x", By: []string{`a"}) or vector(1`}}); err == nil {
		t.Fatal("injected label accepted")
	}
	if _, err := svc.MetricSeries(context.Background(), auth.Actor{}, uuid.New(), r.ID, SeriesQuery{Name: "x", By: []string{"graphene.namespace"}}); err == nil {
		t.Fatal("internal label accepted")
	}
}

// A public share shows the run's own telemetry, not Graphene's internals,
// and no series carries the tenant or run stamps.
// A package run has no kind inference from the store, so a name's own
// suffixes are all it has: they name a counter, and nothing else is claimed.
func TestObservedMetricKind(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		metric string
		kinds  map[string]MetricKind
		want   MetricKind
	}{
		{name: "a counter suffix without the store's word", metric: "pg_stat_statements_calls_total", want: KindCounter},
		{name: "a histogram bucket without the store's word", metric: "stroppy_latency_ms_bucket", want: KindCounter},
		{name: "a bare name without the store's word", metric: "docker.container.cpu.percent", want: KindUnknown},
		{name: "the store's word", metric: "pg_stat_database_xact_commit", kinds: map[string]MetricKind{"pg_stat_database_xact_commit": KindCounter}, want: KindCounter},
		{name: "a bare name under the legacy inference", metric: "docker.container.cpu.percent", kinds: map[string]MetricKind{}, want: KindGauge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := observedMetricKind(tc.metric, tc.kinds); got != tc.want {
				t.Errorf("%s: got %q, want %q", tc.metric, got, tc.want)
			}
		})
	}
}

type sharedRuns struct{ r run.Run }

func (f sharedRuns) MetricsRun(context.Context, string) (run.Run, error) { return f.r, nil }

// A declared expression is read as it is: no name to find, no rate to
// pick, no grouping added, and its lines are told apart as a name's are.
// A public share never reads an expression: nothing keeps Graphene's own
// series out of it.
func TestMetricSeriesReadsAnExpressionAsItIs(t *testing.T) {
	t.Parallel()
	store := &exploreStore{answer: func(string) string {
		return matrix(
			`{"metric":{"graphene.agent":"fa7f5b0c-db-1","kind":"terminal"},"values":[[1800000060,"1"]]}`,
			`{"metric":{"graphene.agent":"fa7f5b0c-db-1","graphene.entity":"docker/fa7f5b0c-00c3-4a10-ab14-f1a1dbafc9f7-db-1-postgres-exporter","kind":"query"},"values":[[1800000060,"2"]]}`,
		)
	}}
	r := exploreRun(t)
	svc := NewService(exploreRuns{r}, nil, store)
	expr := `label_replace(sum(rate(stroppy_terminal_errors_total[1m])), "kind", "terminal", "", "")`
	ctx := context.Background()

	res, err := svc.MetricSeries(ctx, auth.Actor{}, uuid.New(), r.ID, SeriesQuery{Name: "errors", Expr: expr})
	if err != nil {
		t.Fatal(err)
	}

	if len(store.queries) != 1 || store.queries[0] != expr {
		t.Fatalf("queries %v, want the expression alone", store.queries)
	}

	if res.Name != "errors" || res.Fn != "value" || res.Total != 2 {
		t.Fatalf("series %+v", res)
	}

	// The highest average leads; a container names its machine.
	if got := res.Series[0]; got.Labels["kind"] != "query" || got.Container != "db-1-postgres-exporter" || got.Machine != "db-1" {
		t.Fatalf("first line %+v", got)
	}

	if got := res.Series[1]; got.Labels["kind"] != "terminal" || got.Machine != "db-1" || got.Role != "db" {
		t.Fatalf("second line %+v", got)
	}

	if _, err := svc.SharedMetricSeries(ctx, sharedRuns{r}, "token", SeriesQuery{Name: "errors", Expr: expr}); err == nil {
		t.Fatal("an expression was read through a public share")
	}
}

// Only what the metric itself said stays; the run, the tenant, the pipeline
// and the SDK's labels do not.
func TestOwnLabels(t *testing.T) {
	t.Parallel()
	got := OwnLabels(map[string]string{
		"tx": "new_order", "__name__": "rate", "graphene_agent": "runner-1", "scope.name": "x",
		"service.name": "graphene-pipeline", "telemetry.sdk.language": "go", "stroppy_run_id": "r1", "job": "j", "instance": "i",
	})
	if got["tx"] != "new_order" || len(got) != 1 {
		t.Errorf("got %v, want the metric's own label alone", got)
	}

	if own := OwnLabels(map[string]string{"__name__": "x"}); len(own) != 0 {
		t.Errorf("got %v, want no labels", own)
	}
}

func TestPublicNamesHidePipelineInternals(t *testing.T) {
	names := []MetricName{
		{Name: "graphene.activity.seconds_bucket", Origin: OriginPipeline},
		{Name: "pg_up", Origin: OriginExporter},
		{Name: "stroppy_iterations_total", Origin: OriginWorkload},
		{Name: "docker.container.cpu.percent", Origin: OriginContainer},
	}
	if o := originOf("graphene.activity.seconds_bucket", map[string]string{"graphene.entity": "docker/db-1-postgres"}); o != OriginPipeline {
		t.Errorf("the agent's activity metric reads as %s", o)
	}
	got := publicNames(names)
	if len(got) != 3 || slices.ContainsFunc(got, func(n MetricName) bool { return n.Origin == OriginPipeline }) {
		t.Errorf("public names = %v", got)
	}
	for _, l := range []string{"stroppy_tenant", "stroppy.tenant", "stroppy_run_id", "stroppy.run.id"} {
		if !internalLabel.MatchString(l) {
			t.Errorf("label %s reaches the explorer", l)
		}
	}
}

// A public share never draws the agent's series, also not hidden in a sum
// over a name the agent shares with an exporter.
func TestSeriesExprPublicKeepsTheRunsOwnSeries(t *testing.T) {
	matchers := []string{`__name__="go_goroutines"`}
	private, err := seriesExpr("go_goroutines", matchers, "value", time.Minute, nil, "sum", false)
	if err != nil || private != `{__name__="go_goroutines"}` {
		t.Fatalf("private expr = %q, %v", private, err)
	}
	public, err := seriesExpr("go_goroutines", matchers, "rate", time.Minute, []string{"machine"}, "sum", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"graphene.entity"=~"docker/.+"`, `"graphene.role"="workload"`, `"service.name"="stroppy"`} {
		if !strings.Contains(public, want) {
			t.Errorf("public expr lacks %s: %s", want, public)
		}
	}
	if !strings.HasPrefix(public, `sum by ("graphene.agent") (rate(`) || strings.Count(public, " or ") != 2 {
		t.Errorf("public expr = %s", public)
	}
	// An agent name never takes the exporter branch, as originOf says.
	if a, _ := seriesExpr("graphene.activity.seconds_bucket", []string{`__name__="graphene.activity.seconds_bucket"`}, "value", time.Minute, nil, "sum", true); strings.Contains(a, "docker/") {
		t.Errorf("agent name expr = %s", a)
	}
	// Container stats are the run's own by name.
	if c, _ := seriesExpr("docker.container.cpu.percent", []string{`__name__="docker.container.cpu.percent"`}, "value", time.Minute, nil, "sum", true); strings.Contains(c, " or ") {
		t.Errorf("container expr = %s", c)
	}
}

// A name with more series than are drawn: the store picks the highest
// averages itself, and the answer still tells how many there are.
func TestMetricSeriesOfAWideName(t *testing.T) {
	t.Parallel()
	store := &exploreStore{answer: func(query string) string {
		if strings.HasPrefix(query, "count(") {
			return matrix(`{"metric":{},"values":[[1800000060,"900"],[1800000120,"970"]]}`)
		}

		rows := make([]string, maxSeries)
		for i := range rows {
			rows[i] = fmt.Sprintf(`{"metric":{"graphene.agent":"fa7f5b0c-db-1","cpu":"%d"},"values":[[1800000060,"1"]]}`, i)
		}

		return matrix(rows...)
	}}
	r := exploreRun(t)

	res, err := NewService(exploreRuns{r}, nil, store).MetricSeries(t.Context(), auth.Actor{}, uuid.New(), r.ID, SeriesQuery{Name: "node_softnet_processed_total", Fn: "rate"})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(store.queries[0], "topk_avg(100, rate(") || !res.Truncated || res.Total != 970 || len(res.Series) != maxSeries {
		t.Fatalf("query %s, truncated %v, total %d, drawn %d", store.queries[0], res.Truncated, res.Total, len(res.Series))
	}
}

// The names are read from the index machine by machine, and once more for the
// series that belong to no machine.
func TestMetricNamesAreReadByMachine(t *testing.T) {
	t.Parallel()

	store := &exploreStore{answer: func(string) string { return matrix() }}
	held := exploreRun(t)
	service := NewService(exploreRuns{held}, nil, store)

	if _, _, err := service.MetricNames(t.Context(), auth.Actor{}, uuid.New(), held.ID, "", time.Time{}, time.Time{}); err != nil {
		t.Fatal(err)
	}

	if len(store.queries) != 0 {
		t.Errorf("samples read for the names: %v", store.queries)
	}

	agents := make([]string, 0, len(store.asked))
	for _, query := range store.asked {
		agents = append(agents, query.Labels["graphene.agent"])

		if !query.Start.Equal(*held.StartedAt) || query.End.Before(*held.FinishedAt) {
			t.Errorf("window %s to %s", query.Start, query.End)
		}
	}

	slices.Sort(agents)

	if want := []string{"", "fa7f5b0c-db-1", "fa7f5b0c-runner-1"}; !slices.Equal(agents, want) {
		t.Errorf("reads %q, want %q", agents, want)
	}

	if reads := nameReads(nil); len(reads) != 1 || reads[0] != nil {
		t.Errorf("a run without machines: %v", reads)
	}
}

//go:build integration

package application

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	logs "go.opentelemetry.io/proto/otlp/logs/v1"
	metrics "go.opentelemetry.io/proto/otlp/metrics/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/workflows"
)

/*
TELEMETRY: what a simulated run would have left in the installation's
VictoriaLogs and VictoriaMetrics, written the way it gets there — OTLP to
the stores' own OpenTelemetry endpoints, as Graphene's collector forwards
it (graphene docker-compose: /insert/opentelemetry/v1/logs,
/opentelemetry/v1/metrics). The stores do the attribute → field/label
conversion themselves, exactly as in production.

Shapes follow what the live runs recorded (pipelines/live): every record
carries graphene.namespace/run/agent (resource) and graphene.entity/
activity/attempt (record); container logs are stream=container lines of
docker.container.observe; scraped exporter series keep their own names
and labels; Stroppy's native series spell the run labels graphene_run,
graphene_namespace and carry stroppy_segment + instance. The numbers are
consistent with the run: the native counters end at the segment result's
values, databases work harder while a segment runs.
*/

// telemetryStep is the scrape interval.
const telemetryStep = 15 * time.Second

// telemetry writes one simulated run's logs and metrics.
type telemetry struct {
	logsURL, metricsURL string
	namespace           string
	r                   *doorRun
	// busy tells whether a workload segment runs at t (0..1 load).
	segments []simSegment
	logs     []*logs.ResourceLogs
	metrics  []*metrics.ResourceMetrics
}

// pushTelemetry writes a run's telemetry to the stores and flushes them.
func pushTelemetry(ctx context.Context, logsURL, metricsURL string, r *doorRun) error {
	if r.rec == nil {
		return nil
	}

	t := &telemetry{logsURL: logsURL, metricsURL: metricsURL, namespace: r.namespace, r: r, segments: r.rec.Segments}
	switch r.pipeline {
	case workflows.PackRunPipelineID:
		t.buildPackageMetrics()
		t.buildPackageLogs()
	default:
		return nil
	}
	return t.send(ctx)
}

// The simulator writes a platform series independently of the values a
// package records, and the rates stroppy reports while a run measures —
// what stroppy/std's live series read.
func (t *telemetry) buildPackageMetrics() {
	t.addPackageGauge("stroppy_fixture_queue_depth", func(_ time.Duration, index int) float64 { return float64(index) })
	t.addPackageGauge("stroppy_tps", func(_ time.Duration, index int) float64 {
		return 30 + 6*math.Sin(float64(index)/4)
	})
	t.addPackageGauge("stroppy_queries_per_second", func(_ time.Duration, index int) float64 {
		return 120 + 20*math.Sin(float64(index)/5)
	})
}

func (t *telemetry) addPackageGauge(name string, value func(time.Duration, int) float64, labels ...string) {
	sample := &series{t: t}
	sample.gauge(name, nil, value, 0, t.r.rec.Duration)
	labels = append([]string{spec.AttrNamespace, t.namespace, spec.AttrRun, t.r.id, "graphene.role", "run"}, labels...)
	t.metrics = append(t.metrics, &metrics.ResourceMetrics{
		Resource: &resource.Resource{Attributes: attrs(labels...)},
		ScopeMetrics: []*metrics.ScopeMetrics{{
			Scope: &common.InstrumentationScope{Name: "graphene.simulation"}, Metrics: sample.metrics,
		}},
	})
}

func attr(k, v string) *common.KeyValue {
	return &common.KeyValue{Key: k, Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: v}}}
}

func attrs(kv ...string) []*common.KeyValue {
	out := make([]*common.KeyValue, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, attr(kv[i], kv[i+1]))
	}
	return out
}

func (t *telemetry) at(d time.Duration) uint64 { return uint64(t.r.rec.Start.Add(d).UnixNano()) }

func (t *telemetry) resource(agent string) *resource.Resource {
	return &resource.Resource{Attributes: attrs(
		spec.AttrNamespace, t.namespace, spec.AttrRun, t.r.id, spec.AttrAgent, agent, "graphene.role", "machine",
	)}
}

// --- logs ---------------------------------------------------------------------

func (t *telemetry) logLine(agent, entity, activity string, at time.Duration, severity logs.SeverityNumber, text, stream string) (string, *logs.LogRecord) {
	rec := &logs.LogRecord{
		TimeUnixNano: t.at(at), ObservedTimeUnixNano: t.at(at), SeverityNumber: severity, SeverityText: severityText(severity),
		Body:       &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: text}},
		Attributes: attrs("graphene.activity", activity, "graphene.attempt", "1", "stream", stream),
	}
	if entity != "" {
		rec.Attributes = append(rec.Attributes, attr(spec.AttrEntity, entity))
	}
	return agent, rec
}

func severityText(s logs.SeverityNumber) string {
	switch {
	case s >= logs.SeverityNumber_SEVERITY_NUMBER_ERROR:
		return "ERROR"
	case s >= logs.SeverityNumber_SEVERITY_NUMBER_WARN:
		return "WARN"
	}
	return "INFO"
}

// buildPackageLogs models log ingestion from observed readiness milestones.
// It intentionally does not synthesize output from the benchmark.
func (t *telemetry) buildPackageLogs() {
	byAgent := map[string][]*logs.LogRecord{}
	agents := map[string]string{}

	for _, event := range t.r.rec.Events {
		ev := event.Ev
		if ev.GetKind() != "note" || (ev.GetSubject() != workflows.MachineReady && ev.GetSubject() != workflows.ContainerReady) {
			continue
		}

		var resource struct {
			Machine string `json:"machine"`
			Agent   string `json:"agent_id"`
			ID      string `json:"id"`
		}

		if err := json.Unmarshal(ev.GetInput(), &resource); err != nil {
			continue
		}

		agent, entity, message, stream := resource.Agent, "", "Simulated agent ready", "agent"
		if ev.GetSubject() == workflows.MachineReady {
			agents[resource.Machine] = agent
		} else {
			agent, entity, message, stream = agents[resource.Machine], resource.ID, "Simulated container ready", "container"
			if entity == "" {
				continue
			}
		}

		if agent == "" {
			continue
		}

		// Readiness precedes its milestone, even if the simulator does not tick between them.
		observedAt := max(event.At-time.Nanosecond, 0)
		name, line := t.logLine(agent, entity, "graphene.simulation", observedAt,
			logs.SeverityNumber_SEVERITY_NUMBER_INFO, message, stream)
		byAgent[name] = append(byAgent[name], line)
	}

	t.groupLogs(byAgent)
}

func (t *telemetry) groupLogs(byAgent map[string][]*logs.LogRecord) {
	agents := make([]string, 0, len(byAgent))
	for a := range byAgent {
		agents = append(agents, a)
	}
	sort.Strings(agents)
	for _, a := range agents {
		t.logs = append(t.logs, &logs.ResourceLogs{Resource: t.resource(a), ScopeLogs: []*logs.ScopeLogs{{
			Scope: &common.InstrumentationScope{Name: "graphene.obs"}, LogRecords: byAgent[a],
		}}})
	}
}

// --- metrics ------------------------------------------------------------------

// series collects the data points of one resource.
type series struct {
	t       *telemetry
	metrics []*metrics.Metric
	base    []*common.KeyValue
}

func (s *series) gauge(name string, labels []string, points func(at time.Duration, i int) float64, from, to time.Duration) {
	var dps []*metrics.NumberDataPoint
	for i, at := 0, from; at <= to; i, at = i+1, at+telemetryStep {
		dps = append(dps, &metrics.NumberDataPoint{TimeUnixNano: s.t.at(at), Attributes: append(attrs(labels...), s.base...), Value: &metrics.NumberDataPoint_AsDouble{AsDouble: points(at, i)}})
	}
	s.metrics = append(s.metrics, &metrics.Metric{Name: name, Data: &metrics.Metric_Gauge{Gauge: &metrics.Gauge{DataPoints: dps}}})
}

// --- transport ----------------------------------------------------------------

func postProto(ctx context.Context, url string, msg proto.Message) error {
	raw, err := proto.Marshal(msg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("%s: %d %s", url, res.StatusCode, body)
	}
	return nil
}

func (t *telemetry) send(ctx context.Context) error {
	if len(t.logs) > 0 {
		if err := postProto(ctx, t.logsURL+"/insert/opentelemetry/v1/logs", &collogs.ExportLogsServiceRequest{ResourceLogs: t.logs}); err != nil {
			return err
		}
	}
	if len(t.metrics) > 0 {
		if err := postProto(ctx, t.metricsURL+"/opentelemetry/v1/metrics", &colmetrics.ExportMetricsServiceRequest{ResourceMetrics: t.metrics}); err != nil {
			return err
		}
	}
	return flushStores(ctx, t.logsURL, t.metricsURL)
}

// flushStores makes what was written searchable now.
func flushStores(ctx context.Context, logsURL, metricsURL string) error {
	for _, url := range []string{logsURL + "/internal/force_flush", metricsURL + "/internal/force_flush"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
		if err != nil {
			return err
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		_ = res.Body.Close()
	}
	return nil
}

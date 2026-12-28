//go:build integration

package application

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	management "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"github.com/stretchr/testify/require"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/telemetryarchive"
)

const (
	archiveNamespace = "t-archive"
	archivedLines    = 40
	archivedSamples  = 120
)

// archiveStand is the shared stores of the suite (with a VictoriaTraces of
// production's version) and an archive with the flags docs/archive.md names.
type archiveStand struct {
	shared, kept telemetryarchive.Endpoints
	stores       *telemetryarchive.Stores
}

func raiseArchive(t *testing.T) *archiveStand {
	t.Helper()

	raise := func(image, port string, args ...string) string {
		container, base, err := startStore(t.Context(), image, port, args...)
		require.NoError(t, err)
		t.Cleanup(func() { _ = container.Terminate(context.Background()) })

		return base
	}

	stand := &archiveStand{
		shared: telemetryarchive.Endpoints{
			MetricsURL: victoriaMetricsURL, LogsURL: victoriaLogsURL,
			TracesURL: raise("victoriametrics/victoria-traces:v0.11.0", "10428/tcp", "-retentionPeriod=14d"),
		},
		kept: telemetryarchive.Endpoints{
			MetricsURL: raise("victoriametrics/victoria-metrics:v1.151.0", "8428/tcp", "-retentionPeriod=100y",
				"-dedup.minScrapeInterval=1ms", "-disablePerDayIndex", "-search.maxSeries=200000",
				"-search.latencyOffset=0s", "-search.disableCache"),
			LogsURL: raise("victoriametrics/victoria-logs:v1.52.0", "9428/tcp", "-retentionPeriod=100y",
				"-delete.enable", "-insert.maxLineSizeBytes=8MiB"),
			TracesURL: raise("victoriametrics/victoria-traces:v0.13.0", "10428/tcp", "-retentionPeriod=100y",
				"-delete.enable", "-search.streamFieldsLookbehind=87600h"),
		},
	}

	stand.stores = telemetryarchive.New(&telemetryarchive.Config{
		Shared: stand.shared, Archive: stand.kept,
		Limits:        telemetryarchive.Bytes{Metrics: 1 << 30, Logs: 1 << 30, Traces: 1 << 30},
		RunTraceBytes: 1 << 20, RequestTimeout: time.Minute, DeletePoll: 100 * time.Millisecond,
	})

	return stand
}

func postTo(t *testing.T, target, contentType string, body []byte) []byte {
	t.Helper()

	res, err := http.Post(target, contentType, bytes.NewReader(body))
	require.NoError(t, err)

	defer func() { _ = res.Body.Close() }()

	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, 2, res.StatusCode/100, "%s: %s", target, raw)

	return raw
}

// writeRun leaves a run's telemetry in the shared stores, on both sides of
// an hour's boundary.
func (s *archiveStand) writeRun(t *testing.T, run *archive.Run) {
	t.Helper()

	step := run.End.Sub(run.Start) / archivedSamples

	var values []int
	var stamps []int64
	for i := range archivedSamples {
		values, stamps = append(values, i*i), append(stamps, run.Start.Add(time.Duration(i)*step).UnixMilli())
	}

	var series bytes.Buffer
	for _, labels := range []map[string]string{
		{"__name__": "pg_up", "graphene.namespace": run.Namespace, "graphene.run": run.Graphene, "instance": "db"},
		{"__name__": "agent_up", "graphene.namespace": run.Namespace, "graphene.entity": "run/" + run.Graphene},
		{"__name__": "stroppy_tps", "graphene_namespace": run.Namespace, "graphene_run": run.Graphene},
	} {
		require.NoError(t, json.NewEncoder(&series).Encode(map[string]any{"metric": labels, "values": values, "timestamps": stamps}))
	}
	postTo(t, s.shared.MetricsURL+"/api/v1/import", "application/json", series.Bytes())

	var lines bytes.Buffer
	for i := range archivedLines {
		require.NoError(t, json.NewEncoder(&lines).Encode(map[string]string{
			"_time": run.Start.Add(run.End.Sub(run.Start) / archivedLines * time.Duration(i)).Format(time.RFC3339Nano),
			"_msg":  fmt.Sprintf("line %d with \"quotes\"\nand a second row", i), "graphene.namespace": run.Namespace,
			"graphene.run": run.Graphene, "service.name": "a, b=\"c\"", "severity_text": "Info",
		}))
	}
	postTo(t, s.shared.LogsURL+"/insert/jsonline?_stream_fields=graphene.namespace,graphene.run,service.name",
		"application/stream+json", lines.Bytes())

	text := func(key, value string) *common.KeyValue {
		return &common.KeyValue{Key: key, Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: value}}}
	}
	trace := uuid.New()
	started := uint64(run.Start.Add(time.Minute).UnixNano())
	payload, err := proto.Marshal(&coltrace.ExportTraceServiceRequest{ResourceSpans: []*tracepb.ResourceSpans{{
		Resource: &resource.Resource{Attributes: []*common.KeyValue{
			text("graphene.namespace", run.Namespace), text("graphene.run", run.Graphene), text("service.name", "pipeline"),
		}},
		ScopeSpans: []*tracepb.ScopeSpans{{
			Scope: &common.InstrumentationScope{Name: "sdk", Version: "1"},
			Spans: []*tracepb.Span{{
				TraceId: trace[:], SpanId: trace[:8], Name: "step", Kind: tracepb.Span_SPAN_KIND_CLIENT,
				StartTimeUnixNano: started, EndTimeUnixNano: started + 1500,
				Attributes: []*common.KeyValue{text("k", "v"), text("graphene.entity", "run/"+run.Graphene)},
				Status:     &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR, Message: "boom"},
				Events:     []*tracepb.Span_Event{{TimeUnixNano: started + 5, Name: "exception", Attributes: []*common.KeyValue{text("type", "E")}}},
				Links:      []*tracepb.Span_Link{{TraceId: trace[:], SpanId: trace[8:], Attributes: []*common.KeyValue{text("l", "m")}}},
			}},
		}},
	}}})
	require.NoError(t, err)
	postTo(t, s.shared.TracesURL+"/insert/opentelemetry/v1/traces", "application/x-protobuf", payload)
}

// rowsOf are the stored rows a LogsQL filter selects, in a stable order.
func rowsOf(t *testing.T, base, filter string) []string {
	t.Helper()

	raw := postTo(t, base+"/select/logsql/query", "application/x-www-form-urlencoded",
		[]byte(url.Values{"query": {filter}}.Encode()))

	rows := []string{}
	for line := range strings.Lines(string(raw)) {
		var row map[string]string
		require.NoError(t, json.Unmarshal([]byte(line), &row))

		canonical, err := json.Marshal(row)
		require.NoError(t, err)

		rows = append(rows, string(canonical))
	}
	slices.Sort(rows)

	return rows
}

// samplesOf are the stored series of a run with every sample.
func samplesOf(t *testing.T, base string, run *archive.Run) []string {
	t.Helper()

	raw := postTo(t, base+"/api/v1/export", "application/x-www-form-urlencoded", []byte(url.Values{
		"match[]": {
			fmt.Sprintf(`{"graphene.run"=%q}`, run.Graphene), fmt.Sprintf(`{"graphene.entity"=%q}`, "run/"+run.Graphene),
			fmt.Sprintf(`{graphene_run=%q}`, run.Graphene),
		},
		"start": {run.Start.Format(time.RFC3339)}, "end": {run.End.Format(time.RFC3339)},
		// One line a series, whatever blocks it is stored in.
		"max_rows_per_line": {"100000"},
	}.Encode()))

	points := []string{}
	for line := range strings.Lines(string(raw)) {
		var series struct {
			Metric     map[string]string `json:"metric"`
			Values     []float64         `json:"values"`
			Timestamps []int64           `json:"timestamps"`
		}
		require.NoError(t, json.Unmarshal([]byte(line), &series))

		labels, err := json.Marshal(series.Metric)
		require.NoError(t, err)

		for i, at := range series.Timestamps {
			points = append(points, fmt.Sprintf("%s %d %v", labels, at, series.Values[i]))
		}
	}
	slices.Sort(points)

	return points
}

// telemetryOf is everything a set of stores holds of a run.
func telemetryOf(t *testing.T, at telemetryarchive.Endpoints, run *archive.Run) [3][]string {
	t.Helper()

	return [3][]string{
		samplesOf(t, at.MetricsURL, run),
		rowsOf(t, at.LogsURL, fmt.Sprintf(`"graphene.run":=%q`, run.Graphene)),
		rowsOf(t, at.TracesURL, fmt.Sprintf(`"resource_attr:graphene.run":=%q`, run.Graphene)),
	}
}

// answersOf is what the readers of a run's page get from a set of stores.
func answersOf(t *testing.T, at telemetryarchive.Endpoints, run *archive.Run) [5]string {
	t.Helper()

	from := telemetryarchive.NewReader(at, time.Minute)
	scope := observe.Scope{Namespace: run.Namespace, Run: run.Graphene}
	limits := &management.LogsRequest{SinceUnixNano: run.Start.UnixNano() - 1, UntilUnixNano: run.End.UnixNano(), Limit: 25}

	logs, err := from.Logs(t.Context(), scope, limits)
	require.NoError(t, err)
	require.Len(t, logs.Records, 25)
	require.True(t, logs.End.GetTruncated())

	facets, err := from.LogFacets(t.Context(), scope, &management.LogFacetsRequest{
		Selection: limits, Fields: []string{"service.name", "severity_text"},
	})
	require.NoError(t, err)

	metrics, err := from.Metrics(t.Context(), scope, &management.MetricsRequest{
		Query: "sum by (instance) (rate(pg_up[5m]))", StepSeconds: 60,
		StartUnixNano: run.Start.UnixNano(), EndUnixNano: run.End.UnixNano(),
	})
	require.NoError(t, err)
	require.Contains(t, string(metrics), `"instance":"db"`)

	series, err := from.MetricSeries(t.Context(), scope, &management.MetricSeriesRequest{
		StartUnixNano: run.Start.UnixNano(), EndUnixNano: run.End.UnixNano(), By: []string{"__name__", "instance"},
	})
	require.NoError(t, err)
	require.Len(t, series.GetGroups(), 3)

	traces, err := from.Traces(t.Context(), scope, &management.TraceRequest{Limit: 10, Query: url.Values{
		"start": {strconv.FormatInt(run.Start.UnixMicro(), 10)}, "end": {strconv.FormatInt(run.End.UnixMicro(), 10)},
	}.Encode()})
	require.NoError(t, err)
	require.Contains(t, string(traces), `"operationName":"step"`)

	records, err := json.Marshal(logs)
	require.NoError(t, err)
	groups, err := json.Marshal(series.GetGroups())
	require.NoError(t, err)
	values, err := json.Marshal(facets.GetFacets())
	require.NoError(t, err)

	// How long a query took is the store's own.
	var samples struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(metrics, &samples))

	return [5]string{string(records), string(values), string(samples.Data), string(groups), string(traces)}
}

// The archive holds a run exactly as the shared stores did: every sample,
// every line in its stream, every span with its events and links. Copying it
// again adds nothing, and removing it leaves the other runs alone.
func TestIntegrationArchiveKeepsARunAsItWas(t *testing.T) {
	t.Parallel()

	stand := raiseArchive(t)
	end := time.Now().UTC().Truncate(time.Second).Add(-20 * time.Minute)
	runOf := func() *archive.Run {
		id := uuid.New()

		return &archive.Run{ID: id, Namespace: archiveNamespace, Graphene: id.String(), Start: end.Add(-90 * time.Minute), End: end}
	}
	first, second := runOf(), runOf()

	for _, run := range []*archive.Run{first, second} {
		stand.writeRun(t, run)

		var want [3][]string
		eventually(t, 30*time.Second, func() bool {
			want = telemetryOf(t, stand.shared, run)

			return len(want[0]) == 3*archivedSamples && len(want[1]) == archivedLines && len(want[2]) == 1
		})

		copied, err := stand.stores.Copy(t.Context(), run)
		require.NoError(t, err)
		require.Zero(t, copied.SpansDropped)

		eventually(t, 30*time.Second, func() bool {
			kept := telemetryOf(t, stand.kept, run)

			return len(kept[0]) == len(want[0]) && len(kept[1]) == len(want[1]) && len(kept[2]) == len(want[2])
		})
		kept := telemetryOf(t, stand.kept, run)
		require.Equal(t, want[0], kept[0], "metrics")
		require.Equal(t, want[1], kept[1], "logs, with the identity of their streams")
		require.Equal(t, want[2], kept[2], "traces")
		require.Equal(t, answersOf(t, stand.shared, run), answersOf(t, stand.kept, run),
			"a reader cannot tell the archive from the shared stores")
	}

	// An interrupted copy is cleared and made again.
	require.NoError(t, stand.stores.Remove(t.Context(), first))
	_, err := stand.stores.Copy(t.Context(), first)
	require.NoError(t, err)
	eventually(t, 30*time.Second, func() bool {
		kept := telemetryOf(t, stand.kept, first)

		return len(kept[0]) == 3*archivedSamples && len(kept[1]) == archivedLines && len(kept[2]) == 1
	})

	require.NoError(t, stand.stores.Remove(t.Context(), first))
	eventually(t, 30*time.Second, func() bool {
		gone := telemetryOf(t, stand.kept, first)

		return len(gone[0])+len(gone[1])+len(gone[2]) == 0
	})
	require.Len(t, telemetryOf(t, stand.kept, second)[1], archivedLines, "another run stays")

	fill, err := stand.stores.Fill(t.Context())
	require.NoError(t, err)
	for _, store := range fill {
		require.Positive(t, store.Used, store.Signal)
	}
}

// Which runs the archive takes: finished ones of a rating, the tenant's own or
// the public one, or with a working link; a deleted run is handed back for removal.
func TestIntegrationArchiveChoosesRuns(t *testing.T) {
	t.Parallel()

	e, tok, slug, _ := publishedPackFixture(t)
	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug
	repo := repositories.NewArchiveRepo(e.app.infra.Postgres.TxDB)

	var receipt struct{ ID uuid.UUID }
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/x@0.1.0", "inputs": map[string]int{"warehouses": 2}, "provider_profile_id": profileID, "bind": fixtureBind(),
	}, tok), 201, &receipt)
	require.Equal(t, "completed", finishRunWithin(t, e, base, tok, receipt.ID.String(), 30*time.Second).Status)

	// The other tests of the suite have runs of their own.
	waits := func(settled, now time.Time) bool {
		pending, err := repo.Pending(e.ctx, settled, now, 10000)
		require.NoError(t, err)

		return slices.ContainsFunc(pending, func(r archive.Run) bool {
			return r.ID == receipt.ID && r.Graphene != "" && r.End.After(r.Start)
		})
	}
	now := time.Now().Add(time.Minute)
	require.False(t, waits(now, now), "nobody comes back to a private run")

	for _, rating := range []string{"tenant", "global"} {
		rated := func(on bool) {
			e.want(e.req(http.MethodPatch, base+"/runs/"+receipt.ID.String(),
				map[string]any{"rating": map[string]bool{rating: on}}, tok), http.StatusOK, nil)
		}

		rated(true)
		require.True(t, waits(now, now), "%s rating", rating)
		rated(false)
		require.False(t, waits(now, now), "%s rating", rating)
	}

	e.want(e.req(http.MethodPost, base+"/runs/"+receipt.ID.String()+":share",
		map[string]string{"scope": "metrics"}, tok), http.StatusCreated, nil)
	require.True(t, waits(now, now))
	require.False(t, waits(now.Add(-time.Hour), now), "its telemetry is still arriving")

	require.NoError(t, repo.Begin(e.ctx, receipt.ID))
	require.NoError(t, repo.Failed(e.ctx, receipt.ID, now.Add(time.Hour), "no room"))
	require.False(t, waits(now, now), "a failed copy waits for its pause")
	require.True(t, waits(now, now.Add(2*time.Hour)))

	scope, err := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx).ByID(e.ctx, receipt.ID)
	require.NoError(t, err)

	held, err := repo.Holds(e.ctx, scope.GrapheneNamespace, scope.GrapheneID())
	require.NoError(t, err)
	require.False(t, held)

	require.NoError(t, repo.Done(e.ctx, receipt.ID, now, archive.Copied{SpansDropped: 2}))
	held, err = repo.Holds(e.ctx, scope.GrapheneNamespace, scope.GrapheneID())
	require.NoError(t, err)
	require.True(t, held)
	require.False(t, waits(now, now.Add(2*time.Hour)))

	counts, err := repo.Counts(e.ctx, now, now)
	require.NoError(t, err)
	require.Positive(t, counts.Archived)

	deleted := func() bool {
		gone, err := repo.Deleted(e.ctx, 10000)
		require.NoError(t, err)

		return slices.ContainsFunc(gone, func(r archive.Run) bool { return r.ID == receipt.ID })
	}
	require.False(t, deleted())
	e.want(e.req(http.MethodDelete, base+"/runs/"+receipt.ID.String(), nil, tok), http.StatusNoContent, nil)
	require.True(t, deleted())
	require.NoError(t, repo.Forget(e.ctx, receipt.ID))
	require.False(t, deleted())
}

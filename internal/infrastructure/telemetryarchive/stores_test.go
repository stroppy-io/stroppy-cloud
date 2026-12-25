package telemetryarchive_test

import (
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/telemetryarchive"
)

// exportHeader is what a native export of nothing is: its time range.
const exportHeader = "0123456789abcdef"

// victoria answers as all three stores do, for both sides of a copy.
type victoria struct {
	mu sync.Mutex
	// blocks, lines and spans answer the first window of a run; later ones
	// are empty unless every is set.
	blocks, lines, spans string
	every                bool
	counted              string
	// polls is how many times a deletion is still running.
	polls   int
	refuse  string
	asked   map[string]int
	queries map[string][]string

	imported string
	written  map[string]string
	stored   []*tracepb.ResourceSpans
}

func (v *victoria) answer(signal, first string) string {
	v.asked[signal]++
	if v.asked[signal] > 1 && !v.every {
		return ""
	}

	return first
}

func (v *victoria) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if r.URL.Path == v.refuse {
		http.Error(w, "no room", http.StatusInsufficientStorage)

		return
	}

	signal, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	out := ""

	switch path {
	case "api/v1/export/native":
		v.queries[path] = append(v.queries[path], r.FormValue("start")+".."+r.FormValue("end"))
		v.queries["match"] = r.Form["match[]"]
		out = exportHeader + v.answer(signal, v.blocks)
	case "api/v1/import/native":
		v.imported += bodyOf(r)
	case "api/v1/admin/tsdb/delete_series":
		v.queries[path] = append(v.queries[path], r.FormValue("match[]"))
	case "select/logsql/query":
		query := r.FormValue("query")
		v.queries[signal] = append(v.queries[signal], query)

		switch {
		case strings.Contains(query, "| stats"):
			out = v.counted
		case signal == "logs":
			out = v.answer(signal, v.lines)
		default:
			out = v.answer(signal, v.spans)
		}
	case "insert/jsonline":
		v.written[r.URL.Query().Get("_stream_fields")] += bodyOf(r)
	case "insert/opentelemetry/v1/traces":
		var request coltrace.ExportTraceServiceRequest
		if err := proto.Unmarshal([]byte(bodyOf(r)), &request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}

		v.stored = append(v.stored, request.GetResourceSpans()...)
	case "delete/run_task":
		v.queries["delete "+signal] = append(v.queries["delete "+signal], r.FormValue("filter"))
		out = `{"task_id":"7"}`
	case "delete/active_tasks":
		out = `[{"task_id":"6"}]`

		if v.polls > 0 {
			v.polls--
			out = `[{"task_id":"6"},{"task_id":"7"}]`
		}
	case "metrics":
		out = "vm_data_size_bytes{type=\"a\"} 10\nvm_data_size_bytes{type=\"b\"} 1.5e1\nvm_data_size_bytes_total 99\n" +
			"vl_data_size_bytes{type=\"a\"} 7\nvt_data_size_bytes 3\n"
	default:
		http.NotFound(w, r)

		return
	}

	_, _ = io.WriteString(w, out)
}

func bodyOf(r *http.Request) string {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return err.Error()
	}

	return string(raw)
}

func raise(t *testing.T, store *victoria, traceBytes int64) *telemetryarchive.Stores {
	t.Helper()

	store.asked, store.queries, store.written = map[string]int{}, map[string][]string{}, map[string]string{}

	server := httptest.NewServer(store)
	t.Cleanup(server.Close)

	ends := telemetryarchive.Endpoints{
		MetricsURL: server.URL + "/metrics", LogsURL: server.URL + "/logs", TracesURL: server.URL + "/traces",
	}

	return telemetryarchive.New(&telemetryarchive.Config{
		Shared: ends, Archive: ends, RunTraceBytes: traceBytes,
		Limits:         telemetryarchive.Bytes{Metrics: 100, Logs: 200, Traces: 300},
		RequestTimeout: time.Minute, DeletePoll: time.Millisecond,
	})
}

func runOf(length time.Duration) *archive.Run {
	start := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	return &archive.Run{ID: uuid.New(), Namespace: "t-one", Graphene: "run-1", Start: start, End: start.Add(length)}
}

func lineOf(stream, text string) string {
	return fmt.Sprintf(`{"_time":"2026-12-25T10:00:01.000000001Z","_msg":%q,"_stream":%q,"_stream_id":"00ff","graphene.run":"run-1"}`,
		text, stream) + "\n"
}

// storedSpan is a row of VictoriaTraces as production answers it, with an
// event and a link added.
const storedSpan = `{"_msg":"-","_stream":"{name=\"StartActivity\",resource_attr:service.name=\"graphene-pipeline\"}",` +
	`"_stream_id":"0f9d","_time":"2026-12-25T10:14:20.633470716Z","duration":"110715",` +
	`"end_time_unix_nano":"1798193660633581431","flags":"257","kind":"3","name":"StartActivity",` +
	`"parent_span_id":"95b85a5b828163ad","resource_attr:graphene.run":"run-1","resource_attr:service.name":"graphene-pipeline",` +
	`"scope_name":"temporal-sdk-go","span_attr:temporalRunID":"01a2","span_id":"bb59adcf56988fc7",` +
	`"start_time_unix_nano":"1798193660633470716","status_code":"2","status_message":"boom",` +
	`"trace_id":"add14ea7e6185c4013f17a457dc28749","event:event_name:0":"exception","event:event_time_unix_nano:0":"5",` +
	`"event:event_attr:exception.type:0":"E","link:link_trace_id:0":"aa","link:link_span_id:0":"bb"}` + "\n"

func TestCopyKeepsEverySignal(t *testing.T) {
	t.Parallel()

	const first, second = `{graphene.run="run-1",service.name="a, b=\"c\""}`, `{"odd name"="x"}`

	store := &victoria{
		blocks: "blocks", spans: storedSpan,
		lines: lineOf(first, "one") + lineOf(second, "two") + lineOf(first, "three"),
	}

	copied, err := raise(t, store, 1<<20).Copy(t.Context(), runOf(90*time.Minute))
	require.NoError(t, err)
	require.Zero(t, copied.SpansDropped)

	require.Equal(t, exportHeader+"blocks", store.imported, "the empty second hour is not sent")
	require.Equal(t, []string{"1798192800.000..1798196399.999", "1798196400.000..1798198199.999"},
		store.queries["api/v1/export/native"], "the hours do not overlap")
	require.Equal(t, []string{
		`{"graphene.namespace"="t-one","graphene.run"="run-1"}`,
		`{"graphene.namespace"="t-one","graphene.entity"="run/run-1"}`,
		`{"graphene_namespace"="t-one","graphene_run"="run-1"}`,
	}, store.queries["match"])

	require.Len(t, store.written, 2)
	require.Equal(t, 2, strings.Count(store.written["graphene.run,service.name"], "\n"))
	require.JSONEq(t, `{"_time":"2026-12-25T10:00:01.000000001Z","_msg":"two","graphene.run":"run-1"}`,
		store.written["odd name"])
	require.Contains(t, store.queries["logs"][0], `"graphene.namespace":="t-one" AND `)
	require.Contains(t, store.queries["logs"][0], `_time:[2026-12-25T10:00:00Z, 2026-12-25T10:01:00Z)`)
	require.Len(t, store.queries["logs"], 90, "a store cuts a long answer, so rows are read by the minute")
	require.Contains(t, store.queries["logs"][89], `_time:[2026-12-25T11:29:00Z, 2026-12-25T11:30:00Z)`)
	require.Len(t, store.queries["traces"], 90)

	require.Len(t, store.stored, 1)
}

func TestASpanIsStoredAsItWas(t *testing.T) {
	t.Parallel()

	store := &victoria{spans: storedSpan}

	_, err := raise(t, store, 1<<20).Copy(t.Context(), runOf(time.Hour))
	require.NoError(t, err)
	require.Len(t, store.stored, 1)

	group := store.stored[0]
	span := group.GetScopeSpans()[0].GetSpans()[0]

	require.Len(t, group.GetResource().GetAttributes(), 2)
	require.Equal(t, "temporal-sdk-go", group.GetScopeSpans()[0].GetScope().GetName())
	require.Equal(t, "add14ea7e6185c4013f17a457dc28749", hex.EncodeToString(span.GetTraceId()))
	require.Equal(t, "95b85a5b828163ad", hex.EncodeToString(span.GetParentSpanId()))
	require.Equal(t, uint64(1798193660633470716), span.GetStartTimeUnixNano())
	require.Equal(t, uint64(1798193660633581431), span.GetEndTimeUnixNano())
	require.Equal(t, tracepb.Span_SPAN_KIND_CLIENT, span.GetKind())
	require.Equal(t, uint32(257), span.GetFlags())
	require.Equal(t, tracepb.Status_STATUS_CODE_ERROR, span.GetStatus().GetCode())
	require.Equal(t, "boom", span.GetStatus().GetMessage())
	require.Equal(t, "temporalRunID", span.GetAttributes()[0].GetKey())
	require.Equal(t, "exception", span.GetEvents()[0].GetName())
	require.Equal(t, "exception.type", span.GetEvents()[0].GetAttributes()[0].GetKey())
	require.Equal(t, []byte{0xaa}, span.GetLinks()[0].GetTraceId())
}

func TestOnlySpansAreCut(t *testing.T) {
	t.Parallel()

	store := &victoria{
		blocks: "blocks", lines: lineOf(`{a="b"}`, "one"), spans: storedSpan + storedSpan + storedSpan,
		every: true, counted: `{"spans":"40"}`,
	}

	// Room for two spans of the first minute; the second is only counted.
	copied, err := raise(t, store, int64(len(storedSpan)+10)).Copy(t.Context(), runOf(2*time.Minute))
	require.NoError(t, err)
	require.Equal(t, int64(41), copied.SpansDropped)
	require.Len(t, store.stored, 2)
	require.Equal(t, 2, strings.Count(store.written["a"], "\n"))
	require.Equal(t, exportHeader+"blocks", store.imported)
}

func TestCopyRefuses(t *testing.T) {
	t.Parallel()

	const line = `{a="b"}`

	for _, tc := range []struct {
		name  string
		store *victoria
		want  error
		says  string
	}{
		{"a run without telemetry", &victoria{}, telemetryarchive.ErrNothing, ""},
		{
			"an archive without room", &victoria{blocks: "x", refuse: "/metrics/api/v1/import/native"},
			telemetryarchive.ErrStore, "507 Insufficient Storage: no room",
		},
		{
			"an unreadable source", &victoria{blocks: "x", refuse: "/logs/select/logsql/query"},
			telemetryarchive.ErrStore, "logs",
		},
		{"a line without a stream", &victoria{lines: lineOf("", "x")}, telemetryarchive.ErrStore, "stream"},
		{"a broken stream", &victoria{lines: lineOf(`{a="b`, "x")}, telemetryarchive.ErrStore, "stream"},
		{"a line that is no JSON", &victoria{lines: line}, telemetryarchive.ErrStore, "log line"},
		{"a span with a broken id", &victoria{spans: `{"trace_id":"zz"}`}, telemetryarchive.ErrStore, "trace_id"},
		{"a span with a broken time", &victoria{spans: `{"start_time_unix_nano":"-1"}`}, telemetryarchive.ErrStore, "start_time"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := raise(t, tc.store, 1<<20).Copy(t.Context(), runOf(time.Hour))
			require.ErrorIs(t, err, tc.want)
			require.ErrorContains(t, err, tc.says)
		})
	}
}

func TestRemoveWaitsForTheStores(t *testing.T) {
	t.Parallel()

	store := &victoria{polls: 3}

	require.NoError(t, raise(t, store, 1).Remove(t.Context(), runOf(time.Hour)))
	require.Zero(t, store.polls, "the answer comes after the deletion has ended")
	require.Len(t, store.queries["api/v1/admin/tsdb/delete_series"], 1)
	require.Contains(t, store.queries["delete logs"][0], `"graphene.run":="run-1"`)
	require.Contains(t, store.queries["delete traces"][0], `"resource_attr:graphene.run":="run-1"`)
}

func TestRemoveFailsWhenAStoreRefuses(t *testing.T) {
	t.Parallel()

	for _, path := range []string{
		"/metrics/api/v1/admin/tsdb/delete_series", "/logs/delete/run_task", "/traces/delete/active_tasks",
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, raise(t, &victoria{refuse: path}, 1).Remove(t.Context(), runOf(time.Hour)),
				telemetryarchive.ErrStore)
		})
	}
}

func TestFillSumsTheGaugesOfAStore(t *testing.T) {
	t.Parallel()

	fill, err := raise(t, &victoria{}, 1).Fill(t.Context())
	require.NoError(t, err)
	require.Equal(t, []archive.Fill{
		{Signal: archive.SignalMetrics, Used: 25, Limit: 100},
		{Signal: archive.SignalLogs, Used: 7, Limit: 200},
		{Signal: archive.SignalTraces, Used: 3, Limit: 300},
	}, fill)
	require.Equal(t, "[metrics logs traces]", fmt.Sprint(archive.Signals()))
}

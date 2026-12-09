package observe

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
)

// snapshot is a Jaeger search answer as Graphene serves it: two processes,
// a root with a child, a grandchild that follows from the child, and a
// second trace. Tags outside the allowlist sit beside allowed ones.
func snapshot() json.RawMessage {
	return json.RawMessage(`{"data":[{"traceID":"aaa","processes":{"p1":{"serviceName":"pipeline"},"p2":{"serviceName":"agent:db-1"}},"spans":[
		{"traceID":"aaa","spanID":"s2","operationName":"provision","processID":"p2","startTime":1700000002000000,"duration":3000000,
		 "references":[{"refType":"CHILD_OF","spanID":"s1"}],
		 "tags":[{"key":"span.kind","value":"client"},{"key":"db.statement","value":"SELECT secret FROM t"},{"key":"graphene.agent","value":"db-1"},{"key":"attempt","value":2}],
		 "logs":[{"timestamp":1700000002500000,"fields":[{"key":"event","value":"retry"},{"key":"db.statement","value":"again"},{"key":"attempt","value":2}]}]},
		{"traceID":"aaa","spanID":"s1","operationName":"run","processID":"p1","startTime":1700000000000000,"duration":10000000,
		 "tags":[{"key":"graphene.run","value":"r1"}]},
		{"traceID":"aaa","spanID":"s3","operationName":"query","processID":"p2","startTime":1700000006000000,"duration":1000000,
		 "references":[{"refType":"FOLLOWS_FROM","spanID":"s2"}],
		 "tags":[{"key":"error","value":true},{"key":"http.method","value":"GET"},{"key":"http.target","value":"/v1/x?token=abc"},{"key":"authorization","value":"Bearer x"}]},
		{"traceID":"aaa","spanID":"","operationName":"ghost"}]},{"traceID":"bbb","processes":{"p1":{"serviceName":"pipeline"}},"spans":[
		{"traceID":"bbb","spanID":"t1","operationName":"later","processID":"p1","startTime":1700000060000000,"duration":500000}]}]}`)
}

func TestRunTraceOfProjectsTypedSpans(t *testing.T) {
	t.Parallel()

	trace, err := RunTraceOf(snapshot())
	require.NoError(t, err)
	require.Len(t, trace.Traces, 2)

	first := trace.Traces[0]
	require.Equal(t, "aaa", first.TraceID)
	require.Equal(t, time.Unix(1700000000, 0).UTC(), first.Start)
	require.InDelta(t, 10000.0, first.DurationMS, 0.01)
	require.Equal(t, []string{"agent:db-1", "pipeline"}, first.Services)

	require.Len(t, first.Spans, 3)
	root, child, follow := first.Spans[0], first.Spans[1], first.Spans[2]
	require.Equal(t, "s1", root.SpanID)
	require.Empty(t, root.ParentID)
	require.Equal(t, "pipeline", root.Service)
	require.InDelta(t, 10000.0, root.DurationMS, 0.01)
	require.Equal(t, map[string]string{"graphene.run": "r1"}, root.Attributes)
	require.False(t, root.Failed)

	require.Equal(t, "s1", child.ParentID)
	require.Equal(t, "client", child.Kind)
	require.Equal(t, map[string]string{"span.kind": "client", "graphene.agent": "db-1", "attempt": "2"}, child.Attributes)
	require.Len(t, child.Events, 1)
	require.Equal(t, "retry", child.Events[0].Name)
	require.Equal(t, time.Unix(1700000002, 500000000).UTC(), child.Events[0].At)
	require.Equal(t, map[string]string{"event": "retry", "attempt": "2"}, child.Events[0].Attributes)

	require.Equal(t, "s2", follow.ParentID)
	require.True(t, follow.Failed)
	require.Equal(t, map[string]string{"error": "true", "http.method": "GET"}, follow.Attributes)
}

func TestRunTraceOfDropsWhatIsNotAllowlisted(t *testing.T) {
	t.Parallel()

	trace, err := RunTraceOf(snapshot())
	require.NoError(t, err)

	raw, err := json.Marshal(trace)
	require.NoError(t, err)
	for _, secret := range []string{"secret", "token=abc", "Bearer", "db.statement", "http.target", "authorization"} {
		require.NotContains(t, string(raw), secret)
	}
}

func TestTraceSourcePositionIsScopedAndSafe(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, line, column string
		file               any
		valid              bool
	}{
		{name: "relative", file: "bench/load.star", line: "7", column: "3", valid: true},
		{name: "not truncated", file: strings.Repeat("x", 220) + ".star", line: "1", column: "1", valid: true},
		{name: "absolute", file: "/home/user/load.star", line: "7", column: "3"},
		{name: "traversal", file: "bench/../load.star", line: "7", column: "3"},
		{name: "volume", file: `C:\work\load.star`, line: "7", column: "3"},
		{name: "control", file: "bench/\nload.star", line: "7", column: "3"},
		{name: "over limit", file: strings.Repeat("x", 1025), line: "7", column: "3"},
		{name: "zero line", file: "load.star", line: "0", column: "3"},
		{name: "fractional column", file: "load.star", line: "7", column: "3.5"},
		{name: "missing file", line: "7", column: "3"},
		{name: "numeric file", file: 42, line: "7", column: "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			file, err := json.Marshal(tc.file)
			require.NoError(t, err)
			raw := fmt.Sprintf(`{"data":[{"traceID":"trace","spans":[
				{"spanID":"parent","startTime":1},
				{"spanID":"activity","operationName":"RunActivity:measure","startTime":2,"tags":[
					{"key":"code.file.path","value":%s},
					{"key":"code.line.number","value":%s},
					{"key":"code.column.number","value":%s}]}]}]}`, file, tc.line, tc.column)
			trace, err := RunTraceOf(json.RawMessage(raw))
			require.NoError(t, err)
			require.Len(t, trace.Traces, 1)
			spans := trace.Traces[0].Spans
			require.Len(t, spans, 2)
			require.False(t, spans[0].Source.Valid())
			require.Equal(t, tc.valid, spans[1].Source.Valid())
			require.Empty(t, spans[1].Attributes)
			if tc.valid {
				require.Equal(t, tc.file, spans[1].Source.File)
				require.Equal(t, tc.line, fmt.Sprint(spans[1].Source.Line))
				require.Equal(t, tc.column, fmt.Sprint(spans[1].Source.Column))
			}
		})
	}
}

func TestAttributeOfCapsAndSkips(t *testing.T) {
	t.Parallel()

	long := make([]rune, TraceAttributeLimit+50)
	for i := range long {
		long[i] = 'x'
	}

	tests := []struct {
		name string
		tag  jaegerTag
		want string
	}{
		{name: "allowed string", tag: jaegerTag{Key: "db.system", Value: "postgresql"}, want: "postgresql"},
		{name: "not allowlisted", tag: jaegerTag{Key: "db.user", Value: "postgres"}, want: ""},
		{name: "int", tag: jaegerTag{Key: "http.status_code", Value: float64(503)}, want: "503"},
		{name: "float", tag: jaegerTag{Key: "attempt", Value: float64(2.5)}, want: "2.5"},
		{name: "bool", tag: jaegerTag{Key: "error", Value: false}, want: "false"},
		{name: "capped", tag: jaegerTag{Key: "http.route", Value: string(long)}, want: string(long[:TraceAttributeLimit]) + "…"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, allowed := attributeOf(tc.tag)
			require.Equal(t, tc.want != "", allowed)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestRunTraceOfRefusesGarbage(t *testing.T) {
	t.Parallel()

	_, err := RunTraceOf(json.RawMessage(`{"data": 5}`))
	require.Error(t, err)
	reason, _ := errs.ReasonOf(err)
	require.Equal(t, "telemetry_unavailable", reason)

	trace, err := RunTraceOf(json.RawMessage(`{"data":[]}`))
	require.NoError(t, err)
	require.Empty(t, trace.Traces)
}

//go:build integration

package application

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// Trace is the door's ObserveAPI.Trace: one Jaeger snapshot of the run, three
// traces ten seconds apart, each a root with a child and a grandchild that
// failed carrying a statement and a token the typed answer must not show.
// Only traces that start inside the query's window are answered, at most its
// limit — the way Jaeger bounds a search.
func (f *fakeGraphene) Trace(ctx context.Context, req *connect.Request[managementv1.TraceRequest],
	stream *connect.ServerStream[managementv1.TraceChunk],
) error {
	ns, id, err := observeScope(req.Header(), req.Msg.GetRef())
	if err != nil {
		return err
	}

	f.mu.Lock()
	run, ok := f.lookup(ns, id)
	f.mu.Unlock()
	if !ok {
		return connect.NewError(connect.CodeNotFound, fmt.Errorf("workflow not found for ID: %s", req.Msg.GetRef()))
	}

	query, err := url.ParseQuery(req.Msg.GetQuery())
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}

	start, end := microOf(query.Get("start")), microOf(query.Get("end"))
	limit := int(req.Msg.GetLimit())
	if limit <= 0 {
		limit = 3
	}

	data := []map[string]any{}
	for i := range min(limit, 3) {
		at := run.rec.Start.Add(time.Duration(i) * 10 * time.Second)
		if at.UnixMicro() < start || at.UnixMicro() > end {
			continue
		}

		data = append(data, map[string]any{
			"traceID": fmt.Sprintf("trace%d", i),
			"processes": map[string]any{
				"p1": map[string]any{"serviceName": "pipeline"},
				"p2": map[string]any{"serviceName": "agent:db-1"},
			},
			"spans": []map[string]any{
				{
					"traceID": fmt.Sprintf("trace%d", i), "spanID": "root", "operationName": "run", "processID": "p1",
					"startTime": at.UnixMicro(), "duration": int64(5 * time.Second / time.Microsecond),
					"tags": []map[string]any{{"key": "graphene.run", "value": id}},
				},
				{
					"traceID": fmt.Sprintf("trace%d", i), "spanID": "child", "operationName": "provision", "processID": "p2",
					"startTime": at.UnixMicro(), "duration": int64(2 * time.Second / time.Microsecond),
					"references": []map[string]any{{"refType": "CHILD_OF", "spanID": "root"}},
					"tags": []map[string]any{
						{"key": "span.kind", "value": "client"},
						{"key": "graphene.agent", "value": "db-1"},
						{"key": "graphene.role", "value": "machine"},
					},
				},
				{
					"traceID": fmt.Sprintf("trace%d", i), "spanID": "grandchild", "operationName": "query", "processID": "p2",
					"startTime": at.Add(time.Second).UnixMicro(), "duration": int64(time.Second / time.Microsecond),
					"references": []map[string]any{{"refType": "CHILD_OF", "spanID": "child"}},
					"tags": []map[string]any{
						{"key": "error", "value": true},
						{"key": "http.method", "value": "GET"},
						{"key": "http.target", "value": "/v1/x?token=abc"},
						{"key": "db.statement", "value": "SELECT secret"},
						{"key": "code.file.path", "value": "bench/fixture.star"},
						{"key": "code.line.number", "value": 7},
						{"key": "code.column.number", "value": 3},
					},
				},
			},
		})
	}

	snapshot, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return err
	}

	return stream.Send(&managementv1.TraceChunk{Chunk: &managementv1.TraceChunk_Snapshot{Snapshot: snapshot}})
}

func microOf(value string) int64 {
	if value == "" {
		return 0
	}

	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0
	}

	return n
}

// A run's trace tab over the real ObserveAPI.Trace: the window and the limit
// reach the door, the answer is typed, and nothing outside the allowlist
// is served.
func TestIntegrationRunTrace(t *testing.T) {
	t.Parallel()

	e, tok, slug, _ := publishedPackFixture(t)
	base := "/api/v1/t/" + slug
	var r runView
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/x@0.1.0/x", "provider_profile_id": e.yandexProfile(tok, slug), "bind": fixtureBind(),
	}, tok), http.StatusCreated, &r)
	require.Equal(t, "completed", finishRunWithin(t, e, base, tok, r.ID, 30*time.Second).Status)

	type span struct {
		TraceID    string            `json:"trace_id"`
		SpanID     string            `json:"span_id"`
		ParentID   string            `json:"parent_id"`
		Service    string            `json:"service"`
		Operation  string            `json:"operation"`
		Start      time.Time         `json:"start"`
		Kind       string            `json:"kind"`
		DurationMS float64           `json:"duration_ms"`
		Attributes map[string]string `json:"attributes"`
		Events     []struct {
			Name string `json:"name"`
		} `json:"events"`
		Failed bool                     `json:"failed"`
		Source *oas.TraceSourcePosition `json:"source_position,omitempty"`
	}
	type trace struct {
		TraceID  string `json:"trace_id"`
		Services []string
		Spans    []span `json:"spans"`
	}
	type page struct {
		Window struct {
			Start time.Time `json:"start"`
			End   time.Time `json:"end"`
		} `json:"window"`
		Traces    []trace `json:"traces"`
		Truncated bool    `json:"truncated"`
	}

	var all page
	e.want(e.req(http.MethodGet, base+"/runs/"+r.ID+"/trace", nil, tok), http.StatusOK, &all)
	require.Len(t, all.Traces, 3)
	require.False(t, all.Truncated)
	require.Equal(t, "trace0", all.Traces[0].TraceID)
	require.Equal(t, []string{"agent:db-1", "pipeline"}, all.Traces[0].Services)
	require.Len(t, all.Traces[0].Spans, 3)

	root, child, failed := all.Traces[0].Spans[0], all.Traces[0].Spans[1], all.Traces[0].Spans[2]
	require.Equal(t, "run", root.Operation)
	require.Empty(t, root.ParentID)
	require.Equal(t, "child", failed.ParentID)
	require.Equal(t, "root", child.ParentID)
	require.Equal(t, "client", child.Kind)
	require.Equal(t, map[string]string{
		"span.kind": "client", "graphene.agent": "db-1", "graphene.role": "machine",
	}, child.Attributes)
	require.True(t, failed.Failed)
	require.Nil(t, root.Source)
	require.Nil(t, child.Source)
	require.Equal(t, &oas.TraceSourcePosition{File: "bench/fixture.star", Line: 7, Column: 3}, failed.Source)
	require.Equal(t, map[string]string{"error": "true", "http.method": "GET"}, failed.Attributes)
	require.Empty(t, failed.Events)

	raw, err := json.Marshal(all)
	require.NoError(t, err)
	for _, secret := range []string{"token=abc", "SELECT secret", "http.target", "db.statement"} {
		require.NotContains(t, string(raw), secret)
	}

	t.Run("the window reaches the door", func(t *testing.T) {
		half := all.Window.Start.Add(all.Window.End.Sub(all.Window.Start) / 2)
		var narrowed page
		e.want(e.req(http.MethodGet, base+"/runs/"+r.ID+"/trace?start="+url.QueryEscape(half.Format(time.RFC3339Nano)), nil, tok),
			http.StatusOK, &narrowed)
		// The contract spells date-times to the second: the window is the
		// caller's one, truncated the way the wire spells it.
		require.True(t, narrowed.Window.Start.Equal(half.Truncate(time.Second)), "%v vs %v", narrowed.Window.Start, half)
		require.Equal(t, all.Window.End, narrowed.Window.End)
		require.Less(t, len(narrowed.Traces), len(all.Traces))
		for _, tr := range narrowed.Traces {
			for _, s := range tr.Spans {
				require.False(t, s.Start.Before(half.Add(-time.Second)), "span %s started at %v", s.SpanID, s.Start)
			}
		}
	})

	t.Run("the limit caps the answer and says so", func(t *testing.T) {
		var capped page
		e.want(e.req(http.MethodGet, base+"/runs/"+r.ID+"/trace?limit=1", nil, tok), http.StatusOK, &capped)
		require.Len(t, capped.Traces, 1)
		require.True(t, capped.Truncated)
	})

	t.Run("a caller is required", func(t *testing.T) {
		e.problem(e.req(http.MethodGet, base+"/runs/"+r.ID+"/trace", nil, ""), http.StatusUnauthorized, "unauthenticated")
	})
}

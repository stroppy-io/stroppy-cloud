package api

import (
	"context"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// GetRunTrace — the run's traces inside the window, typed.
func (h *Handler) GetRunTrace(ctx context.Context, params oas.GetRunTraceParams) (*oas.RunTrace, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	var start, end time.Time
	if v, ok := params.Start.Get(); ok {
		start = v
	}

	if v, ok := params.End.Get(); ok {
		end = v
	}

	trace, err := h.deps.Observe.Trace(ctx, actor, tenant.ID, params.ID, observe.TraceQuery{
		Service: params.Service.Or(""), Start: start, End: end, Limit: params.Limit.Or(observe.TraceDefaultLimit),
	})
	if err != nil {
		return nil, err
	}

	return runTraceOf(trace), nil
}

func runTraceOf(trace observe.RunTrace) *oas.RunTrace {
	window := oas.RunTraceWindow{Start: trace.Window.Start, End: trace.Window.End}
	if trace.Window.Segment != "" {
		window.Segment = oas.NewOptString(trace.Window.Segment)
	}

	out := &oas.RunTrace{
		Window: window, Traces: make([]oas.RunTraceItem, 0, len(trace.Traces)), Truncated: trace.Truncated,
	}

	for i := range trace.Traces {
		item := &trace.Traces[i]

		row := oas.RunTraceItem{
			TraceID: item.TraceID, Start: item.Start, DurationMs: item.DurationMS, Services: item.Services,
			Spans: make([]oas.TraceSpan, 0, len(item.Spans)),
		}
		for j := range item.Spans {
			source := &item.Spans[j]

			events := make([]oas.TraceEvent, 0, len(source.Events))
			for _, e := range source.Events {
				events = append(events, oas.TraceEvent{At: e.At, Name: e.Name, Attributes: e.Attributes})
			}

			wire := oas.TraceSpan{
				TraceID: source.TraceID, SpanID: source.SpanID, Service: source.Service,
				Operation: source.Operation, Start: source.Start, DurationMs: source.DurationMS,
				Attributes: source.Attributes, Events: events, Failed: source.Failed,
				ParentID: oas.NewOptString(source.ParentID), Kind: oas.NewOptString(source.Kind),
			}
			if location := source.Source; location.Valid() {
				wire.SourcePosition.SetTo(oas.TraceSourcePosition{
					File: location.File, Line: location.Line, Column: location.Column,
				})
			}

			row.Spans = append(row.Spans, wire)
		}

		out.Traces = append(out.Traces, row)
	}

	return out
}

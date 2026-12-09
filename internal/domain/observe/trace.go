package observe

import (
	"context"
	"encoding/json"
	"io/fs"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
)

// Limits of one trace page: how long an attribute value may be (a longer
// value is a payload, not a label), the traces a page shows by default and
// the most a page may ask for.
const (
	TraceAttributeLimit = 200
	TraceDefaultLimit   = 50
	traceLimit          = 200
)

// The tag keys the projection reads by name.
const (
	tagSpanKind = "span.kind"
	tagError    = "error"
	tagMessage  = "message"
	tagName     = "name"
	tagEvent    = "event"

	refChild   = "CHILD_OF"
	refFollows = "FOLLOWS_FROM"

	microsPerMilli = 1000
)

// TraceSpan is one span of the run's traces: what the span says about
// itself, with the attributes of the allowlist and nothing else.
type TraceSpan struct {
	TraceID    string              `json:"trace_id"`
	SpanID     string              `json:"span_id"`
	ParentID   string              `json:"parent_id,omitempty"`
	Service    string              `json:"service"`
	Operation  string              `json:"operation"`
	Kind       string              `json:"kind,omitempty"`
	Start      time.Time           `json:"start"`
	DurationMS float64             `json:"duration_ms"`
	Attributes map[string]string   `json:"attributes"`
	Events     []TraceEvent        `json:"events"`
	Failed     bool                `json:"failed"`
	Source     TraceSourcePosition `json:"source_position,omitzero"`
}

// TraceSourcePosition is the location supplied by this span, not a nearby event.
type TraceSourcePosition struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

func (p TraceSourcePosition) Valid() bool {
	const maxSourcePathBytes = 1024

	return p.Line > 0 && p.Column > 0 && len(p.File) <= maxSourcePathBytes && p.File != "." &&
		fs.ValidPath(p.File) && !strings.ContainsAny(p.File, "\\:") && strings.IndexFunc(p.File, unicode.IsControl) < 0
}

// TraceEvent is a timed annotation of a span, with the same allowlist.
type TraceEvent struct {
	At         time.Time         `json:"at"`
	Name       string            `json:"name"`
	Attributes map[string]string `json:"attributes"`
}

// RunTraceTrace is one trace: its spans in time order.
type RunTraceTrace struct {
	TraceID    string      `json:"trace_id"`
	Start      time.Time   `json:"start"`
	DurationMS float64     `json:"duration_ms"`
	Services   []string    `json:"services"`
	Spans      []TraceSpan `json:"spans"`
}

// RunTrace is the run's traces inside a window. Truncated says the trace
// limit was reached: a narrower window may hold more.
type RunTrace struct {
	Window    Window          `json:"window"`
	Traces    []RunTraceTrace `json:"traces"`
	Truncated bool            `json:"truncated"`
}

// TraceQuery narrows the window; a service keeps only that service's traces.
type TraceQuery struct {
	Service string
	Start   time.Time
	End     time.Time
	Limit   int
}

// Traces reads the Jaeger JSON snapshot of a run's traces through Graphene.
type Traces interface {
	Snapshot(ctx context.Context, scope Scope, service string, start, end time.Time, limit int) (json.RawMessage, error)
}

// WithTraces connects the trace store.
func (s *Service) WithTraces(traces Traces) *Service {
	s.traces = traces

	return s
}

// Trace is the run's traces inside the window, typed and without secrets.
func (s *Service) Trace(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID,
	query TraceQuery,
) (RunTrace, error) {
	if s.traces == nil {
		return RunTrace{}, errs.New(errs.CodeUnavailable, "trace store is not connected").Because("telemetry_unavailable")
	}

	run, err := s.runs.Get(ctx, actor, tenantID, runID)
	if err != nil {
		return RunTrace{}, err
	}

	window, err := WindowOf(run, "", query.Start, query.End)
	if err != nil {
		return RunTrace{}, err
	}

	limit := query.Limit
	if limit <= 0 || limit > traceLimit {
		limit = TraceDefaultLimit
	}

	raw, err := s.traces.Snapshot(ctx, ScopeOf(run), query.Service, window.Start, window.End, limit)
	if err != nil {
		return RunTrace{}, err
	}

	trace, err := RunTraceOf(raw)
	if err != nil {
		return RunTrace{}, err
	}

	trace.Window = window
	trace.Truncated = len(trace.Traces) >= limit

	return trace, nil
}

// The Jaeger search answer, decoded. The wire spells its keys in camelCase;
// decodePage renames them to the snake case these tags carry.
type jaegerTrace struct {
	TraceID   string            `json:"trace_id"`
	Processes map[string]string `json:"processes"` // process id → service name
	Spans     []jaegerSpan      `json:"spans"`
}

type jaegerSpan struct {
	SpanID        string      `json:"span_id"`
	OperationName string      `json:"operation_name"`
	ProcessID     string      `json:"process_id"`
	StartTime     int64       `json:"start_time"` // microseconds
	Duration      int64       `json:"duration"`   // microseconds
	References    []jaegerRef `json:"references"`
	Tags          []jaegerTag `json:"tags"`
	Logs          []jaegerLog `json:"logs"`
}

type jaegerRef struct {
	RefType string `json:"ref_type"`
	SpanID  string `json:"span_id"`
}

type jaegerTag struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

type jaegerLog struct {
	Timestamp int64       `json:"timestamp"` // microseconds
	Fields    []jaegerTag `json:"fields"`
}

// decodePage reads Jaeger's search answer: its keys renamed to snake case
// first, so the types above carry lint-clean tags.
func decodePage(raw json.RawMessage) ([]jaegerTrace, error) {
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, traceUnavailable()
	}

	renamed, err := json.Marshal(renameWire(tree))
	if err != nil {
		return nil, traceUnavailable()
	}

	var page struct {
		Data []struct {
			TraceID   string `json:"trace_id"`
			Processes map[string]struct {
				ServiceName string `json:"service_name"`
			} `json:"processes"`
			Spans []jaegerSpan `json:"spans"`
		} `json:"data"`
	}
	if err := json.Unmarshal(renamed, &page); err != nil {
		return nil, traceUnavailable()
	}

	out := make([]jaegerTrace, 0, len(page.Data))
	for _, t := range page.Data {
		trace := jaegerTrace{TraceID: t.TraceID, Processes: map[string]string{}, Spans: t.Spans}
		for id, process := range t.Processes {
			trace.Processes[id] = process.ServiceName
		}

		out = append(out, trace)
	}

	return out, nil
}

// renameWire renames the known camelCase keys of a decoded JSON tree in
// place; values, attribute keys among them, stay as they are.
// wireKey is a Jaeger key's snake case name; a key it does not spell in
// camelCase keeps its name.
func wireKey(key string) string {
	switch key {
	case "traceID":
		return "trace_id"
	case "serviceName":
		return "service_name"
	case "spanID":
		return "span_id"
	case "operationName":
		return "operation_name"
	case "processID":
		return "process_id"
	case "startTime":
		return "start_time"
	case "refType":
		return "ref_type"
	}

	return key
}

func renameWire(node any) any {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			value[key] = renameWire(child)
		}

		renamed := map[string]any{}
		for key, child := range value {
			renamed[wireKey(key)] = child
		}

		return renamed
	case []any:
		for i := range value {
			value[i] = renameWire(value[i])
		}
	}

	return node
}

func traceUnavailable() error {
	return errs.New(errs.CodeUnavailable, "Graphene returned a trace snapshot that does not parse").
		Because("telemetry_unavailable")
}

// traceAttributeAllowed is the allowlist: what a span may say about itself.
// A name not here is dropped, not hidden — statements, targets, headers and
// payloads can carry credentials and data, and no denylist can tell a clean
// one from a dirty one.
func traceAttributeAllowed(key string) bool {
	switch key {
	case tagSpanKind, tagError, tagEvent, "status.code", "exception.type",
		"http.method", "http.status_code", "http.route",
		"db.system", "db.operation", "db.name",
		"rpc.service", "rpc.method", "messaging.system", "messaging.operation.name",
		"server.address", "graphene.namespace", "graphene.run",
		"graphene.agent", "graphene.entity", "graphene.role", "graphene.activity", "activity", "attempt":
		return true
	}

	return false
}

// RunTraceOf projects a Jaeger search answer onto typed traces: allowed
// attributes only, microsecond times, parents by reference, spans in time
// order. A span without an id is nothing to show and is left out.
func RunTraceOf(raw json.RawMessage) (RunTrace, error) {
	data, err := decodePage(raw)
	if err != nil {
		return RunTrace{}, err
	}

	out := RunTrace{Traces: []RunTraceTrace{}}

	for _, t := range data {
		if trace, ok := projectTrace(t); ok {
			out.Traces = append(out.Traces, trace)
		}
	}

	slices.SortFunc(out.Traces, func(a, b RunTraceTrace) int { return a.Start.Compare(b.Start) })

	return out, nil
}

func projectTrace(wire jaegerTrace) (RunTraceTrace, bool) {
	trace := RunTraceTrace{TraceID: wire.TraceID, Services: []string{}, Spans: []TraceSpan{}}
	services := map[string]bool{}

	for i := range wire.Spans {
		if wire.Spans[i].SpanID == "" {
			continue
		}

		span := spanOf(wire, &wire.Spans[i])
		if span.Service != "" {
			services[span.Service] = true
		}

		trace.Spans = append(trace.Spans, span)
	}

	if len(trace.Spans) == 0 {
		return RunTraceTrace{}, false
	}

	slices.SortFunc(trace.Spans, func(a, b TraceSpan) int { return a.Start.Compare(b.Start) })

	trace.Start, trace.DurationMS = boundsOf(trace.Spans)
	for service := range services {
		trace.Services = append(trace.Services, service)
	}

	sort.Strings(trace.Services)

	return trace, true
}

// spanOf types one span: its process names the service, its first reference
// names the parent, its tags and logs pass the allowlist.
func spanOf(wire jaegerTrace, source *jaegerSpan) TraceSpan {
	span := TraceSpan{
		TraceID: wire.TraceID, SpanID: source.SpanID, Operation: source.OperationName,
		Start: time.UnixMicro(source.StartTime).UTC(), DurationMS: float64(source.Duration) / microsPerMilli,
		Attributes: map[string]string{}, Events: []TraceEvent{},
	}
	span.Service = wire.Processes[source.ProcessID]

	for _, ref := range source.References {
		if span.ParentID == "" && (ref.RefType == refChild || ref.RefType == refFollows) {
			span.ParentID = ref.SpanID
		}
	}

	span.Kind, span.Failed, span.Attributes = spanAttributes(source.Tags)
	span.Events = eventsOf(source.Logs)
	span.Source = traceSourceOf(source.Tags)

	return span
}

func traceSourceOf(tags []jaegerTag) TraceSourcePosition {
	var source TraceSourcePosition

	for _, tag := range tags {
		switch tag.Key {
		case "code.file.path":
			switch file := tag.Value.(type) {
			case string:
				source.File = file
			default:
				return TraceSourcePosition{}
			}
		case "code.line.number":
			source.Line = traceSourceCoordinate(tag.Value)
		case "code.column.number":
			source.Column = traceSourceCoordinate(tag.Value)
		}
	}

	if !source.Valid() {
		return TraceSourcePosition{}
	}

	return source
}

func traceSourceCoordinate(value any) int {
	n, err := strconv.ParseInt(textOf(value), 10, 32)
	if err != nil {
		return 0
	}

	return int(n)
}

// spanAttributes reads a span's tags: its kind, its failure and the
// allowlisted attributes.
func spanAttributes(tags []jaegerTag) (string, bool, map[string]string) {
	kind, failed := "", false
	attrs := map[string]string{}

	for _, tag := range tags {
		value, allowed := attributeOf(tag)
		if !allowed {
			continue
		}

		attrs[tag.Key] = value
		switch tag.Key {
		case tagSpanKind:
			kind = value
		case tagError:
			failed = isTruthy(tag.Value)
		}
	}

	return kind, failed, attrs
}

func eventsOf(logs []jaegerLog) []TraceEvent {
	events := make([]TraceEvent, 0, len(logs))
	for _, log := range logs {
		event := TraceEvent{At: time.UnixMicro(log.Timestamp).UTC(), Attributes: map[string]string{}}
		for _, field := range log.Fields {
			switch field.Key {
			case tagMessage, tagName, tagEvent:
				event.Name = capped(textOf(field.Value))
			}

			if value, allowed := attributeOf(field); allowed {
				event.Attributes[field.Key] = value
			}
		}

		events = append(events, event)
	}

	return events
}

// boundsOf is when the first span starts and when the last one ends.
func boundsOf(spans []TraceSpan) (time.Time, float64) {
	start, end := spans[0].Start, spans[0].Start
	for i := range spans {
		if stop := spans[i].Start.Add(time.Duration(spans[i].DurationMS * float64(time.Millisecond))); stop.After(end) {
			end = stop
		}
	}

	return start, float64(end.Sub(start)) / float64(time.Millisecond)
}

// isTruthy reads Jaeger's bools: a tag may arrive as a bool or as its text.
func isTruthy(v any) bool {
	switch value := v.(type) {
	case bool:
		return value
	case string:
		return value == "true" || value == "1"
	}

	return false
}

// attributeOf renders an allowlisted tag's value as capped text; a tag
// outside the allowlist is nothing to serve.
func attributeOf(tag jaegerTag) (string, bool) {
	if !traceAttributeAllowed(tag.Key) {
		return "", false
	}

	return capped(textOf(tag.Value)), true
}

// textOf renders a tag's value the way Jaeger typed it: text, bool or
// number without exponent; anything else as its JSON.
func textOf(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}

	return strings.Trim(string(raw), `"`)
}

// capped shortens a value to the attribute limit.
func capped(text string) string {
	if utf8.RuneCountInString(text) <= TraceAttributeLimit {
		return text
	}

	return string([]rune(text)[:TraceAttributeLimit]) + "…"
}

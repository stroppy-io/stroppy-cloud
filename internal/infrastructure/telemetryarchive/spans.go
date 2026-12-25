package telemetryarchive

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	common "go.opentelemetry.io/proto/otlp/common/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
)

// VictoriaTraces keeps a span as a flat row of strings; these are the names
// its fields are stored under (lib/protoparser/opentelemetry/pb). An event's
// and a link's fields end in ":<number>".
const (
	prefixResource = "resource_attr:"
	prefixScope    = "scope_attr:"
	prefixSpan     = "span_attr:"
	prefixEvent    = "event:"
	prefixLink     = "link:"
	prefixEventOwn = "event_attr:"
	prefixLinkOwn  = "link_attr:"
)

// spanOf makes the OTLP span of a stored row, so that storing it again gives
// the same row. Attribute values are strings in the store already.
func spanOf(line []byte) (*tracepb.ResourceSpans, error) {
	var stored map[string]string
	if err := json.Unmarshal(line, &stored); err != nil {
		return nil, fmt.Errorf("%w: a span: %w", ErrStore, err)
	}

	read := &rowReader{fields: stored}

	span := &tracepb.Span{
		TraceId: read.id("trace_id"), SpanId: read.id("span_id"), ParentSpanId: read.id("parent_span_id"),
		TraceState: stored["trace_state"], Flags: read.count("flags"), Name: stored["name"],
		Kind:                   tracepb.Span_SpanKind(read.enum("kind")),
		StartTimeUnixNano:      read.moment("start_time_unix_nano"),
		EndTimeUnixNano:        read.moment("end_time_unix_nano"),
		Attributes:             attributesOf(stored, prefixSpan),
		DroppedAttributesCount: read.count("dropped_attributes_count"),
		DroppedEventsCount:     read.count("dropped_events_count"),
		DroppedLinksCount:      read.count("dropped_links_count"),
		Status: &tracepb.Status{
			Message: stored["status_message"], Code: tracepb.Status_StatusCode(read.enum("status_code")),
		},
	}

	for _, fields := range numbered(stored, prefixEvent) {
		event := &rowReader{fields: fields}
		span.Events = append(span.Events, &tracepb.Span_Event{
			TimeUnixNano: event.moment("event_time_unix_nano"), Name: fields["event_name"],
			DroppedAttributesCount: event.count("event_dropped_attributes_count"),
			Attributes:             attributesOf(fields, prefixEventOwn),
		})
		read.keep(event.err)
	}

	for _, fields := range numbered(stored, prefixLink) {
		link := &rowReader{fields: fields}
		span.Links = append(span.Links, &tracepb.Span_Link{
			TraceId: link.id("link_trace_id"), SpanId: link.id("link_span_id"),
			TraceState: fields["link_trace_state"], Flags: link.count("link_flags"),
			DroppedAttributesCount: link.count("link_dropped_attributes_count"),
			Attributes:             attributesOf(fields, prefixLinkOwn),
		})
		read.keep(link.err)
	}

	if read.err != nil {
		return nil, read.err
	}

	return &tracepb.ResourceSpans{
		Resource: &resource.Resource{Attributes: attributesOf(stored, prefixResource)},
		ScopeSpans: []*tracepb.ScopeSpans{{
			Scope: &common.InstrumentationScope{
				Name: stored["scope_name"], Version: stored["scope_version"],
				Attributes: attributesOf(stored, prefixScope),
			},
			Spans: []*tracepb.Span{span},
		}},
	}, nil
}

// attributesOf are the fields under a prefix, in a stable order.
func attributesOf(fields map[string]string, prefix string) []*common.KeyValue {
	var out []*common.KeyValue

	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if key, ok := strings.CutPrefix(name, prefix); ok {
			out = append(out, &common.KeyValue{Key: key, Value: &common.AnyValue{
				Value: &common.AnyValue_StringValue{StringValue: fields[name]},
			}})
		}
	}

	return out
}

// numbered gathers "<prefix><field>:<number>" by the number, in its order.
func numbered(stored map[string]string, prefix string) []map[string]string {
	byNumber := map[int]map[string]string{}

	for name, value := range stored {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}

		colon := strings.LastIndexByte(rest, ':')
		if colon < 0 {
			continue
		}

		number, err := strconv.Atoi(rest[colon+1:])
		if err != nil {
			continue
		}

		if byNumber[number] == nil {
			byNumber[number] = map[string]string{}
		}

		byNumber[number][rest[:colon]] = value
	}

	out := make([]map[string]string, 0, len(byNumber))
	for _, number := range slices.Sorted(maps.Keys(byNumber)) {
		out = append(out, byNumber[number])
	}

	return out
}

// rowReader reads typed values of a stored row; the store leaves out empty
// ones. The first malformed value is the reader's error.
type rowReader struct {
	fields map[string]string
	err    error
}

func (r *rowReader) keep(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *rowReader) id(name string) []byte {
	raw, err := hex.DecodeString(r.fields[name])
	r.malformed(name, err)

	return raw
}

// text is a field's value and whether the store has one.
func (r *rowReader) text(name string) (string, bool) {
	text := r.fields[name]

	return text, text != ""
}

func (r *rowReader) malformed(name string, err error) {
	if err != nil {
		r.keep(fmt.Errorf("%w: a span's %s: %w", ErrStore, name, err))
	}
}

func (r *rowReader) moment(name string) uint64 {
	text, stored := r.text(name)
	if !stored {
		return 0
	}

	value, err := strconv.ParseUint(text, 10, 64)
	r.malformed(name, err)

	return value
}

func (r *rowReader) count(name string) uint32 {
	text, stored := r.text(name)
	if !stored {
		return 0
	}

	value, err := strconv.ParseUint(text, 10, 32)
	r.malformed(name, err)

	return uint32(value)
}

func (r *rowReader) enum(name string) int32 {
	text, stored := r.text(name)
	if !stored {
		return 0
	}

	value, err := strconv.ParseInt(text, 10, 32)
	r.malformed(name, err)

	return int32(value)
}

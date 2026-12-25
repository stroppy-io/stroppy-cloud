package graphene

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"github.com/graphene-ci/graphene/pkg/telemetry"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Logs reads a run's log pages.
type Logs struct{ from Telemetry }

// Metrics reads metric snapshots.
type Metrics struct{ from Telemetry }

// NewLogs builds the log reader.
func NewLogs(from Telemetry) *Logs { return &Logs{from: from} }

// NewMetrics builds the metric reader.
func NewMetrics(from Telemetry) *Metrics { return &Metrics{from: from} }

// logCursor keeps Graphene's page token opaque. An exhausted forward page
// is replayed on the next poll, skipping the records already delivered. This
// preserves equal timestamps without inventing a Graphene cursor. Older
// pages retain their original time window; forward pages extend its end.
type logCursor struct {
	Token     string        `json:"p,omitempty"`
	Skip      int           `json:"n,omitempty"`
	Start     int64         `json:"s"`
	End       int64         `json:"e,omitempty"`
	Direction string        `json:"d"`
	Scope     observe.Scope `json:"scope"`
	Filter    string        `json:"f"`
}

func encodeLogCursor(c logCursor) string {
	b, _ := json.Marshal(c) //nolint:errcheck // scalar fields
	return base64.RawURLEncoding.EncodeToString(b)
}

// logFacetValues is how many values of each field a facet answer carries.
const logFacetValues = 50

func typedLogFilter(q observe.LogQuery) string {
	var parts []string

	if len(q.Agents) > 0 {
		parts = append(parts, inFilter(spec.AttrAgent, q.Agents))
	}

	// A container is a service (its own entity) or a job (the run's entity
	// with the job's name): either one matches.
	switch {
	case len(q.Jobs) > 0:
		entities, jobs := inFilter(spec.AttrEntity, q.Entities), inFilter(spec.AttrJob, q.Jobs)
		parts = append(parts, fmt.Sprintf("(%s OR %s)", entities, jobs))
	case len(q.Entities) > 0:
		parts = append(parts, inFilter(spec.AttrEntity, q.Entities))
	}

	if len(q.Streams) > 0 {
		parts = append(parts, inFilter("stream", q.Streams))
	}

	return strings.Join(parts, " AND ")
}

func inFilter(field string, values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = strconv.Quote(v)
	}

	return fmt.Sprintf("%q:in(%s)", field, strings.Join(quoted, ","))
}

func logPhaseFilter(windows []observe.Window) string {
	if len(windows) == 0 {
		return ""
	}

	parts := make([]string, 0, len(windows))
	for _, w := range windows {
		part := "_time:>" + w.Start.Add(-time.Nanosecond).UTC().Format(time.RFC3339Nano)
		if !w.End.IsZero() {
			part += " AND _time:<" + w.End.UTC().Format(time.RFC3339Nano)
		}

		parts = append(parts, "("+part+")")
	}

	return "(" + strings.Join(parts, " OR ") + ")"
}

func (l *Logs) Query(ctx context.Context, q observe.LogQuery) (observe.LogPage, error) {
	direction := q.Direction
	if direction == "" {
		direction = "older"
	}
	if direction != "older" && direction != "newer" {
		return observe.LogPage{}, errs.Invalid("invalid log direction").Because("invalid_log_direction")
	}

	filter := typedLogFilter(q)
	predicates := slices.DeleteFunc([]string{filter, logPhaseFilter(q.PhaseWindows)}, func(s string) bool {
		return s == ""
	})
	req := &managementv1.LogsRequest{
		Ref: "run/" + q.Scope.Run, Query: strings.Join(predicates, " AND "), Text: q.Text, Severities: q.Levels,
		SinceUnixNano: q.Start.UnixNano(), UntilUnixNano: q.End.UnixNano(), Order: "desc",
	}
	if direction == "newer" {
		req.Order = "asc"
	}

	phases := slices.Sorted(slices.Values(q.Phases))
	identity := fmt.Sprintf("%q:%q:%q:%q", filter, req.GetText(), req.GetSeverities(), phases)

	cursor := logCursor{
		Start: req.GetSinceUnixNano(), End: req.GetUntilUnixNano(),
		Direction: direction, Scope: q.Scope, Filter: identity,
	}
	if q.Cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(q.Cursor)
		if err != nil || json.Unmarshal(b, &cursor) != nil || cursor.Direction != direction ||
			cursor.Scope != q.Scope || cursor.Filter != identity || cursor.Skip < 0 || cursor.Skip > 10000 {
			return observe.LogPage{}, errs.Invalid("invalid log cursor for this selection").Because("invalid_log_cursor_for_this_selection")
		}
		req.PageToken, req.SinceUnixNano = cursor.Token, cursor.Start
		if direction == "older" {
			req.UntilUnixNano = cursor.End
		}
	}
	limit := q.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	// A line's seq as the cursor: the page starts from that line itself
	// and carries the cursor the other way, which starts next to it.
	var back logCursor
	known := map[int64][]observe.LogLine{}
	if !q.Anchor.IsZero() {
		if q.Cursor != "" {
			return observe.LogPage{}, errs.Invalid("a log cursor is either a page cursor or a line seq").Because("log_cursor_ambiguous")
		}
		var err error
		if cursor, back, err = l.anchor(ctx, q, req, cursor, known); err != nil {
			return observe.LogPage{}, err
		}
		req.SinceUnixNano = cursor.Start
		if direction == "older" {
			req.UntilUnixNano = cursor.End
		}
	}
	req.Limit = int32(min(cursor.Skip+limit, 10000)) //nolint:gosec // bounded above
	page, next, err := l.read(ctx, q.Scope, req)
	if err != nil {
		return observe.LogPage{}, err
	}
	if cursor.Skip == len(page.Lines) && next != "" {
		cursor.Token, cursor.Skip = next, 0
		req.PageToken, req.Limit = next, int32(limit)
		page, next, err = l.read(ctx, q.Scope, req)
		if err != nil {
			return observe.LogPage{}, err
		}
	}
	read := len(page.Lines)
	page.Lines = page.Lines[min(cursor.Skip, read):]
	// The page starts where a cursor or a seq left off, and ends where more
	// records follow: only those edges can split a microsecond.
	continued := q.Cursor != "" || !q.Anchor.IsZero()
	if err := l.assignSeqs(ctx, q, req, page.Lines, direction == "newer", continued, next != "", known); err != nil {
		return observe.LogPage{}, err
	}
	if next != "" {
		cursor.Token, cursor.Skip = next, 0
	} else {
		cursor.Skip = read
	}
	if direction == "newer" {
		page.Newer = encodeLogCursor(cursor)
		slices.Reverse(page.Lines)
		if !q.Anchor.IsZero() {
			page.Older = encodeLogCursor(back)
		}
	} else {
		if next != "" {
			page.Older = encodeLogCursor(cursor)
		}
		if !q.Anchor.IsZero() {
			page.Newer = encodeLogCursor(back)
		}
	}
	return page, nil
}

// anchor turns a line's seq into the page's own cursor and the cursor the
// other way. It reads the lines of the seq's microsecond under the
// selection, in the store's order (time, stream, body), and finds the line
// by its digest: i is its index among the lines of its exact time, n their
// count. An older page skips the n-1-i lines after it (desc), the newer
// cursor from it the i+1 lines up to it (asc); a newer page skips i and
// the older cursor from it n-i. Our own skip over a bounded window — no
// Graphene token is forged. A line the selection does not hold anchors the
// edge of its microsecond: the page stays near it, with no line twice.
func (l *Logs) anchor(ctx context.Context, q observe.LogQuery, req *managementv1.LogsRequest, base logCursor, known map[int64][]observe.LogLine) (page, back logCursor, err error) {
	at, next := q.Anchor.At.UnixNano(), q.Anchor.Next().UnixNano()
	group, err := l.micro(ctx, q.Scope, req, observe.Micro(q.Anchor.At))
	if err != nil {
		return logCursor{}, logCursor{}, err
	}
	known[observe.Micro(q.Anchor.At)] = group
	t, i, n := int64(0), 0, 0
	for k, bucket := range observe.SeqBuckets(group) {
		if bucket != q.Anchor.Bucket {
			continue
		}
		t = group[k].Time.UnixNano()
		for _, other := range group[:k] {
			if other.Time.UnixNano() == t {
				i++
			}
		}
		for _, other := range group {
			if other.Time.UnixNano() == t {
				n++
			}
		}
		break
	}
	older, newer := base, base
	older.Direction, newer.Direction = "older", "newer"
	older.Token, newer.Token = "", ""
	if n == 0 {
		// Not in the selection: both cursors meet at one edge of the
		// microsecond (its end for an older page, its start for a newer
		// one), so the whole microsecond lands on the page, once.
		older.End, older.Skip = next, 0
		newer.Start, newer.Skip = next-1, 0
		if q.Direction == "newer" {
			older.End, newer.Start = at, at-1
		}
	} else {
		older.End, newer.Start = t+1, t-1
		older.Skip, newer.Skip = n-1-i, i+1
		if q.Direction == "newer" {
			older.Skip, newer.Skip = n-i, i
		}
	}
	older.Start = base.Start
	if q.Direction == "newer" {
		return newer, older, nil
	}
	return older, newer, nil
}

// micro reads one microsecond of the selection whole, in the store's
// order. The run's window does not bound it: a seq is the line's place in
// the store, whichever window the page was read under.
func (l *Logs) micro(ctx context.Context, scope observe.Scope, req *managementv1.LogsRequest, us int64) ([]observe.LogLine, error) {
	// Graphene's bounds are exclusive on both ends.
	probe := &managementv1.LogsRequest{Ref: req.Ref, Query: req.Query, Text: req.Text, Severities: req.Severities, SinceUnixNano: us*1000 - 1, UntilUnixNano: (us + 1) * 1000, Order: "asc", Limit: 10000}
	page, _, err := l.read(ctx, scope, probe)
	return page.Lines, err
}

// assignSeqs sets the seqs of a page in the store's order (asc) or
// reversed. A microsecond at an edge the page may split (near: where it
// continues a cursor; far: where more records follow) is read whole, so a
// line's seq does not depend on the page. known holds microseconds already
// read whole.
func (l *Logs) assignSeqs(ctx context.Context, q observe.LogQuery, req *managementv1.LogsRequest, lines []observe.LogLine, asc, near, far bool, known map[int64][]observe.LogLine) error {
	if len(lines) == 0 {
		return nil
	}
	var edges []int64
	for _, e := range []struct {
		split bool
		line  observe.LogLine
	}{{near, lines[0]}, {far, lines[len(lines)-1]}} {
		us := observe.Micro(e.line.Time)
		if _, ok := known[us]; e.split && !ok && !slices.Contains(edges, us) {
			edges = append(edges, us)
		}
	}
	groups := make([][]observe.LogLine, len(edges))
	failures := make([]error, len(edges))
	var wg sync.WaitGroup
	for i, us := range edges {
		wg.Go(func() { groups[i], failures[i] = l.micro(ctx, q.Scope, req, us) })
	}
	wg.Wait()
	for i, us := range edges {
		if failures[i] != nil {
			return failures[i]
		}
		known[us] = groups[i]
	}
	observe.AssignSeqs(q.Origin, lines, asc, known)
	return nil
}

func (l *Logs) read(ctx context.Context, scope observe.Scope, req *managementv1.LogsRequest) (observe.LogPage, string, error) {
	records, err := l.from.Logs(ctx, scope, req)
	if err != nil {
		return observe.LogPage{}, "", err
	}

	page := observe.LogPage{Lines: make([]observe.LogLine, 0, len(records.Records)), Truncated: records.End.GetTruncated()}

	for _, record := range records.Records {
		fields := record.GetAttributes()
		page.Lines = append(page.Lines, observe.LogLine{
			Time: time.Unix(0, record.GetTimeUnixNano()).UTC(), Message: record.GetBody(),
			Level: logLevel(record.GetSeverity()), Stream: fields["stream"], Fields: fields,
		})
	}

	return page, records.End.GetNextPageToken(), nil
}

func (l *Logs) Raw(ctx context.Context, scope observe.Scope, query string, start, end time.Time, limit int) (observe.LogPage, error) {
	page, _, err := l.read(ctx, scope, &managementv1.LogsRequest{Ref: "run/" + scope.Run, Query: query, SinceUnixNano: start.UnixNano(), UntilUnixNano: end.UnixNano(), Limit: int32(limit), Order: "desc"}) //nolint:gosec // service bounds limit
	return page, err
}

func (l *Logs) Facets(ctx context.Context, scope observe.Scope, start, end time.Time) ([]run.Facet, error) {
	res, err := l.from.LogFacets(ctx, scope, &managementv1.LogFacetsRequest{
		Selection: &managementv1.LogsRequest{Ref: "run/" + scope.Run, SinceUnixNano: start.UnixNano(), UntilUnixNano: end.UnixNano()},
		Fields:    []string{spec.AttrAgent, spec.AttrEntity, spec.AttrJob, "stream", "severity_text"}, Limit: logFacetValues,
	})
	if err != nil {
		return nil, err
	}
	out := []run.Facet{}

	for _, counted := range res.GetFacets() {
		field := counted.GetField()
		if field == "severity_text" || field == "severity" {
			field = "level"
		}
		facet := run.Facet{Field: field, Values: []run.FacetValue{}}

		for _, hit := range counted.GetValues() {
			value := hit.GetValue()
			if field == "level" {
				if value = logLevel(value); value == "" {
					continue
				}
			}
			index := slices.IndexFunc(facet.Values, func(x run.FacetValue) bool { return x.Value == value })
			if index >= 0 {
				facet.Values[index].Count += int(hit.GetHits())
			} else {
				facet.Values = append(facet.Values, run.FacetValue{Value: value, Count: int(hit.GetHits())})
			}
		}
		out = append(out, facet)
	}
	return out, nil
}

// logLevel is a record's level as the API names it (observe.LogLevels);
// none for OTLP's UNSPECIFIED or a severity that names no level.
func logLevel(severity string) string { return observe.LogLevel(severity) }

func (m *Metrics) Raw(ctx context.Context, scope observe.Scope, query string, start, end time.Time, step time.Duration) (json.RawMessage, error) {
	seconds := math.Ceil(step.Seconds())
	if seconds < 0 || seconds > math.MaxInt32 {
		return nil, errs.Invalid("invalid metric step").Because("invalid_metric_step")
	}

	return m.from.Metrics(ctx, scope, &managementv1.MetricsRequest{
		Ref: "run/" + scope.Run, Query: query,
		StartUnixNano: start.UnixNano(), EndUnixNano: end.UnixNano(), StepSeconds: int32(seconds),
	})
}

// Series lists the run's series from the index. A list cut short is refused:
// a reader would take the missing names for metrics nobody collects.
func (m *Metrics) Series(ctx context.Context, scope observe.Scope, query *observe.IndexQuery,
) ([]observe.SeriesGroup, error) {
	res, err := m.from.MetricSeries(ctx, scope, &managementv1.MetricSeriesRequest{
		Ref: "run/" + scope.Run, StartUnixNano: query.Start.UnixNano(), EndUnixNano: query.End.UnixNano(),
		By: query.By, Labels: query.Labels, Limit: telemetry.MaxSeriesLimit,
	})
	if err != nil {
		return nil, err
	}

	if res.GetTruncated() {
		return nil, errs.New(errs.CodeUnavailable, "the run has more metric series than one list takes").
			Because("telemetry_unavailable")
	}

	out := make([]observe.SeriesGroup, 0, len(res.GetGroups()))

	for _, group := range res.GetGroups() {
		labels := make(map[string]string, len(query.By))
		for i, value := range group.GetValues() {
			labels[query.By[i]] = value
		}

		out = append(out, observe.SeriesGroup{Labels: labels, Series: int(group.GetSeries())})
	}

	return out, nil
}

func telemetryError(err error) error {
	switch connect.CodeOf(err) { //nolint:exhaustive // remaining codes are upstream failures
	case connect.CodeInvalidArgument:
		return errs.Wrap(errs.CodeInvalid, "Graphene telemetry query", err)
	case connect.CodeNotFound:
		return errs.NotFound("Graphene telemetry run")
	case connect.CodePermissionDenied, connect.CodeUnauthenticated:
		return errs.Wrap(errs.CodeForbidden, "Graphene telemetry access", err)
	default:
		return errs.Wrap(errs.CodeUnavailable, "Graphene telemetry", err).Because("telemetry_unavailable")
	}
}

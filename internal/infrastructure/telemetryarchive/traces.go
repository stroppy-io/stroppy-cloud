package telemetryarchive

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const (
	pathInsertSpans = "/insert/opentelemetry/v1/traces"

	contentTypeProto = "application/x-protobuf"
)

// spansOf selects the run's spans: the platform names the run on the span or
// on the process that made it.
func spansOf(run *archive.Run) string {
	either := func(name, value string) string {
		return fmt.Sprintf("(%q:=%q OR %q:=%q)", prefixResource+name, value, prefixSpan+name, value)
	}

	return either(spec.ScopeNamespace, run.Namespace) +
		" AND (" + either(spec.ScopeRun, run.Graphene) + " OR " + either(spec.AttrEntity, runRef(run)) + ")"
}

// spanCount is what a copy of the spans kept and left out.
type spanCount struct{ kept, dropped int64 }

// copyTraces copies the run's spans, the oldest first, up to the bound
// of one run.
func (s *Stores) copyTraces(ctx context.Context, run *archive.Run) (spanCount, error) {
	var (
		count spanCount
		size  int64
		held  int
		batch []*tracepb.ResourceSpans
	)

	flush := func() error {
		spans := batch
		batch, held = nil, 0

		return s.insertSpans(ctx, spans)
	}

	for _, part := range windowsOf(run, rowChunk) {
		if size >= s.cfg.RunTraceBytes {
			left, err := s.countSpans(ctx, run, part)
			if err != nil {
				return spanCount{}, err
			}

			count.dropped += left

			continue
		}

		query := spansOf(run) + " AND " + between(part.start, part.end)

		err := s.selectRows(ctx, s.cfg.Shared.TracesURL, query, func(body io.Reader) error {
			return eachLine(body, func(line []byte) error {
				if size >= s.cfg.RunTraceBytes {
					count.dropped++

					return nil
				}

				span, err := spanOf(line)
				if err != nil {
					return err
				}

				batch = append(batch, span)
				count.kept++
				size += int64(len(line))

				if held += len(line); held >= flushBytes {
					return flush()
				}

				return nil
			})
		})
		if err != nil {
			return spanCount{}, err
		}
	}

	return count, flush()
}

// countSpans is how many spans a window holds.
func (s *Stores) countSpans(ctx context.Context, run *archive.Run, part window) (int64, error) {
	var answer struct {
		Count string `json:"spans"`
	}

	query := spansOf(run) + " AND " + between(part.start, part.end) + " | stats count() as spans"

	if err := s.selectRows(ctx, s.cfg.Shared.TracesURL, query, func(body io.Reader) error {
		return json.NewDecoder(body).Decode(&answer)
	}); err != nil {
		return 0, err
	}

	count, err := strconv.ParseInt(answer.Count, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: a count of spans: %w", ErrStore, err)
	}

	return count, nil
}

func (s *Stores) insertSpans(ctx context.Context, spans []*tracepb.ResourceSpans) error {
	if len(spans) == 0 {
		return nil
	}

	payload, err := proto.Marshal(&coltrace.ExportTraceServiceRequest{ResourceSpans: spans})
	if err != nil {
		return fmt.Errorf("encode spans: %w", err)
	}

	return s.send(ctx, http.MethodPost, s.cfg.Archive.TracesURL+pathInsertSpans, contentTypeProto,
		bytes.NewReader(payload), discard)
}

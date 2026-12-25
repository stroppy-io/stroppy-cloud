package telemetryarchive

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const (
	pathExport = "/api/v1/export/native"
	pathImport = "/api/v1/import/native"
	pathDrop   = "/api/v1/admin/tsdb/delete_series"

	contentTypeBinary = "application/octet-stream"
	// exportHeader is the size of a native export without a single block:
	// the time range alone, two eight-byte numbers.
	exportHeader = 16
)

// seriesOf selects the run's series: its own and those about it, in both
// spellings of the labels the store holds (OTLP keeps the dots, stroppy's
// native series use underscores).
func seriesOf(run *archive.Run) []string {
	selector := func(namespace, label, value string) string {
		return fmt.Sprintf("{%q=%q,%q=%q}", namespace, run.Namespace, label, value)
	}

	return []string{
		selector(spec.ScopeNamespace, spec.ScopeRun, run.Graphene),
		selector(spec.ScopeNamespace, spec.AttrEntity, runRef(run)),
		selector(spec.LabelNativeNamespace, spec.LabelNativeRun, run.Graphene),
	}
}

// copyMetrics pipes the store's native blocks from one store into the other
// and answers how many bytes of blocks went over.
func (s *Stores) copyMetrics(ctx context.Context, run *archive.Run) (int64, error) {
	var copied int64

	for _, part := range windowsOf(run, blockChunk) {
		// The store's bounds are both inclusive.
		form := url.Values{
			"match[]": seriesOf(run),
			"start":   {seconds(part.start)},
			"end":     {seconds(part.end.Add(-time.Millisecond))},
		}

		err := s.post(ctx, s.cfg.Shared.MetricsURL, pathExport, form, func(blocks io.Reader) error {
			size, err := s.importBlocks(ctx, blocks)
			copied += size

			return err
		})
		if err != nil {
			return 0, err
		}
	}

	return copied, nil
}

// importBlocks hands an export on, unless it holds no blocks at all.
func (s *Stores) importBlocks(ctx context.Context, blocks io.Reader) (int64, error) {
	source := bufio.NewReader(blocks)

	head, err := source.Peek(exportHeader + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, fmt.Errorf("read the export: %w", err)
	}

	if len(head) <= exportHeader {
		return 0, nil
	}

	counted := &counter{from: source}
	if err := s.send(
		ctx, http.MethodPost, s.cfg.Archive.MetricsURL+pathImport, contentTypeBinary, counted, discard,
	); err != nil {
		return 0, err
	}

	return counted.size - exportHeader, nil
}

func (s *Stores) removeMetrics(ctx context.Context, run *archive.Run) error {
	return s.post(ctx, s.cfg.Archive.MetricsURL, pathDrop, url.Values{"match[]": seriesOf(run)}, discard)
}

// seconds is a moment as the store reads it, with its milliseconds.
func seconds(at time.Time) string {
	const digits = 3

	return strconv.FormatFloat(float64(at.UnixMilli())/float64(time.Second/time.Millisecond), 'f', digits, 64)
}

// counter counts what is read through it.
type counter struct {
	from io.Reader
	size int64
}

func (c *counter) Read(into []byte) (int, error) {
	size, err := c.from.Read(into)
	c.size += int64(size)

	switch {
	case errors.Is(err, io.EOF):
		return size, io.EOF
	case err != nil:
		return size, fmt.Errorf("read the export: %w", err)
	default:
		return size, nil
	}
}

// Package telemetryarchive copies a run's telemetry from the installation's
// shared Victoria stores into three of their own that never expire, and
// takes it out again when the run is deleted.
//
// Everything goes through the stores' public HTTP: metrics in their native
// blocks, log lines as JSON lines in the streams they came from, spans as
// OTLP. A copy is read piece by piece, so neither side ever holds a long run
// whole.
package telemetryarchive

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Endpoints are the base URLs of one set of stores.
type Endpoints struct {
	MetricsURL string
	LogsURL    string
	TracesURL  string
}

// Bytes is an amount per store.
type Bytes struct {
	Metrics int64
	Logs    int64
	Traces  int64
}

// Config is the archive's wiring.
type Config struct {
	Shared  Endpoints
	Archive Endpoints
	// Limits is the disk each archive store may use.
	Limits Bytes
	// RunTraceBytes bounds the spans kept of one run, counted as the
	// stores' JSON; the oldest spans win. Metrics and logs have no bound.
	RunTraceBytes int64
	// RequestTimeout bounds one request.
	RequestTimeout time.Duration
	// DeletePoll is how often a running deletion is asked about.
	DeletePoll time.Duration
}

// Stores is the archive over HTTP.
type Stores struct {
	cfg  Config
	http *http.Client
}

var _ archive.Stores = (*Stores)(nil)

var (
	// ErrStore is a store that refused a request or answered nonsense.
	ErrStore = errors.New("victoria")
	// ErrNothing is a run without any telemetry in the shared stores. A
	// finished run always has some, so the address is wrong or the data has
	// expired; an empty copy must not replace what a reader still sees.
	ErrNothing = errors.New("the shared stores hold no telemetry of the run")
)

const (
	// blockChunk is how much of a run one request for metrics carries.
	blockChunk = time.Hour
	// rowChunk is the same for log lines and spans. Their stores cut an
	// answer after 30 seconds (-search.maxQueryDuration) and a database can
	// log tens of thousands of lines a minute, so a request asks for little.
	rowChunk = time.Minute
	// maxRow bounds one JSON line: VictoriaLogs stores rows up to 2 MiB.
	maxRow = 8 << 20
	// flushBytes is the size of one write into the archive.
	flushBytes = 4 << 20
	// refusalBytes is how much of a refusal is quoted.
	refusalBytes = 512

	contentTypeForm = "application/x-www-form-urlencoded"

	pathLogsQL       = "/select/logsql/query"
	pathDelete       = "/delete/run_task"
	pathDeleteActive = "/delete/active_tasks"
)

// New builds the stores.
func New(cfg *Config) *Stores {
	return &Stores{cfg: *cfg, http: &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)}}
}

// Copy copies the three signals of a run.
func (s *Stores) Copy(ctx context.Context, run *archive.Run) (archive.Copied, error) {
	series, err := s.copyMetrics(ctx, run)
	if err != nil {
		return archive.Copied{}, fmt.Errorf("metrics: %w", err)
	}

	lines, err := s.copyLogs(ctx, run)
	if err != nil {
		return archive.Copied{}, fmt.Errorf("logs: %w", err)
	}

	spans, err := s.copyTraces(ctx, run)
	if err != nil {
		return archive.Copied{}, fmt.Errorf("traces: %w", err)
	}

	if series == 0 && lines == 0 && spans.kept == 0 {
		return archive.Copied{}, ErrNothing
	}

	return archive.Copied{SpansDropped: spans.dropped}, nil
}

// Remove takes the three signals of a run out of the archive.
func (s *Stores) Remove(ctx context.Context, run *archive.Run) error {
	if err := s.removeMetrics(ctx, run); err != nil {
		return fmt.Errorf("metrics: %w", err)
	}

	if err := s.removeRows(ctx, s.cfg.Archive.LogsURL, logsOf(run)+" AND "+between(run.Start, run.End)); err != nil {
		return fmt.Errorf("logs: %w", err)
	}

	if err := s.removeRows(ctx, s.cfg.Archive.TracesURL, spansOf(run)+" AND "+between(run.Start, run.End)); err != nil {
		return fmt.Errorf("traces: %w", err)
	}

	return nil
}

// Fill is the disk each archive store uses of its share.
func (s *Stores) Fill(ctx context.Context) ([]archive.Fill, error) {
	out := make([]archive.Fill, 0, len(archive.Signals()))

	for _, store := range []struct {
		signal    archive.Signal
		base      string
		gauge     string
		allowance int64
	}{
		{archive.SignalMetrics, s.cfg.Archive.MetricsURL, "vm_data_size_bytes", s.cfg.Limits.Metrics},
		{archive.SignalLogs, s.cfg.Archive.LogsURL, "vl_data_size_bytes", s.cfg.Limits.Logs},
		{archive.SignalTraces, s.cfg.Archive.TracesURL, "vt_data_size_bytes", s.cfg.Limits.Traces},
	} {
		used, err := s.gauge(ctx, store.base, store.gauge)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", store.signal, err)
		}

		out = append(out, archive.Fill{Signal: store.signal, Used: used, Limit: store.allowance})
	}

	return out, nil
}

// gauge sums a gauge of the store's own metrics page over its labels.
func (s *Stores) gauge(ctx context.Context, base, name string) (int64, error) {
	var (
		sum   float64
		found bool
	)

	err := s.get(ctx, base, "/metrics", func(body io.Reader) error {
		return eachLine(body, func(line []byte) error {
			rest, ok := strings.CutPrefix(string(line), name)
			if !ok || rest == "" || (rest[0] != '{' && rest[0] != ' ') {
				return nil
			}

			value, err := strconv.ParseFloat(rest[strings.LastIndexByte(rest, ' ')+1:], 64)
			if err != nil {
				return fmt.Errorf("%w: gauge %s: %w", ErrStore, name, err)
			}

			sum, found = sum+value, true

			return nil
		})
	})
	if err != nil {
		return 0, err
	}

	if !found {
		return 0, fmt.Errorf("%w: no gauge %s", ErrStore, name)
	}

	return int64(sum), nil
}

// window is one piece of a run: start included, end not.
type window struct{ start, end time.Time }

func windowsOf(run *archive.Run, chunk time.Duration) []window {
	var out []window

	for start := run.Start; start.Before(run.End); start = start.Add(chunk) {
		end := start.Add(chunk)
		if end.After(run.End) {
			end = run.End
		}

		out = append(out, window{start: start, end: end})
	}

	return out
}

// between is the LogsQL filter of a window.
func between(start, end time.Time) string {
	return fmt.Sprintf("_time:[%s, %s)", start.UTC().Format(time.RFC3339Nano), end.UTC().Format(time.RFC3339Nano))
}

// runRef is how the platform's own records name the run they are about.
func runRef(run *archive.Run) string { return "run/" + run.Graphene }

// logsOf selects the run's log lines: its own, and those about it.
func logsOf(run *archive.Run) string {
	return fmt.Sprintf("%q:=%q AND (%q:=%q OR %q:=%q)",
		spec.ScopeNamespace, run.Namespace, spec.ScopeRun, run.Graphene, spec.AttrEntity, runRef(run))
}

// removeRows deletes the rows a LogsQL filter selects and waits until the
// store has done it: a copy started before that would lose fresh rows.
func (s *Stores) removeRows(ctx context.Context, base, filter string) error {
	var task struct {
		ID string `json:"task_id"`
	}

	if err := s.post(ctx, base, pathDelete, url.Values{"filter": {filter}}, func(body io.Reader) error {
		return json.NewDecoder(body).Decode(&task)
	}); err != nil {
		return err
	}

	if task.ID == "" {
		return fmt.Errorf("%w: a deletion without a task id", ErrStore)
	}

	poll := time.NewTicker(s.cfg.DeletePoll)
	defer poll.Stop()

	for {
		var active []struct {
			ID string `json:"task_id"`
		}

		if err := s.get(ctx, base, pathDeleteActive, func(body io.Reader) error {
			return json.NewDecoder(body).Decode(&active)
		}); err != nil {
			return err
		}

		running := false
		for _, other := range active {
			running = running || other.ID == task.ID
		}

		if !running {
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for a deletion: %w", ctx.Err())
		case <-poll.C:
		}
	}
}

// selectRows hands over the rows a LogsQL query answers, as JSON lines.
func (s *Stores) selectRows(ctx context.Context, base, query string, read func(io.Reader) error) error {
	return s.post(ctx, base, pathLogsQL, url.Values{"query": {query}}, read)
}

// post sends a form and hands the answer over.
func (s *Stores) post(ctx context.Context, base, path string, form url.Values, read func(io.Reader) error) error {
	return s.send(ctx, http.MethodPost, base+path, contentTypeForm, strings.NewReader(form.Encode()), read)
}

func (s *Stores) get(ctx context.Context, base, path string, read func(io.Reader) error) error {
	return s.send(ctx, http.MethodGet, base+path, "", nil, read)
}

func discard(body io.Reader) error {
	if _, err := io.Copy(io.Discard, body); err != nil {
		return fmt.Errorf("read the answer: %w", err)
	}

	return nil
}

// send makes one bounded request; a status other than 2xx is an error with
// the store's own words.
func (s *Stores) send(
	ctx context.Context, method, target, contentType string, payload io.Reader, read func(io.Reader) error,
) error {
	ctx, cancel := context.WithTimeout(ctx, s.cfg.RequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return fmt.Errorf("request: %w", err)
	}

	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	res, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrStore, err)
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode/100 != http.StatusOK/100 {
		said, err := io.ReadAll(io.LimitReader(res.Body, refusalBytes))
		if err != nil {
			return fmt.Errorf("%w: %s %s: %w", ErrStore, req.URL.Path, res.Status, err)
		}

		return fmt.Errorf("%w: %s %s: %s", ErrStore, req.URL.Path, res.Status, strings.TrimSpace(string(said)))
	}

	return read(res.Body)
}

// eachLine hands over every non-empty line of a stream.
func eachLine(body io.Reader, take func(line []byte) error) error {
	lines := bufio.NewScanner(body)
	lines.Buffer(nil, maxRow)

	for lines.Scan() {
		if len(lines.Bytes()) == 0 {
			continue
		}

		if err := take(lines.Bytes()); err != nil {
			return err
		}
	}

	if err := lines.Err(); err != nil {
		return fmt.Errorf("read lines: %w", err)
	}

	return nil
}

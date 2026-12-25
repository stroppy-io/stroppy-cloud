package application

import (
	"context"
	"errors"
	"time"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/graphene"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/telemetryarchive"
)

// ArchiveConfig is the telemetry archive (docs/archive.md): three Victoria
// stores of its own, without expiry. Nothing set: no run is archived, and
// every run is read from the shared stores while they still have it.
//
// The runs are copied out of the shared stores: the metrics at
// packs.run.metrics_url, the logs at packs.victoria_logs_url, the traces at
// shared_traces_url.
type ArchiveConfig struct {
	SharedTracesURL string `json:"shared_traces_url,omitempty" validate:"omitempty,url"`
	MetricsURL      string `json:"metrics_url,omitempty"       validate:"omitempty,url"`
	LogsURL         string `json:"logs_url,omitempty"          validate:"omitempty,url"`
	TracesURL       string `json:"traces_url,omitempty"        validate:"omitempty,url"`
	// The disk each store may use, GiB: the size of its volume.
	MetricsGB int64 `json:"metrics_gb" schemapb:"default=80;gte=1"`
	LogsGB    int64 `json:"logs_gb"    schemapb:"default=5;gte=1"`
	TracesGB  int64 `json:"traces_gb"  schemapb:"default=15;gte=1"`
	// WarnPercent and StopPercent of any store: the first shows a warning
	// to the platform administrators, at the second no new run is copied.
	WarnPercent int `json:"warn_percent" schemapb:"default=80;gte=1;lte=100"`
	StopPercent int `json:"stop_percent" schemapb:"default=90;gte=1;lte=100"`
	// RunTracesMB bounds the traces of one run, MiB. Metrics and logs are
	// never cut.
	RunTracesMB int64 `json:"run_traces_mb" schemapb:"default=100;gte=1"`
	// Interval is how often finished and deleted runs are looked for.
	Interval time.Duration `json:"interval" schemapb:"default=5m;gte=1s"`
	// RequestTimeout bounds one request: an hour of one run at most.
	RequestTimeout time.Duration `json:"request_timeout" schemapb:"default=10m;gte=1s"`
	// ReadTimeout bounds one read of an archived run.
	ReadTimeout time.Duration `json:"read_timeout" schemapb:"default=30s;gte=1s"`
	// DeletePoll is how often a running deletion is asked about.
	DeletePoll time.Duration `json:"delete_poll" schemapb:"default=2s;gte=1ms"`
}

var (
	errArchivePartial = errors.New("infra.archive needs all of shared_traces_url, metrics_url, logs_url and traces_url, " +
		"and the shared packs.run.metrics_url and packs.victoria_logs_url")
	errArchiveLimits = errors.New("infra.archive.warn_percent is above stop_percent")
)

// enabled tells whether the installation has an archive.
func (c *ArchiveConfig) enabled() bool {
	return c.SharedTracesURL != "" || c.MetricsURL != "" || c.LogsURL != "" || c.TracesURL != ""
}

// refusal is why the archive cannot work as configured: half an archive
// would mark runs as kept while a signal of theirs expires.
func (c *ArchiveConfig) refusal(packs *PacksConfig) error {
	if c.WarnPercent > c.StopPercent {
		return errArchiveLimits
	}

	if !c.enabled() {
		return nil
	}

	for _, url := range []string{
		c.SharedTracesURL, c.MetricsURL, c.LogsURL, c.TracesURL, packs.Run.MetricsURL, packs.VictoriaLogsURL,
	} {
		if url == "" {
			return errArchivePartial
		}
	}

	return nil
}

// newArchive builds the archive over its stores.
func newArchive(cfg *ArchiveConfig, packs *PacksConfig, repo archive.Repository) *archive.Service {
	const (
		mebibyte = 1 << 20
		gibibyte = 1 << 30
	)

	stores := telemetryarchive.New(&telemetryarchive.Config{
		Shared: telemetryarchive.Endpoints{
			MetricsURL: packs.Run.MetricsURL, LogsURL: packs.VictoriaLogsURL, TracesURL: cfg.SharedTracesURL,
		},
		Archive: telemetryarchive.Endpoints{
			MetricsURL: cfg.MetricsURL, LogsURL: cfg.LogsURL, TracesURL: cfg.TracesURL,
		},
		Limits: telemetryarchive.Bytes{
			Metrics: cfg.MetricsGB * gibibyte, Logs: cfg.LogsGB * gibibyte, Traces: cfg.TracesGB * gibibyte,
		},
		RunTraceBytes:  cfg.RunTracesMB * mebibyte,
		RequestTimeout: cfg.RequestTimeout, DeletePoll: cfg.DeletePoll,
	})

	return archive.New(repo, stores, archive.Limits{WarnPercent: cfg.WarnPercent, StopPercent: cfg.StopPercent}, time.Now)
}

// telemetrySource is where the runs' telemetry is read: archived runs from
// the archive, the others through Graphene.
func telemetrySource(
	cfg *ArchiveConfig, door *graphene.Door, archived telemetryarchive.Index,
) *telemetryarchive.Router {
	if !cfg.enabled() {
		archived = telemetryarchive.NoRuns{}
	}

	return telemetryarchive.NewRouter(archived, door, telemetryarchive.NewReader(telemetryarchive.Endpoints{
		MetricsURL: cfg.MetricsURL, LogsURL: cfg.LogsURL, TracesURL: cfg.TracesURL,
	}, cfg.ReadTimeout))
}

// keepTelemetry archives the runs that wait for it and removes deleted ones.
func (a *Application) keepTelemetry(ctx context.Context) {
	if err := a.services.Archive.Pass(ctx); err != nil && ctx.Err() == nil {
		a.log.Ctx().Warn(ctx, "telemetry archive pass failed", xlog.ErrorCause(err))
	}
}

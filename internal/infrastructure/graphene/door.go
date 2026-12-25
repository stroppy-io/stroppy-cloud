package graphene

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"connectrpc.com/connect"
	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
)

// Telemetry answers questions about one run's telemetry in the messages of
// Graphene's observe door. Every answer is of the scope's run and tenant
// only, whatever expression the request carries.
type Telemetry interface {
	// Logs is one page of records and how it ends.
	Logs(ctx context.Context, scope observe.Scope, req *managementv1.LogsRequest) (LogRecords, error)
	LogFacets(ctx context.Context, scope observe.Scope, req *managementv1.LogFacetsRequest,
	) (*managementv1.LogFacetsResponse, error)
	// Metrics is a PromQL range answer.
	Metrics(ctx context.Context, scope observe.Scope, req *managementv1.MetricsRequest) (json.RawMessage, error)
	// MetricSeries lists the run's series from the index.
	MetricSeries(ctx context.Context, scope observe.Scope, req *managementv1.MetricSeriesRequest,
	) (*managementv1.MetricSeriesResponse, error)
	// Traces is a Jaeger search answer.
	Traces(ctx context.Context, scope observe.Scope, req *managementv1.TraceRequest) (json.RawMessage, error)
}

// LogRecords is one page of a run's records.
type LogRecords struct {
	Records []*managementv1.LogRecord
	End     *managementv1.LogPage
}

// telemetryTimeout bounds one read.
const telemetryTimeout = 30 * time.Second

// Scoped refuses a scope that names no run: the read would be of every
// tenant's telemetry.
func Scoped(scope observe.Scope) error {
	if scope.Namespace == "" || scope.Run == "" {
		return errs.Invalid("telemetry requires a run scope").Because("telemetry_requires_a_run_scope")
	}

	return nil
}

// Door reads telemetry through the same authenticated Graphene door as run
// control. Graphene authorizes the read and scopes the expression.
type Door struct{ c *Client }

var _ Telemetry = (*Door)(nil)

// NewDoor builds the reader.
func NewDoor(c *Client) *Door { return &Door{c: c} }

// Logs reads one page.
func (d *Door) Logs(ctx context.Context, scope observe.Scope, req *managementv1.LogsRequest) (LogRecords, error) {
	if err := Scoped(scope); err != nil {
		return LogRecords{}, err
	}

	ctx, cancel := context.WithTimeout(WithNamespace(ctx, scope.Namespace), telemetryTimeout)
	defer cancel()

	stream, err := d.c.Observe.Logs(ctx, connect.NewRequest(req))
	if err != nil {
		return LogRecords{}, telemetryError(err)
	}
	defer stream.Close()

	page := LogRecords{End: &managementv1.LogPage{}}

	for stream.Receive() {
		chunk := stream.Msg()
		if record := chunk.GetRecord(); record != nil {
			page.Records = append(page.Records, record)
		}

		if end := chunk.GetPage(); end != nil {
			page.End = end
		}

		if chunk.GetDropped() > 0 {
			return LogRecords{}, errs.New(errs.CodeUnavailable, "Graphene dropped log records").
				Because("graphene_dropped_log_records")
		}
	}

	if err := stream.Err(); err != nil {
		return LogRecords{}, telemetryError(err)
	}

	return page, nil
}

// LogFacets counts the values of fields.
func (d *Door) LogFacets(ctx context.Context, scope observe.Scope, req *managementv1.LogFacetsRequest,
) (*managementv1.LogFacetsResponse, error) {
	if err := Scoped(scope); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(WithNamespace(ctx, scope.Namespace), telemetryTimeout)
	defer cancel()

	res, err := d.c.Observe.LogFacets(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, telemetryError(err)
	}

	return res.Msg, nil
}

// Metrics reads one range answer.
func (d *Door) Metrics(ctx context.Context, scope observe.Scope, req *managementv1.MetricsRequest,
) (json.RawMessage, error) {
	if err := Scoped(scope); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(WithNamespace(ctx, scope.Namespace), telemetryTimeout)
	defer cancel()

	stream, err := d.c.Observe.Metrics(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, telemetryError(err)
	}
	defer stream.Close()

	return snapshotOf(stream,
		errs.New(errs.CodeUnavailable, "Graphene dropped metric records").Because("graphene_dropped_metric_records"),
		errs.New(errs.CodeUnavailable, "Graphene returned no valid metric snapshot").Because("metrics_snapshot_invalid"))
}

// MetricSeries lists series from the index.
func (d *Door) MetricSeries(ctx context.Context, scope observe.Scope, req *managementv1.MetricSeriesRequest,
) (*managementv1.MetricSeriesResponse, error) {
	if err := Scoped(scope); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(WithNamespace(ctx, scope.Namespace), telemetryTimeout)
	defer cancel()

	res, err := d.c.Observe.MetricSeries(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, telemetryError(err)
	}

	return res.Msg, nil
}

// Traces reads one search answer.
func (d *Door) Traces(ctx context.Context, scope observe.Scope, req *managementv1.TraceRequest,
) (json.RawMessage, error) {
	if err := Scoped(scope); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(WithNamespace(ctx, scope.Namespace), telemetryTimeout)
	defer cancel()

	stream, err := d.c.Observe.Trace(ctx, connect.NewRequest(req))
	if err != nil {
		return nil, telemetryError(err)
	}
	defer stream.Close()

	return snapshotOf(stream,
		errs.New(errs.CodeUnavailable, "Graphene dropped trace records").Because("telemetry_unavailable"),
		errs.New(errs.CodeUnavailable, "Graphene returned no valid trace snapshot").Because("telemetry_unavailable"))
}

// snapshots is a stream whose answer is its last snapshot chunk.
type snapshots[M any] interface {
	Receive() bool
	Msg() *M
	Err() error
}

// snapshotChunk is a chunk of such a stream.
type snapshotChunk[M any] interface {
	*M
	GetSnapshot() []byte
	GetDropped() int64
}

func snapshotOf[M any, C snapshotChunk[M]](stream snapshots[M], dropped, invalid error) (json.RawMessage, error) {
	var snapshot json.RawMessage

	for stream.Receive() {
		chunk := C(stream.Msg())
		if part := chunk.GetSnapshot(); part != nil {
			snapshot = slices.Clone(part)
		}

		if chunk.GetDropped() > 0 {
			return nil, dropped
		}
	}

	if err := stream.Err(); err != nil {
		return nil, telemetryError(err)
	}

	if !json.Valid(snapshot) {
		return nil, invalid
	}

	return snapshot, nil
}

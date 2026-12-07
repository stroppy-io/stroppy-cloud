package graphene

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"slices"
	"strconv"
	"time"

	"connectrpc.com/connect"
	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
)

// Traces reads trace snapshots through Graphene's ObserveAPI.Trace: one
// history chunk of Jaeger JSON, scoped to the run by its ref and namespace.
type Traces struct{ c *Client }

func NewTraces(c *Client) *Traces { return &Traces{c: c} }

// traceCallTimeout bounds one trace read.
const traceCallTimeout = 30 * time.Second

var _ observe.Traces = (*Traces)(nil)

// Snapshot asks Graphene for the run's traces that start inside the window,
// at most limit traces of one service when a service is named.
func (t *Traces) Snapshot(ctx context.Context, scope observe.Scope, service string, start, end time.Time, limit int,
) (json.RawMessage, error) {
	if scope.Namespace == "" || scope.Run == "" {
		return nil, errs.Invalid("telemetry requires a run scope").Because("telemetry_requires_a_run_scope")
	}

	query := url.Values{
		"start": {strconv.FormatInt(start.UnixMicro(), 10)},
		"end":   {strconv.FormatInt(end.UnixMicro(), 10)},
		"limit": {strconv.Itoa(limit)},
	}
	if service != "" {
		query.Set("service", service)
	}

	if limit < 1 {
		limit = 1
	}

	if limit > math.MaxInt32 {
		limit = math.MaxInt32
	}

	ctx, cancel := context.WithTimeout(WithNamespace(ctx, scope.Namespace), traceCallTimeout)
	defer cancel()

	stream, err := t.c.Observe.Trace(ctx, connect.NewRequest(&managementv1.TraceRequest{
		Ref: "run/" + scope.Run, Query: query.Encode(), Limit: int32(limit),
	}))
	if err != nil {
		return nil, telemetryError(err)
	}
	defer stream.Close()

	var snapshot json.RawMessage

	for stream.Receive() {
		if s := stream.Msg().GetSnapshot(); s != nil {
			snapshot = slices.Clone(s)
		}

		if stream.Msg().GetDropped() > 0 {
			return nil, errs.New(errs.CodeUnavailable, "Graphene dropped trace records").Because("telemetry_unavailable")
		}
	}

	if err := stream.Err(); err != nil {
		return nil, telemetryError(err)
	}

	if !json.Valid(snapshot) {
		return nil, errs.New(errs.CodeUnavailable, "Graphene returned no valid trace snapshot").
			Because("telemetry_unavailable")
	}

	return snapshot, nil
}

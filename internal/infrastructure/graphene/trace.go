package graphene

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"strconv"
	"time"

	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
)

// Traces reads trace snapshots: Jaeger JSON scoped to the run.
type Traces struct{ from Telemetry }

// NewTraces builds the trace reader.
func NewTraces(from Telemetry) *Traces { return &Traces{from: from} }

var _ observe.Traces = (*Traces)(nil)

// Snapshot asks for the run's traces that start inside the window, at most
// limit traces of one service when a service is named.
func (t *Traces) Snapshot(ctx context.Context, scope observe.Scope, service string, start, end time.Time, limit int,
) (json.RawMessage, error) {
	query := url.Values{
		"start": {strconv.FormatInt(start.UnixMicro(), 10)},
		"end":   {strconv.FormatInt(end.UnixMicro(), 10)},
		"limit": {strconv.Itoa(limit)},
	}
	if service != "" {
		query.Set("service", service)
	}

	return t.from.Traces(ctx, scope, &managementv1.TraceRequest{
		Ref: "run/" + scope.Run, Query: query.Encode(), Limit: int32(min(max(limit, 1), math.MaxInt32)),
	})
}

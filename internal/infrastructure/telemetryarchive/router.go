package telemetryarchive

import (
	"context"
	"encoding/json"
	"fmt"

	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/graphene"
)

// Index knows which runs the archive holds whole.
type Index interface {
	Holds(ctx context.Context, namespace, graphene string) (bool, error)
}

// NoRuns is the index of an installation without an archive.
type NoRuns struct{}

// Holds is false for every run.
func (NoRuns) Holds(context.Context, string, string) (bool, error) { return false, nil }

// Router reads an archived run from the archive and any other from the
// shared stores.
type Router struct {
	index        Index
	shared, kept graphene.Telemetry
}

var _ graphene.Telemetry = (*Router)(nil)

// NewRouter builds the router.
func NewRouter(index Index, shared, kept graphene.Telemetry) *Router {
	return &Router{index: index, shared: shared, kept: kept}
}

// from hands the stores that answer for the scope's run to ask.
func (r *Router) from(ctx context.Context, scope observe.Scope, ask func(graphene.Telemetry) error) error {
	held, err := r.index.Holds(ctx, scope.Namespace, scope.Run)
	if err != nil {
		return fmt.Errorf("is the run archived: %w", err)
	}

	if held {
		return ask(r.kept)
	}

	return ask(r.shared)
}

// Logs reads one page of records.
func (r *Router) Logs(ctx context.Context, scope observe.Scope, req *managementv1.LogsRequest,
) (graphene.LogRecords, error) {
	var answer graphene.LogRecords

	err := r.from(ctx, scope, func(stores graphene.Telemetry) error {
		var err error

		answer, err = stores.Logs(ctx, scope, req)

		return err
	})

	return answer, err
}

// LogFacets counts the values of fields.
func (r *Router) LogFacets(ctx context.Context, scope observe.Scope, req *managementv1.LogFacetsRequest,
) (*managementv1.LogFacetsResponse, error) {
	var answer *managementv1.LogFacetsResponse

	err := r.from(ctx, scope, func(stores graphene.Telemetry) error {
		var err error

		answer, err = stores.LogFacets(ctx, scope, req)

		return err
	})

	return answer, err
}

// Metrics reads one range answer.
func (r *Router) Metrics(ctx context.Context, scope observe.Scope, req *managementv1.MetricsRequest,
) (json.RawMessage, error) {
	var answer json.RawMessage

	err := r.from(ctx, scope, func(stores graphene.Telemetry) error {
		var err error

		answer, err = stores.Metrics(ctx, scope, req)

		return err
	})

	return answer, err
}

// MetricSeries lists series from the index.
func (r *Router) MetricSeries(ctx context.Context, scope observe.Scope, req *managementv1.MetricSeriesRequest,
) (*managementv1.MetricSeriesResponse, error) {
	var answer *managementv1.MetricSeriesResponse

	err := r.from(ctx, scope, func(stores graphene.Telemetry) error {
		var err error

		answer, err = stores.MetricSeries(ctx, scope, req)

		return err
	})

	return answer, err
}

// Traces reads one search answer.
func (r *Router) Traces(ctx context.Context, scope observe.Scope, req *managementv1.TraceRequest,
) (json.RawMessage, error) {
	var answer json.RawMessage

	err := r.from(ctx, scope, func(stores graphene.Telemetry) error {
		var err error

		answer, err = stores.Traces(ctx, scope, req)

		return err
	})

	return answer, err
}

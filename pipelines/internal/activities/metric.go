package activities

import (
	"context"

	"github.com/stroppy-io/stroppy-cloud/pipelines/metric"
)

// NameMetricQuery is the wire name of MetricQuery.
const NameMetricQuery = "stroppy.metric.query"

// The instant query and its answer are the shared package's (pipelines/metric):
// the server reads a live step's progress with the same query.
type (
	MetricQueryRequest = metric.Request
	MetricQueryResult  = metric.Result
	Sample             = metric.Sample
)

// ErrVictoria is a query Victoria refused or could not answer.
var ErrVictoria = metric.ErrVictoria

// MetricQuery asks Victoria for the expression's instant values and keeps
// the series carrying every label; an error status is an error.
func MetricQuery(ctx context.Context, req MetricQueryRequest) (MetricQueryResult, error) {
	return metric.Query(ctx, req)
}

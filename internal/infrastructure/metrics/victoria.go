// Package metrics reads the metrics store the runs write to, with the query
// their measures use.
package metrics

import (
	"context"

	"github.com/stroppy-io/stroppy-cloud/pipelines/metric"
)

// Victoria is the store's instant values.
type Victoria struct{}

// NewVictoria reads Victoria.
func NewVictoria() Victoria {
	return Victoria{}
}

// Value is the expression's first value now and whether Victoria has one.
func (Victoria) Value(ctx context.Context, url, query string, labels map[string]string) (float64, bool) {
	return metric.Value(ctx, metric.Request{URL: url, Query: query, Labels: labels})
}

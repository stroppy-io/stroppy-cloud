package check

import (
	"fmt"
	"maps"
	"slices"

	"github.com/VictoriaMetrics/metricsql"
)

// ScopeMetricQuery adds mandatory equalities to every selector, including
// each branch of an OR selector. Aggregations may remove those labels from
// the result, so filtering only returned samples is not equivalent.
func ScopeMetricQuery(query string, labels map[string]string) (string, error) {
	expr, err := metricsql.Parse(query)
	if err != nil {
		return "", fmt.Errorf("parse scoped metric query: %w", err)
	}

	filters := make([]metricsql.LabelFilter, 0, len(labels))
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		filters = append(filters, metricsql.LabelFilter{Label: key, Value: labels[key]})
	}

	metricsql.VisitAll(expr, func(expr metricsql.Expr) {
		if selector, ok := expr.(*metricsql.MetricExpr); ok {
			if len(selector.LabelFilterss) == 0 {
				selector.LabelFilterss = [][]metricsql.LabelFilter{nil}
			}

			for i := range selector.LabelFilterss {
				selector.LabelFilterss[i] = append(selector.LabelFilterss[i], filters...)
			}
		}
	})

	return string(expr.AppendString(nil)), nil
}

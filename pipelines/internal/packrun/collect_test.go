package packrun

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAggregateQueriesUseClosedWindow(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ fn, query string }{
		{"avg", `avg_over_time((sum(m))[1500ms:1000ms])`},
		{"last", `last_over_time((sum(m))[1500ms:1000ms])`},
		{"p95", `quantile_over_time(0.95,(sum(m))[1500ms:1000ms])`},
		{"unknown", ""},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.query, aggregateQuery(tc.fn, "sum(m)", 1500*time.Millisecond))
		})
	}
}

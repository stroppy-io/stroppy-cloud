package packpages

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLastOfEachKeepsTheLastRunOfAStep(t *testing.T) {
	t.Parallel()

	at := func(s int64) time.Time { return time.Unix(s, 0).UTC() }
	recorded := []ResultRow{
		{Measure: "tps", Value: 100, Run: "vus8", RecordedAt: at(1)},
		{Measure: "latency", Value: 5, Labels: map[string]string{"tx": "new_order"}, Run: "vus8", RecordedAt: at(1)},
		{Measure: "tps", Value: 180, Run: "vus16", RecordedAt: at(2)},
		{Measure: "latency", Value: 7, Labels: map[string]string{"tx": "new_order"}, Run: "vus16", RecordedAt: at(2)},
		{Measure: "latency", Value: 3, Labels: map[string]string{"tx": "payment"}, Run: "vus16", RecordedAt: at(2)},
	}

	got := lastOfEach(recorded)
	require.Equal(t, []ResultRow{recorded[2], recorded[3], recorded[4]}, got)
}

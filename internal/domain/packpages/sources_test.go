package packpages

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

func TestMeasureFramesSplitRunsOfAStep(t *testing.T) {
	t.Parallel()

	at := time.Unix(1, 0).UTC()
	rows := []ResultRow{
		{Measure: "tps", Value: 100, Unit: "tx/s", Run: "vus8", RecordedAt: at},
		{Measure: "tps", Value: 180, Unit: "tx/s", Run: "vus16", RecordedAt: at},
		{Measure: "tps", Value: 50, Unit: "tx/s", RecordedAt: at},
	}

	cases := []struct {
		name   string
		filter map[string]string
		want   []any
	}{
		{"every run is its own frame", nil, []any{100.0, 180.0, 50.0}},
		{"a filter picks one run", map[string]string{"run": "vus16"}, []any{180.0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			frames, err := measureFrames(rows, abi.Source{Kind: abi.SrcMeasureValue, Measure: "tps", Labels: tc.filter})
			require.NoError(t, err)

			got := make([]any, 0, len(frames))
			for _, frame := range frames {
				got = append(got, frame.Fields[0].Values...)
			}

			require.Equal(t, tc.want, got)
		})
	}
}

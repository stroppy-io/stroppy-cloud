package observe

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestWindowUsesTheFullPrecisionOfTheObservedClose(t *testing.T) {
	t.Parallel()

	closedAt := time.Unix(1700000000, 123456789)
	stored := closedAt.Truncate(time.Microsecond)
	r := run.Run{
		CreatedAt:  closedAt.Add(-time.Minute),
		FinishedAt: &stored,
		State:      run.State{Close: &run.CloseState{At: closedAt}},
	}

	window, err := WindowOf(r, "", time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Equal(t, closedAt, window.End)

	explicitEnd := stored.Add(-time.Second)
	window, err = WindowOf(r, "", time.Time{}, explicitEnd)
	require.NoError(t, err)
	require.Equal(t, explicitEnd, window.End)
}

func TestWindowOfANamedStepWindow(t *testing.T) {
	t.Parallel()

	at := func(s int64) time.Time { return time.Unix(s, 0).UTC() }
	r := run.Run{CreatedAt: at(0), State: run.State{PackSteps: []spec.StepWindow{
		{Key: "measure", Name: "vus8", StartedAt: at(1), FinishedAt: at(2)},
		{Key: "measure", Name: "vus16", StartedAt: at(3), FinishedAt: at(4)},
	}}}

	cases := []struct {
		name, segment string
		start, end    time.Time
	}{
		{"a named window", "measure/vus8", at(1), at(2)},
		{"the last window of the step", "measure", at(3), at(4)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			window, err := WindowOf(r, tc.segment, time.Time{}, time.Time{})
			require.NoError(t, err)
			require.Equal(t, tc.start, window.Start)
			require.Equal(t, tc.end, window.End)
		})
	}

	_, err := WindowOf(r, "measure/vus32", time.Time{}, time.Time{})
	require.Error(t, err)
}

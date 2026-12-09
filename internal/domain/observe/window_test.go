package observe

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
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

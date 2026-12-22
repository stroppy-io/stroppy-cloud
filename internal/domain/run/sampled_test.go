package run

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

var errSource = errors.New("the source is down")

// A run is read once an interval however many ask, and a failure is asked
// again at once.
func TestSampledReadsOnceAnInterval(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)
	kept := newSampled[int](2*time.Second, func() time.Time { return now })
	id := uuid.New()
	reads := 0
	read := func() (int, error) {
		reads++

		return reads, nil
	}

	_, err := kept.of(id, func() (int, error) { return 0, errSource })
	require.ErrorIs(t, err, errSource)

	for _, step := range []struct {
		name string
		wait time.Duration
		want int
	}{
		{name: "first", want: 1},
		{name: "kept", wait: time.Second, want: 1},
		{name: "read again", wait: time.Second, want: 2},
	} {
		now = now.Add(step.wait)
		got, err := kept.of(id, read)
		require.NoError(t, err, step.name)
		require.Equal(t, step.want, got.value, step.name)
	}
}

func BenchmarkSampled(b *testing.B) {
	kept := newSampled[int](time.Hour, time.Now)
	id := uuid.New()

	for b.Loop() {
		if _, err := kept.of(id, func() (int, error) { return 1, nil }); err != nil {
			b.Fatal(err)
		}
	}
}

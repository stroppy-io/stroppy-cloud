package activities

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// reading is a /proc/stat that moves ninety idle jiffies and ten steal
// jiffies forward with every reading: ten percent of the time is steal.
type reading struct {
	calls atomic.Int32
	fail  error
}

func (r *reading) stat(context.Context) (CPUStat, error) {
	calls := r.calls.Add(1)

	return CPUStat{Idle: uint64(90 * calls), Steal: uint64(10 * calls)}, r.fail
}

// A stretch of the test is one activity: /proc/stat is read every interval
// for the span, and the answer is the steal between the readings.
func TestNoiseSample(t *testing.T) {
	t.Parallel()

	source := &reading{}
	beat := &beats{}

	got, err := noiseSample(t.Context(), NoiseSampleRequest{Interval: tick, Span: 3 * tick}, source.stat, beat.record)

	require.NoError(t, err)
	require.Len(t, got.Steals, 3, "one reading of the steal per interval of the span")

	for _, steal := range got.Steals {
		require.InDelta(t, 10, steal, 0.2)
	}

	require.Equal(t, int32(4), source.calls.Load(), "the first reading opens the stretch")
	require.Positive(t, beat.count.Load())
}

// The last reading comes at the end of a span that is not a whole number of
// intervals, and nothing is read past the span.
func TestNoiseSampleEndsAtTheSpan(t *testing.T) {
	t.Parallel()

	source := &reading{}
	start := time.Now()

	got, err := noiseSample(t.Context(), NoiseSampleRequest{Interval: 4 * tick, Span: 6 * tick}, source.stat, (&beats{}).record)

	require.NoError(t, err)
	require.Len(t, got.Steals, 2)
	require.Less(t, time.Since(start), 8*tick, "the stretch ends with its span, not with the next interval")
}

// A canceled stretch is canceled: its readings are not an answer.
func TestNoiseSampleStopsWhenCanceled(t *testing.T) {
	t.Parallel()

	source := &reading{}
	ctx, cancel := context.WithCancel(t.Context())

	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()

	_, err := noiseSample(ctx, NoiseSampleRequest{Interval: tick, Span: time.Hour}, source.stat, (&beats{}).record)

	require.ErrorIs(t, err, context.Canceled)
}

// A reading the machine refuses ends the stretch with its error.
func TestNoiseSampleRefusesAFailedReading(t *testing.T) {
	t.Parallel()

	refused := errors.New("no /proc/stat")
	source := &reading{fail: refused}

	_, err := noiseSample(t.Context(), NoiseSampleRequest{Interval: tick, Span: 2 * tick}, source.stat, (&beats{}).record)

	require.ErrorIs(t, err, refused)
}

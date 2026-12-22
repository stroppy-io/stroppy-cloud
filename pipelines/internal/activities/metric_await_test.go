package activities

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// tick is how often a tested wait asks its Victoria: short, and far from a
// timer's jitter.
const tick = 20 * time.Millisecond

// victoriaInTurn answers each instant query with the next value of values
// (the last one forever), and counts the asks.
func victoriaInTurn(values ...float64) (*httptest.Server, *atomic.Int32) {
	asks := &atomic.Int32{}

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		i := int(asks.Add(1)) - 1
		if i >= len(values) {
			i = len(values) - 1
		}

		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"status":"success","data":{"result":[{"metric":{"job":"x"},"value":[1,"%v"]}]}}`, values[i])
	})), asks
}

// beats is a heartbeat collector: what the activity reported and how often.
type beats struct {
	count atomic.Int32
	last  atomic.Pointer[MetricAwaitBeat]
}

func (b *beats) record(_ context.Context, details ...any) {
	b.count.Add(1)

	if beat, ok := details[0].(MetricAwaitBeat); ok {
		b.last.Store(&beat)
	}
}

func above(value float64) *float64 { return &value }

// A wait on a metric asks Victoria until the value breaks its bound; every
// ask is a heartbeat with the value.
func TestMetricAwaitEndsWhenTheValueBreaksTheBound(t *testing.T) {
	t.Parallel()

	server, asks := victoriaInTurn(0, 0, 0, 1)
	defer server.Close()

	beat := &beats{}
	got, err := metricAwait(t.Context(), MetricAwaitRequest{
		URL: server.URL, Query: `progress`, Above: above(0), Interval: tick,
	}, beat.record)

	require.NoError(t, err)
	require.Equal(t, MetricAwaitResult{Value: 1, Held: true}, got)
	require.Equal(t, int32(4), asks.Load(), "one ask per value until the bound is broken")
	require.Positive(t, beat.count.Load())

	last := beat.last.Load()
	require.NotNil(t, last)
	require.InDelta(t, 1.0, last.Value, 1e-9)
}

// The condition must hold for the hold: a value that falls back starts the
// hold again.
func TestMetricAwaitNeedsTheHold(t *testing.T) {
	t.Parallel()

	// The asks are counted: one late by an interval would end the hold early.
	const wide = 10 * tick

	server, asks := victoriaInTurn(2, 2, 0, 2, 2, 2)
	defer server.Close()

	got, err := metricAwait(t.Context(), MetricAwaitRequest{
		URL: server.URL, Query: `steal`, Above: above(1), Hold: 2 * wide, Interval: wide,
	}, (&beats{}).record)

	require.NoError(t, err)
	require.Equal(t, MetricAwaitResult{Value: 2, Held: true}, got)
	require.Equal(t, int32(6), asks.Load(), "two asks held, one reset the hold, two more ended it")
}

// A bound on the low side, and one that nobody breaks before the limit.
func TestMetricAwaitGivesUpAtTheLimit(t *testing.T) {
	t.Parallel()

	server, asks := victoriaInTurn(5, 5, 5)
	defer server.Close()

	got, err := metricAwait(t.Context(), MetricAwaitRequest{
		URL: server.URL, Query: `free`, Below: above(1), Interval: tick, Limit: 3 * tick,
	}, (&beats{}).record)

	require.NoError(t, err)
	require.Equal(t, MetricAwaitResult{Value: 5, Held: false}, got)
	require.LessOrEqual(t, asks.Load(), int32(4), "no ask past the limit")
}

// Victoria refusing an ask is no value: the wait goes on.
func TestMetricAwaitSurvivesVictoriaRefusing(t *testing.T) {
	t.Parallel()

	asks := &atomic.Int32{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asks.Add(1) <= 3 {
			w.WriteHeader(http.StatusInternalServerError)

			return
		}

		fmt.Fprint(w, `{"status":"success","data":{"result":[{"metric":{},"value":[1,"1"]}]}}`)
	}))
	defer server.Close()

	got, err := metricAwait(t.Context(), MetricAwaitRequest{
		URL: server.URL, Query: `up`, Above: above(0), Interval: tick,
	}, (&beats{}).record)

	require.NoError(t, err)
	require.Equal(t, MetricAwaitResult{Value: 1, Held: true}, got)
	require.Equal(t, int32(4), asks.Load())
}

// A canceled wait ends at once, as canceled.
func TestMetricAwaitStopsWhenCanceled(t *testing.T) {
	t.Parallel()

	server, _ := victoriaInTurn(0)
	defer server.Close()

	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	_, err := metricAwait(ctx, MetricAwaitRequest{
		URL: server.URL, Query: `never`, Above: above(0), Interval: tick,
	}, (&beats{}).record)

	require.ErrorIs(t, err, context.Canceled)
}

func TestMetricAwaitCondition(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		above, below  *float64
		value         float64
		wantCondition bool
	}{
		{name: "above", above: above(1), value: 2, wantCondition: true},
		{name: "at the bound is not above", above: above(1), value: 1},
		{name: "below", below: above(1), value: 0.5, wantCondition: true},
		{name: "at the bound is not below", below: above(1), value: 1},
		{name: "outside both", above: above(2), below: above(0), value: 1},
		{name: "inside both", above: above(0), below: above(1), value: 0.5, wantCondition: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := MetricAwaitRequest{Above: tc.above, Below: tc.below}
			require.Equal(t, tc.wantCondition, req.Holds(tc.value))
		})
	}
}

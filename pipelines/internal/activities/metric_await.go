package activities

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/sdk/activity"

	"github.com/stroppy-io/stroppy-cloud/pipelines/metric"
)

// NameMetricAwait is the wire name of MetricAwait.
const NameMetricAwait = "stroppy.metric.await"

// awaitInterval is how often a wait asks Victoria when the request names none.
const awaitInterval = 5 * time.Second

// MetricAwaitRequest is a wait on a metric's condition. Victoria is asked
// every Interval until the expression's value breaks a bound (above Above or
// below Below) and has done so for Hold; Limit bounds the whole wait (zero:
// until the activity is canceled). The waiting stays in this one activity:
// nothing reaches the run's history while the value is not there yet.
type MetricAwaitRequest struct {
	URL      string            `json:"url"`
	Query    string            `json:"query"`
	Labels   map[string]string `json:"labels,omitempty"`
	Above    *float64          `json:"above,omitempty"`
	Below    *float64          `json:"below,omitempty"`
	Hold     time.Duration     `json:"hold,omitzero"`
	Interval time.Duration     `json:"interval,omitzero"`
	Limit    time.Duration     `json:"limit,omitzero"`
}

// MetricAwaitResult is the last value the wait saw and whether the condition
// held (false: the limit passed first).
type MetricAwaitResult struct {
	Value float64 `json:"value"`
	Held  bool    `json:"held"`
}

// MetricAwaitBeat is what the wait tells the engine as it waits: the last
// value, and since when the condition holds.
type MetricAwaitBeat struct {
	Value float64   `json:"value"`
	Since time.Time `json:"since,omitzero"`
}

// Holds says whether the value breaks the request's bound: the condition
// of the wait holds on it.
func (r MetricAwaitRequest) Holds(value float64) bool {
	return (r.Above != nil && value > *r.Above) || (r.Below != nil && value < *r.Below)
}

// MetricAwait waits for a metric's condition, asking Victoria until it holds.
func MetricAwait(ctx context.Context, req MetricAwaitRequest) (MetricAwaitResult, error) {
	return metricAwait(ctx, req, activity.RecordHeartbeat)
}

// metricAwait is the wait with its heartbeat given (a test collects the beats).
func metricAwait(
	ctx context.Context, req MetricAwaitRequest, beat func(context.Context, ...any),
) (MetricAwaitResult, error) {
	interval := req.Interval
	if interval <= 0 {
		interval = awaitInterval
	}

	ask := metric.Request{URL: req.URL, Query: req.Query, Labels: req.Labels}
	start, since := time.Now(), time.Time{}

	for {
		value, found := metric.Value(ctx, ask)

		if found && req.Holds(value) {
			if since.IsZero() {
				since = time.Now()
			}
		} else {
			since = time.Time{}
		}

		if err := ctx.Err(); err != nil {
			return MetricAwaitResult{}, fmt.Errorf("metric wait: %w", err)
		}

		beat(ctx, MetricAwaitBeat{Value: value, Since: since})

		if !since.IsZero() && time.Since(since) >= req.Hold {
			return MetricAwaitResult{Value: value, Held: true}, nil
		}

		wait := interval

		if req.Limit > 0 {
			left := req.Limit - time.Since(start)
			if left <= 0 {
				return MetricAwaitResult{Value: value}, nil
			}

			wait = min(wait, left)
		}

		select {
		case <-ctx.Done():
			return MetricAwaitResult{}, fmt.Errorf("metric wait: %w", ctx.Err())
		case <-time.After(wait):
		}
	}
}

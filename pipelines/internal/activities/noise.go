package activities

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/sdk/activity"
)

// NameNoiseSample is the wire name of NoiseSample.
const NameNoiseSample = "stroppy.noise.sample"

// NoiseSampleRequest is one stretch of a machine's steal: /proc/stat is read
// every Interval for Span.
type NoiseSampleRequest struct {
	Interval time.Duration `json:"interval"`
	Span     time.Duration `json:"span"`
}

// NoiseSampleResult is the steal between the readings of the stretch, in
// percent: one per reading after the first.
type NoiseSampleResult struct {
	Steals []float64 `json:"steals"`
}

// NoiseSampleBeat is what the stretch tells the engine after a reading.
type NoiseSampleBeat struct {
	Readings int `json:"readings"`
}

// NoiseSample reads a machine's steal for a stretch of the test. One activity
// holds a whole stretch of readings: the run's history learns a stretch, not
// a reading.
func NoiseSample(ctx context.Context, req NoiseSampleRequest) (NoiseSampleResult, error) {
	return noiseSample(ctx, req, ReadStat, activity.RecordHeartbeat)
}

// noiseSample is the stretch with its reading and heartbeat given (a test
// supplies both).
func noiseSample(
	ctx context.Context, req NoiseSampleRequest, read func(context.Context) (CPUStat, error),
	beat func(context.Context, ...any),
) (NoiseSampleResult, error) {
	previous, err := read(ctx)
	if err != nil {
		return NoiseSampleResult{}, err
	}

	out := NoiseSampleResult{Steals: []float64{}}
	deadline := time.Now().Add(req.Span)

	for {
		wait := min(time.Until(deadline), req.Interval)
		if wait <= 0 {
			return out, nil
		}

		select {
		case <-ctx.Done():
			return NoiseSampleResult{}, fmt.Errorf("noise sample: %w", ctx.Err())
		case <-time.After(wait):
		}

		current, err := read(ctx)
		if err != nil {
			return NoiseSampleResult{}, err
		}

		// Two readings with no jiffies between them say nothing.
		if steal, err := StealPct(previous, current); err == nil {
			out.Steals = append(out.Steals, steal)
		}

		previous = current

		if err := ctx.Err(); err != nil {
			return NoiseSampleResult{}, fmt.Errorf("noise sample: %w", err)
		}

		beat(ctx, NoiseSampleBeat{Readings: len(out.Steals)})
	}
}

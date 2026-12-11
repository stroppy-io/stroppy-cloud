package run

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// MetricValues is one instant value of a metrics store, as a step's progress
// is read from it.
type MetricValues interface {
	Value(ctx context.Context, url, query string, labels map[string]string) (float64, bool)
}

// StepLive is the live sample of an open step: its share of work (0 to 1)
// and its count of finished activities. A value the store does not have is
// missing, not zero.
type StepLive struct {
	Ratio      *float64
	Activities *float64
}

// StepProgress is the live progress of a run's open package step.
type StepProgress interface {
	Of(ctx context.Context, r *Run) StepLive
}

// NoProgress is a console that reads no progress: no metrics store is named.
type NoProgress struct{}

// Of is no sample.
func (NoProgress) Of(context.Context, *Run) StepLive { return StepLive{} }

// Progress reads a live step's progress for the console. The run's workflow
// does not report it: a step names its expressions when it opens, and they
// are asked here, at most once an interval per run.
type Progress struct {
	metrics MetricValues
	url     string
	every   time.Duration
	now     func() time.Time
	// asks makes readers that come together ask the store once.
	asks singleflight.Group

	mu      sync.Mutex
	samples map[uuid.UUID]progressSample
}

// progressSample is one run's last sample and when it was read.
type progressSample struct {
	live StepLive
	at   time.Time
}

// NewProgress reads progress from the store at url (empty: none is read),
// at most once per run in every; now is the clock.
func NewProgress(metrics MetricValues, url string, every time.Duration, now func() time.Time) *Progress {
	return &Progress{
		metrics: metrics, url: url, every: every, now: now, samples: map[uuid.UUID]progressSample{},
	}
}

// Of is the open step's sample: nothing for a finished run, a run without an
// open step, or a step that names nothing to read.
func (p *Progress) Of(ctx context.Context, run *Run) StepLive {
	step, open := run.State.CurrentPackStep()
	if !open || run.Status.Terminal() || p.url == "" || (step.Ratio == "" && step.Activities == "") {
		return StepLive{}
	}

	// Every reader goes through one flight per run: one that comes while
	// another reads joins it, and one that comes right after finds the sample
	// the flight kept before it answered its readers.
	read, err, _ := p.asks.Do(run.ID.String(), func() (any, error) {
		if live, fresh := p.fresh(run.ID); fresh {
			return live, nil
		}

		live := p.read(ctx, run.ID, step.StepWindow)
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("read progress: %w", err)
		}

		p.remember(run.ID, live)

		return live, nil
	})
	if err != nil {
		return StepLive{}
	}

	switch live := read.(type) {
	case StepLive:
		return live
	default:
		return StepLive{}
	}
}

// fresh is the run's sample while it stands.
func (p *Progress) fresh(runID uuid.UUID) (StepLive, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	sample, found := p.samples[runID]
	if !found {
		return StepLive{}, false
	}

	if p.now().Sub(sample.at) >= p.every {
		delete(p.samples, runID)

		return StepLive{}, false
	}

	return sample.live, true
}

// remember keeps the run's sample and forgets those that no longer stand.
func (p *Progress) remember(runID uuid.UUID, live StepLive) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()

	for other, sample := range p.samples {
		if now.Sub(sample.at) >= p.every {
			delete(p.samples, other)
		}
	}

	p.samples[runID] = progressSample{live: live, at: now}
}

// read asks the store for what the step names, scoped to the run.
func (p *Progress) read(ctx context.Context, runID uuid.UUID, step spec.StepWindow) StepLive {
	labels := map[string]string{spec.LabelRunID: runID.String()}

	var live StepLive

	if step.Ratio != "" {
		live.Ratio = shareOf(p.metrics.Value(ctx, p.url, step.Ratio, labels))
	}

	if step.Activities != "" {
		live.Activities = countOf(p.metrics.Value(ctx, p.url, step.Activities, labels))
	}

	return live
}

// shareOf is a share of work: from 0 to 1, or nothing.
func shareOf(value float64, found bool) *float64 {
	if !found || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 {
		return nil
	}

	return &value
}

// countOf is a number of finished activities: not negative, or nothing.
func countOf(value float64, found bool) *float64 {
	if !found || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return nil
	}

	return &value
}

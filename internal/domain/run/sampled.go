package run

import (
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
)

// sampled keeps one reading per run for an interval: however many pages watch
// a run, its source is asked once.
type sampled[T any] struct {
	every time.Duration
	now   func() time.Time
	// asks makes readers that come together ask the source once.
	asks singleflight.Group

	mu      sync.Mutex
	samples map[uuid.UUID]sample[T]
}

// sample is one run's last reading and when it was made.
type sample[T any] struct {
	value T
	at    time.Time
}

func newSampled[T any](every time.Duration, now func() time.Time) *sampled[T] {
	return &sampled[T]{every: every, now: now, samples: map[uuid.UUID]sample[T]{}}
}

// of is the run's reading: the kept one while it stands, else a new one. An
// error is not kept.
func (s *sampled[T]) of(runID uuid.UUID, read func() (T, error)) (sample[T], error) {
	// Every reader goes through one flight per run: one that comes while
	// another reads joins it, and one that comes right after finds the sample
	// the flight kept before it answered its readers.
	kept, err, _ := s.asks.Do(runID.String(), func() (any, error) {
		if kept, fresh := s.fresh(runID); fresh {
			return kept, nil
		}

		value, err := read()
		if err != nil {
			return nil, err
		}

		return s.remember(runID, value), nil
	})
	if err != nil {
		return sample[T]{}, fmt.Errorf("read of run %s: %w", runID, err)
	}

	switch reading := kept.(type) {
	case sample[T]:
		return reading, nil
	default:
		return sample[T]{}, nil
	}
}

// fresh is the run's sample while it stands.
func (s *sampled[T]) fresh(runID uuid.UUID) (sample[T], bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	kept, found := s.samples[runID]

	return kept, found && s.now().Sub(kept.at) < s.every
}

// remember keeps the run's sample and forgets those that no longer stand.
func (s *sampled[T]) remember(runID uuid.UUID, value T) sample[T] {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()

	for other, kept := range s.samples {
		if now.Sub(kept.at) >= s.every {
			delete(s.samples, other)
		}
	}

	reading := sample[T]{value: value, at: now}
	s.samples[runID] = reading

	return reading
}

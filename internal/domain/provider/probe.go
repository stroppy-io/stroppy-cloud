package provider

import (
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
)

// quotaProbes keeps one quota probe per profile. A probe is a pipeline run
// with a worker of its own: on a full cluster it waits for room longer than a
// reader waits for the answer, and a new run per reader would only pile up
// behind it. The next reader waits for the same run instead.
type quotaProbes struct {
	asks singleflight.Group

	mu   sync.Mutex
	runs map[uuid.UUID]quotaProbe
}

// quotaProbe is the unfinished run and the configuration it reads with.
type quotaProbe struct {
	configuration, runID string
}

func newQuotaProbes() *quotaProbes {
	return &quotaProbes{runs: map[uuid.UUID]quotaProbe{}}
}

// do runs probe for the profile: readers that come together share one call,
// and a run that has not finished is handed to the next one.
func (q *quotaProbes) do(profile *Profile, probe func(runID string) error) error {
	_, err, _ := q.asks.Do(profile.ID.String()+"/"+profile.VerifyRunID, func() (any, error) {
		runID := q.take(profile)

		err := probe(runID)
		if err == nil || errors.Is(err, ErrProbeEnded) {
			q.forget(profile.ID, runID)
		}

		return nil, err
	})
	if err != nil {
		return fmt.Errorf("quotas of profile %s: %w", profile.ID, err)
	}

	return nil
}

// take is the profile's unfinished run, or a new one.
func (q *quotaProbes) take(profile *Profile) string {
	q.mu.Lock()
	defer q.mu.Unlock()

	kept, found := q.runs[profile.ID]
	if !found || kept.configuration != profile.VerifyRunID {
		kept = quotaProbe{configuration: profile.VerifyRunID, runID: uuid.NewString()}
		q.runs[profile.ID] = kept
	}

	return kept.runID
}

func (q *quotaProbes) forget(id uuid.UUID, runID string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.runs[id].runID == runID {
		delete(q.runs, id)
	}
}

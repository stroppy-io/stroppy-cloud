package provider

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type probeRepo struct {
	Repository
	profile Profile
}

func (r *probeRepo) SetQuotas(_ context.Context, _ uuid.UUID, res QuotasResult) error {
	r.profile.Quotas, r.profile.QuotasObservedAt = res.Quotas, &res.ObservedAt

	return nil
}

func (r *probeRepo) ByID(context.Context, uuid.UUID) (Profile, error) { return r.profile, nil }

type probeAccess struct{ Access }

func (probeAccess) NamespaceOf(context.Context, uuid.UUID) (string, error) { return "t-acme", nil }

// probeRuns answers every wait with the next error, then with a result.
type probeRuns struct {
	Pipelines
	fails []error
	takes time.Duration
	// seen are the times the next answers read the cloud at; none means now.
	seen []time.Time
	ids  []string
}

func (p *probeRuns) Quotas(_ context.Context, runID string, _ QuotasParams) (QuotasResult, error) {
	p.ids = append(p.ids, runID)

	time.Sleep(p.takes)

	if len(p.fails) > 0 {
		err := p.fails[0]
		p.fails = p.fails[1:]

		return QuotasResult{}, err
	}

	res := QuotasResult{Quotas: []Quota{{Name: "compute.instances.count", Limit: 64}}}
	if len(p.seen) > 0 {
		res.ObservedAt = p.seen[0]
		p.seen = p.seen[1:]
	}

	return res, nil
}

func probeService(runs *probeRuns) (*Service, *probeRepo) {
	repo := &probeRepo{profile: Profile{ID: uuid.New(), Status: StatusReady, VerifyRunID: "first"}}
	scope := func(ctx context.Context, _ string) context.Context { return ctx }

	return NewService(repo, nil, runs, nil, probeAccess{}, scope, nil, nil), repo
}

func TestQuotaProbeIsWaitedForAgain(t *testing.T) {
	t.Parallel()

	slow := errors.New("deadline exceeded")

	for _, tc := range []struct {
		name string
		fail error
		same bool
	}{
		{"still running", slow, true},
		{"ended without a result", errors.Join(ErrProbeEnded, slow), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runs := &probeRuns{fails: []error{tc.fail}}
			svc, repo := probeService(runs)

			_, err := svc.FreshQuotas(t.Context(), repo.profile)
			require.ErrorIs(t, err, slow)

			quotas, err := svc.FreshQuotas(t.Context(), repo.profile)
			require.NoError(t, err)
			require.Len(t, quotas, 1)
			require.Len(t, runs.ids, 2)
			require.Equal(t, tc.same, runs.ids[0] == runs.ids[1])
		})
	}
}

func TestFinishedQuotaProbeIsNotReused(t *testing.T) {
	t.Parallel()

	runs := &probeRuns{}
	svc, repo := probeService(runs)
	stale := repo.profile

	for range 2 {
		_, err := svc.FreshQuotas(t.Context(), stale)
		require.NoError(t, err)
	}

	require.Len(t, runs.ids, 2)
	require.NotEqual(t, runs.ids[0], runs.ids[1])
}

// A profile configured anew has other credentials: the old probe's answer
// is not about it.
func TestReconfiguredProfileGetsItsOwnProbe(t *testing.T) {
	t.Parallel()

	runs := &probeRuns{fails: []error{context.DeadlineExceeded}}
	svc, repo := probeService(runs)

	_, err := svc.FreshQuotas(t.Context(), repo.profile)
	require.Error(t, err)

	repo.profile.VerifyRunID = "second"

	_, err = svc.FreshQuotas(t.Context(), repo.profile)
	require.NoError(t, err)
	require.NotEqual(t, runs.ids[0], runs.ids[1])
}

func TestConcurrentReadersShareOneQuotaProbe(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		runs := &probeRuns{takes: time.Second}
		svc, repo := probeService(runs)
		profile := repo.profile
		errs := make(chan error)

		// The first reader leaves before the answer: the others still get it.
		leaving, leave := context.WithCancel(t.Context())

		for i := range 8 {
			ctx := t.Context()
			if i == 0 {
				ctx = leaving
			}

			go func() {
				_, err := svc.FreshQuotas(ctx, profile)
				errs <- err
			}()
		}

		synctest.Wait()
		leave()

		for range 8 {
			require.NoError(t, <-errs)
		}

		require.Len(t, runs.ids, 1)
	})
}

// A probe waited for again may have finished long before: its answer is too
// old to start runs by.
func TestOldAnswerOfAProbeIsReadAnew(t *testing.T) {
	t.Parallel()

	runs := &probeRuns{seen: []time.Time{time.Now().Add(-time.Hour)}}
	svc, repo := probeService(runs)

	_, err := svc.FreshQuotas(t.Context(), repo.profile)
	require.NoError(t, err)
	require.Len(t, runs.ids, 2)
	require.WithinDuration(t, time.Now(), *repo.profile.QuotasObservedAt, time.Minute)
}

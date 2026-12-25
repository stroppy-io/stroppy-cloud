package archive_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
)

var (
	now        = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	errStorage = errors.New("storage is away")
)

type fakeRepo struct {
	pending, deleted []archive.Run
	settled          time.Time
	begun, forgotten []uuid.UUID
	done             map[uuid.UUID]archive.Copied
	retries          map[uuid.UUID]time.Time
	counts           archive.Counts
}

func newRepo(pending ...archive.Run) *fakeRepo {
	return &fakeRepo{pending: pending, done: map[uuid.UUID]archive.Copied{}, retries: map[uuid.UUID]time.Time{}}
}

func (f *fakeRepo) Pending(_ context.Context, settled, _ time.Time, _ int) ([]archive.Run, error) {
	f.settled = settled

	return f.pending, nil
}

func (f *fakeRepo) Begin(_ context.Context, id uuid.UUID) error {
	f.begun = append(f.begun, id)

	return nil
}

func (f *fakeRepo) Done(_ context.Context, id uuid.UUID, _ time.Time, copied archive.Copied) error {
	f.done[id] = copied

	return nil
}

func (f *fakeRepo) Failed(_ context.Context, id uuid.UUID, retryAt time.Time, _ string) error {
	f.retries[id] = retryAt

	return nil
}

func (f *fakeRepo) Deleted(context.Context, int) ([]archive.Run, error) { return f.deleted, nil }

func (f *fakeRepo) Forget(_ context.Context, id uuid.UUID) error {
	f.forgotten = append(f.forgotten, id)

	return nil
}

func (f *fakeRepo) Counts(context.Context, time.Time, time.Time) (archive.Counts, error) {
	return f.counts, nil
}

type fakeStores struct {
	calls   []string
	windows []time.Duration
	broken  map[uuid.UUID]bool
	used    int64
	// grows is how much a copy adds to the used share.
	grows int64
}

func (f *fakeStores) Copy(_ context.Context, run *archive.Run) (archive.Copied, error) {
	f.calls = append(f.calls, "copy "+run.Graphene)
	f.windows = append(f.windows, run.End.Sub(run.Start))
	f.used += f.grows

	if f.broken[run.ID] {
		return archive.Copied{}, errStorage
	}

	return archive.Copied{SpansDropped: 3}, nil
}

func (f *fakeStores) Remove(_ context.Context, run *archive.Run) error {
	f.calls = append(f.calls, "remove "+run.Graphene)

	if f.broken[run.ID] {
		return errStorage
	}

	return nil
}

func (f *fakeStores) Fill(context.Context) ([]archive.Fill, error) {
	return []archive.Fill{
		{Signal: archive.SignalMetrics, Used: f.used, Limit: 100},
		{Signal: archive.SignalLogs, Used: 1, Limit: 100},
	}, nil
}

func runOf(name string, attempts int) archive.Run {
	return archive.Run{
		ID: uuid.New(), Namespace: "tenant", Graphene: name,
		Start: now.Add(-2 * time.Hour), End: now.Add(-time.Hour), Attempts: attempts,
	}
}

func serviceOf(repo *fakeRepo, stores *fakeStores) *archive.Service {
	return archive.New(repo, stores, archive.Limits{WarnPercent: 80, StopPercent: 90}, func() time.Time { return now })
}

func TestPassCopiesAFinishedRunOnce(t *testing.T) {
	t.Parallel()

	first := runOf("first", 0)
	repo, stores := newRepo(first), &fakeStores{}

	require.NoError(t, serviceOf(repo, stores).Pass(t.Context()))

	require.Equal(t, []string{"copy first"}, stores.calls)
	require.Equal(t, []time.Duration{70 * time.Minute}, stores.windows, "the window is wider than the run on both sides")
	require.Equal(t, []uuid.UUID{first.ID}, repo.begun)
	require.Equal(t, map[uuid.UUID]archive.Copied{first.ID: {SpansDropped: 3}}, repo.done)
	require.Equal(t, now.Add(-10*time.Minute), repo.settled, "telemetry of a run that just ended is still on its way")
}

func TestPassClearsAnInterruptedCopyFirst(t *testing.T) {
	t.Parallel()

	repo, stores := newRepo(runOf("again", 1)), &fakeStores{}

	require.NoError(t, serviceOf(repo, stores).Pass(t.Context()))
	require.Equal(t, []string{"remove again", "copy again"}, stores.calls)
}

func TestPassGoesOnAfterAFailedRun(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		attempts int
		pause    time.Duration
	}{
		{"first failure", 0, 5 * time.Minute},
		{"third failure", 2, 20 * time.Minute},
		{"a long row of failures", 40, 6 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			bad, good := runOf("bad", tc.attempts), runOf("good", 0)
			repo, stores := newRepo(bad, good), &fakeStores{broken: map[uuid.UUID]bool{bad.ID: true}}

			require.ErrorIs(t, serviceOf(repo, stores).Pass(t.Context()), errStorage)
			require.Equal(t, map[uuid.UUID]time.Time{bad.ID: now.Add(tc.pause)}, repo.retries)
			require.Contains(t, repo.done, good.ID)
			require.NotContains(t, repo.done, bad.ID)
		})
	}
}

func TestAShutdownIsNotAFailureOfTheRun(t *testing.T) {
	t.Parallel()

	bad := runOf("bad", 0)
	repo, stores := newRepo(bad, runOf("next", 0)), &fakeStores{broken: map[uuid.UUID]bool{bad.ID: true}}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	require.ErrorIs(t, serviceOf(repo, stores).Pass(ctx), errStorage)
	require.Empty(t, repo.retries)
	require.Equal(t, []string{"copy bad"}, stores.calls)
}

func TestAFullArchiveTakesNoNewRuns(t *testing.T) {
	t.Parallel()

	first, second := runOf("first", 0), runOf("second", 0)
	repo, stores := newRepo(first, second), &fakeStores{used: 85, grows: 5}
	repo.deleted = []archive.Run{runOf("gone", 1)}

	require.ErrorIs(t, serviceOf(repo, stores).Pass(t.Context()), archive.ErrFull)
	require.Equal(t, []string{"remove gone", "copy first"}, stores.calls, "removal goes on, the second run waits")
	require.NotContains(t, repo.begun, second.ID)
	require.Empty(t, repo.retries, "waiting for room is no failure")
}

func TestADeletedRunIsForgottenOnlyWhenItsDataIsGone(t *testing.T) {
	t.Parallel()

	stuck, gone := runOf("stuck", 1), runOf("gone", 1)
	repo, stores := newRepo(), &fakeStores{broken: map[uuid.UUID]bool{stuck.ID: true}}
	repo.deleted = []archive.Run{stuck, gone}

	require.ErrorIs(t, serviceOf(repo, stores).Pass(t.Context()), errStorage)
	require.Equal(t, []uuid.UUID{gone.ID}, repo.forgotten)
}

func TestStatusNamesTheFullestStore(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		used int64
		want archive.Level
	}{
		{79, archive.LevelOK},
		{80, archive.LevelWarning},
		{89, archive.LevelWarning},
		{90, archive.LevelFull},
		{120, archive.LevelFull},
	} {
		t.Run(string(tc.want), func(t *testing.T) {
			t.Parallel()

			repo := newRepo()
			repo.counts = archive.Counts{Archived: 7, Waiting: 2, Failed: 1}

			status, err := serviceOf(repo, &fakeStores{used: tc.used}).Status(t.Context())
			require.NoError(t, err)
			require.Equal(t, tc.want, status.Level)
			require.Equal(t, repo.counts, status.Counts)
			require.Equal(t, []archive.Store{
				{Fill: archive.Fill{Signal: archive.SignalMetrics, Used: tc.used, Limit: 100}, Level: tc.want},
				{Fill: archive.Fill{Signal: archive.SignalLogs, Used: 1, Limit: 100}, Level: archive.LevelOK},
			}, status.Stores, "one store short of room leaves the others alone")
		})
	}
}

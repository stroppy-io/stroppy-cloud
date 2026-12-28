package run

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// lateRepo records whether a projection write got a live context.
type lateRepo struct {
	*recoveryRepo
	writes, expired int
}

func (m *lateRepo) SetProjection(ctx context.Context, id uuid.UUID, state State, cursor int64) error {
	m.writes++
	if ctx.Err() != nil {
		m.expired++
		return ctx.Err()
	}
	return m.recoveryRepo.SetProjection(ctx, id, state, cursor)
}

// lateGraphene delivers its event only once the stream's window closed, as
// one that arrives at the very end of the window.
type lateGraphene struct {
	*recoveryGraphene
	statusCalls int
}

func (g *lateGraphene) Events(ctx context.Context, _ string, after int64, _ bool, fn func(RawEvent) error) error {
	<-ctx.Done()
	for _, e := range g.events {
		if e.ID > after {
			if err := fn(e); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func (g *lateGraphene) RunStatus(ctx context.Context, id string) (string, error) {
	g.statusCalls++
	return g.recoveryGraphene.RunStatus(ctx, id)
}

// The window bounds reading the stream, not storing what it read: an event
// handed over as the window closes is still stored, and a window that ends
// normally asks Graphene nothing more.
func TestFollowWindowEndsReadingNotWriting(t *testing.T) {
	t.Parallel()
	base, g, p := recoveryFixture()
	repo := &lateRepo{recoveryRepo: base}
	graphene := &lateGraphene{recoveryGraphene: g}
	graphene.events = graphene.events[:1] // started, not finished
	p.repo, p.graphene = repo, graphene
	p.window, p.grace = 20*time.Millisecond, time.Second

	p.follow(context.Background(), Live{ID: base.r.ID})

	if repo.writes != 1 || repo.expired != 0 || base.r.LastEventID != 1 {
		t.Fatalf("writes %d, on an expired context %d, cursor %d", repo.writes, repo.expired, base.r.LastEventID)
	}
	if graphene.statusCalls != 0 {
		t.Fatalf("a window that ended normally asked the run status %d times", graphene.statusCalls)
	}
}

// A run whose machines are being created names the one the cloud refuses,
// since when, and forgets it once there is no refusal or the phase is over.
func TestFollowNotesTheRefusal(t *testing.T) {
	t.Parallel()

	base, g, p := recoveryFixture()
	g.events = nil
	g.status = "running"
	base.r.Status, base.r.Phase = StatusRunning, PhaseProvisioning
	p.window, p.grace = 20*time.Millisecond, time.Second

	follow := func() *PendingActivity {
		p.follow(context.Background(), Live{ID: base.r.ID})

		return base.r.State.Pending
	}

	require.Nil(t, follow())

	g.refused = PendingActivity{Activity: "db-1", LastFailure: "not enough resources in zone"}
	first := follow()
	require.Equal(t, "db-1", first.Activity)
	require.Equal(t, "not enough resources in zone", first.LastFailure)
	require.False(t, first.Since.IsZero())
	require.Equal(t, first.Since, follow().Since)

	g.refused.Activity = "db-2"
	require.Equal(t, "db-2", follow().Activity)

	base.r.Phase = PhaseDeploying
	require.Nil(t, follow())
}

// Writing a projection renews updated_at, which times a cancel nobody
// answers: a lasting refusal must neither be written again nor touch a run
// whose cancel is under way.
func TestALastingRefusalIsWrittenOnce(t *testing.T) {
	t.Parallel()

	base, g, p := recoveryFixture()
	repo := &lateRepo{recoveryRepo: base}
	p.repo = repo
	g.events, g.status = nil, "running"
	g.refused = PendingActivity{Activity: "db-1", LastFailure: "not enough resources in zone"}
	base.r.Status, base.r.Phase = StatusRunning, PhaseProvisioning
	p.window, p.grace = 20*time.Millisecond, time.Second

	for range 3 {
		p.follow(context.Background(), Live{ID: base.r.ID})
	}

	require.Equal(t, 1, repo.writes)

	base.r.Status = StatusCancelling
	g.refused.Activity = "db-2"

	p.follow(context.Background(), Live{ID: base.r.ID})
	require.Equal(t, 1, repo.writes)
}

package run

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
)

// deleteRepo is a repository for a deletion, safe across goroutines (the
// sweeper works from its own): what was hidden, what waits for Graphene, and
// what Graphene confirmed gone.
type deleteRepo struct {
	Repository
	mu      sync.Mutex
	r       Run
	hidden  []uuid.UUID
	pending []Cleanup
	done    []uuid.UUID
}

func (m *deleteRepo) ByID(context.Context, uuid.UUID) (Run, error) { return m.r, nil }

func (m *deleteRepo) SoftDelete(_ context.Context, id uuid.UUID) error {
	now := time.Now()
	m.r.DeletedAt = &now
	m.hidden = append(m.hidden, id)
	m.pending = append(m.pending, Cleanup{Run: m.r})

	return nil
}

func (m *deleteRepo) CleanupPending(context.Context) ([]Cleanup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return append([]Cleanup(nil), m.pending...), nil
}

func (m *deleteRepo) CleanupDone(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.done = append(m.done, id)

	var kept []Cleanup

	for _, cleanup := range m.pending {
		if cleanup.ID != id {
			kept = append(kept, cleanup)
		}
	}

	m.pending = kept

	return nil
}

func (m *deleteRepo) LiveRuns(context.Context) ([]Live, error) { return nil, nil }

// confirmed are the runs Graphene confirmed, and how many still wait.
func (m *deleteRepo) confirmed() (done []uuid.UUID, waiting int) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return append([]uuid.UUID(nil), m.done...), len(m.pending)
}

// sweepGraphene records the deletes it is asked for and in which namespace,
// under a lock: the sweeper asks from its own goroutine.
type sweepGraphene struct {
	Graphene
	mu     sync.Mutex
	refuse error
	asks   []string
	scopes []string
}

func (g *sweepGraphene) DeleteRef(_ context.Context, ref string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asks = append(g.asks, ref)

	return g.refuse
}

func (g *sweepGraphene) asked() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	return append([]string(nil), g.asks...)
}

func (g *sweepGraphene) scoped() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	return append([]string(nil), g.scopes...)
}

func (g *sweepGraphene) refuseWith(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.refuse = err
}

// auditLog keeps the audit entries a test wrote.
type auditLog struct {
	entries []audit.Entry
}

func (a *auditLog) Insert(_ context.Context, e audit.Entry) error {
	a.entries = append(a.entries, e)

	return nil
}

func (a *auditLog) OfTenant(context.Context, audit.Query) ([]audit.Entry, error) { return nil, nil }

// ownerAccess lets the caller act as the tenant's owner.
type ownerAccess struct {
	Access
}

func (ownerAccess) RoleIn(context.Context, auth.Actor, uuid.UUID) (string, string, error) {
	return "tenant", string(tenant.RoleOwner), nil
}

func scopeTo(g *sweepGraphene) func(context.Context, string) context.Context {
	return func(ctx context.Context, namespace string) context.Context {
		g.mu.Lock()
		g.scopes = append(g.scopes, namespace)
		g.mu.Unlock()

		return ctx
	}
}

func discardLog() *xlog.Logger { return xlog.NewConsole(xlog.WithWriter(io.Discard)) }

// finishedRun is a run of the tenant that ended long ago.
func finishedRun(tenantID uuid.UUID) Run {
	return Run{ID: uuid.New(), TenantID: tenantID, Status: StatusCompleted, GrapheneNamespace: "ns-finished"}
}

// A deleted run leaves the console at once and hands its cloud resources to
// the sweeper: Graphene's cascade takes minutes, and the caller does not wait.
func TestDeleteHidesTheRunAndLeavesTheResourcesToTheSweeper(t *testing.T) {
	t.Parallel()

	tenantID := uuid.New()
	m := &deleteRepo{r: finishedRun(tenantID)}
	g := &sweepGraphene{}
	log := &auditLog{}
	svc := &Service{
		repo: m, graphene: g, access: ownerAccess{}, audit: audit.NewService(log, nil),
		scope: scopeTo(g),
	}

	require.NoError(t, svc.Delete(t.Context(), auth.Actor{}, tenantID, m.r.ID))
	require.Equal(t, []uuid.UUID{m.r.ID}, m.hidden, "the run is gone from the console at once")
	require.Empty(t, g.asked(), "Graphene is not asked while the caller waits")
	_, waiting := m.confirmed()
	require.Equal(t, 1, waiting, "the sweeper asks until Graphene confirms")
	require.Len(t, log.entries, 1)
	require.Equal(t, "run.delete", log.entries[0].Action)

	// Gone means gone: a second delete does not find the run.
	code := errs.CodeOf(svc.Delete(t.Context(), auth.Actor{}, tenantID, m.r.ID))
	require.Equal(t, errs.CodeNotFound, code)
}

// A run still going is not deleted: it is canceled first.
func TestDeleteRefusesARunThatIsNotOver(t *testing.T) {
	t.Parallel()

	tenantID := uuid.New()
	live := finishedRun(tenantID)
	live.Status = StatusRunning
	m := &deleteRepo{r: live}
	svc := &Service{
		repo: m, graphene: &sweepGraphene{}, access: ownerAccess{}, audit: audit.NewService(&auditLog{}, nil),
		scope: func(ctx context.Context, _ string) context.Context { return ctx },
	}

	code := errs.CodeOf(svc.Delete(t.Context(), auth.Actor{}, tenantID, live.ID))
	require.Equal(t, errs.CodeConflict, code)
	require.Empty(t, m.hidden)
}

// sweeper is a projector over a deleted run Graphene has not confirmed.
func sweeper(t *testing.T, g *sweepGraphene, run Run, now *time.Time) (*Projector, *deleteRepo) {
	t.Helper()

	m := &deleteRepo{r: run, pending: []Cleanup{{Run: run}}}
	p := NewProjector(m, g, nil, scopeTo(g), discardLog(), cancelUnanswered, QuotaRequeuePause)
	p.now = func() time.Time { return *now }

	return p, m
}

// The sweeper asks Graphene to take down what a deleted run still holds, in
// the run's namespace, and stops asking once Graphene confirms.
func TestProjectorSweepsWhatADeletedRunStillHolds(t *testing.T) {
	t.Parallel()

	run := finishedRun(uuid.New())
	g := &sweepGraphene{}
	p, m := sweeper(t, g, run, &time.Time{})

	p.Tick(t.Context())

	require.Eventually(t, func() bool {
		done, waiting := m.confirmed()

		return len(done) == 1 && waiting == 0 && len(g.asked()) == 1
	}, time.Second, 5*time.Millisecond)
	require.Equal(t, []string{run.GrapheneRef()}, g.asked())
	require.Equal(t, []string{run.GrapheneNamespace}, g.scoped(), "asked in the run's namespace")
}

// A refusal is not a confirmation: the run stays pending and is asked again
// after a pause, not at every tick.
func TestProjectorAsksAgainWhenGrapheneRefuses(t *testing.T) {
	t.Parallel()

	run := finishedRun(uuid.New())
	g := &sweepGraphene{refuse: errOutage}
	now := time.Now()
	p, m := sweeper(t, g, run, &now)

	p.Tick(t.Context())
	require.Eventually(t, func() bool { return len(g.asked()) == 1 }, time.Second, 5*time.Millisecond)
	done, waiting := m.confirmed()
	require.Empty(t, done)
	require.Equal(t, 1, waiting)

	for range 3 {
		p.Tick(t.Context())
	}

	time.Sleep(20 * time.Millisecond)
	require.Len(t, g.asked(), 1, "inside the pause the refusal is not asked again")

	g.refuseWith(nil)
	now = now.Add(cleanupRetry + time.Second)
	p.Tick(t.Context())
	require.Eventually(t, func() bool {
		confirmed, _ := m.confirmed()

		return len(confirmed) == 1
	}, time.Second, 5*time.Millisecond)
	require.Len(t, g.asked(), 2)
}

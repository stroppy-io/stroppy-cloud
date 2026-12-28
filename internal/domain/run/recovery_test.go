package run

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

var errOutage = errors.New("injected outage")

// cancelUnanswered is the fixture's bound on a cancel nobody answers.
const cancelUnanswered = 30 * time.Minute

type recoveryRepo struct {
	Repository
	r        Run
	writeErr error
	events   map[int64]Event
	// requeued counts the times the repository took the run back.
	requeued int
	// queued are the tenant's runs waiting in the queue.
	queued []Run
}

func (m *recoveryRepo) ByID(context.Context, uuid.UUID) (Run, error) { return m.r, nil }
func (m *recoveryRepo) SetStatus(_ context.Context, _ uuid.UUID, status Status, phase Phase, reason string, start, end *time.Time) error {
	if !m.r.Status.Terminal() {
		m.r.Status, m.r.Phase, m.r.StatusReason = status, phase, reason
		if m.r.StartedAt == nil {
			m.r.StartedAt = start
		}
		m.r.FinishedAt = end
	}
	return nil
}

func (m *recoveryRepo) SetProjection(_ context.Context, _ uuid.UUID, state State, cursor int64) error {
	m.r.State, m.r.LastEventID = state, cursor
	return nil
}

func (m *recoveryRepo) InsertEvent(_ context.Context, e Event) (bool, error) {
	_, exists := m.events[e.GrapheneID]
	m.events[e.GrapheneID] = e
	return !exists, nil
}

func (m *recoveryRepo) SetResult(_ context.Context, _ uuid.UUID, raw json.RawMessage, summary Summary, tps *float64) error {
	if m.writeErr != nil {
		return m.writeErr
	}
	m.r.Result, m.r.Summary, m.r.TPS = raw, summary, tps
	return nil
}

func (m *recoveryRepo) QueuedOf(context.Context, uuid.UUID) ([]Run, error) { return m.queued, nil }

func (m *recoveryRepo) Requeue(_ context.Context, _ uuid.UUID, grapheneRunID, reason string, q Queue) (bool, error) {
	if m.r.Status.Terminal() {
		return false, nil
	}

	m.r.Status, m.r.Phase, m.r.StatusReason = StatusPending, PhaseQueued, reason
	m.requeued++
	m.r.AdmittedAt, m.r.StartedAt, m.r.FinishedAt = nil, nil, nil
	m.r.Queue, m.r.QuotaRefusals = q, m.r.QuotaRefusals+1
	m.r.State, m.r.LastEventID = State{}, 0
	m.r.GrapheneRunID = grapheneRunID

	return true, nil
}

func (m *recoveryRepo) SetKeep(_ context.Context, _ uuid.UUID, kept bool, until *time.Time) error {
	m.r.StandKept, m.r.KeepUntil = kept, until
	return nil
}

type recoveryGraphene struct {
	Graphene
	startErr, closeErr, cancelErr, statusErr, deleteErr error
	starts, cancels, secrets                            int
	deleted                                             []string
	ids                                                 []string
	params                                              []string
	events                                              []RawEvent
	status                                              string
	raw                                                 json.RawMessage
	held                                                []Holding
	secretErr                                           error
	refused                                             PendingActivity
}

func (g *recoveryGraphene) StartRun(_ context.Context, id, _ string, params any, _ map[string]string) error {
	g.starts++
	g.ids = append(g.ids, id)
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	g.params = append(g.params, string(raw))
	return g.startErr
}

func (g *recoveryGraphene) Events(_ context.Context, _ string, after int64, _ bool, fn func(RawEvent) error) error {
	for _, e := range g.events {
		if e.ID > after {
			if err := fn(e); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *recoveryGraphene) RunStatus(context.Context, string) (string, error) {
	return g.status, g.statusErr
}

func (g *recoveryGraphene) Refused(context.Context, string) (PendingActivity, bool, error) {
	return g.refused, g.refused.Activity != "", nil
}

func (g *recoveryGraphene) RunClose(context.Context, string) (json.RawMessage, string, error) {
	return g.raw, "", g.closeErr
}

func (g *recoveryGraphene) CancelRun(context.Context, string) error { g.cancels++; return g.cancelErr }

func (g *recoveryGraphene) DeleteRef(_ context.Context, ref string) error {
	g.deleted = append(g.deleted, ref)
	return g.deleteErr
}

func (g *recoveryGraphene) Holdings(context.Context, string, string) ([]Holding, error) {
	return g.held, nil
}

func recoveryFixture() (*recoveryRepo, *recoveryGraphene, *Projector) {
	now := time.Now().UTC()
	// Admitted by the queue: the projector owns its submission.
	repo := &recoveryRepo{r: Run{ID: uuid.New(), Status: StatusPending, CreatedAt: now, AdmittedAt: &now, RunSpec: json.RawMessage(`{}`)}, events: map[int64]Event{}}
	g := &recoveryGraphene{status: "completed", raw: json.RawMessage(`{"summary":{"tps":123},"metrics":{"count":{"value":9007199254740993}}}`), events: []RawEvent{{ID: 1, Kind: "run-started", At: now}, {ID: 2, Kind: "run-completed", At: now.Add(time.Second)}}}
	log := xlog.NewConsole(xlog.WithWriter(io.Discard))
	p := NewProjector(repo, g, nil, func(ctx context.Context, _ string) context.Context { return ctx }, log, cancelUnanswered, QuotaRequeuePause)
	// Every run is a package run.
	repo.r.Snapshot.Pack = &PackSnapshot{}
	p.WithPackAdmission(&PackAdmission{pipeline: g, results: g})
	return repo, g, p
}

func (g *recoveryGraphene) PackPipelineImage(context.Context) (string, error)  { return "fixture", nil }
func (g *recoveryGraphene) HasRunSecret(context.Context, string) (bool, error) { return true, nil }
func (g *recoveryGraphene) DeleteSecret(context.Context, string) error {
	g.secrets++
	return g.secretErr
}
func (g *recoveryGraphene) Record(context.Context, *Run, *spec.PackResult) error { return nil }

func (g *recoveryGraphene) StartPackRun(ctx context.Context, id, image string, params any, labels map[string]string) error {
	return g.StartRun(ctx, id, image, params, labels)
}

func TestRecoveryResultBeforeTerminal(t *testing.T) {
	for _, fault := range []string{"rpc", "database"} {
		t.Run(fault, func(t *testing.T) {
			repo, g, p := recoveryFixture()
			if fault == "rpc" {
				g.closeErr = errOutage
			} else {
				repo.writeErr = errOutage
			}
			p.follow(context.Background(), Live{ID: repo.r.ID})
			if repo.r.Status.Terminal() || repo.r.LastEventID != 2 || len(repo.r.Result) != 0 {
				t.Fatal("failed finalization was lost from the active queue")
			}
			g.closeErr, repo.writeErr = nil, nil
			// A fresh follower resumes after the persisted terminal event cursor.
			p.follow(context.Background(), Live{ID: repo.r.ID})
			if repo.r.Status != StatusCompleted || string(repo.r.Result) != string(g.raw) || len(repo.events) != 2 || g.starts != 1 {
				t.Fatalf("recovery lost/replayed data: status=%s events=%d starts=%d result=%s", repo.r.Status, len(repo.events), g.starts, repo.r.Result)
			}
			if repo.r.FinishedAt == nil || !repo.r.FinishedAt.Equal(g.events[1].At) {
				t.Fatal("recovery replaced the actual finish time with observation time")
			}
		})
	}
}

func TestRecoverySubmissionSameIdentity(t *testing.T) {
	repo, g, p := recoveryFixture()
	g.startErr = errOutage
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if repo.r.Status != StatusPending {
		t.Fatal("ambiguous submission became terminal")
	}
	g.startErr = nil
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if repo.r.Status != StatusCompleted || g.starts != 2 || g.ids[0] != g.ids[1] {
		t.Fatal("submission did not recover under the same identity")
	}
}

// A run of the old path left in the store is observed, never submitted:
// only a package run has a submission.
func TestRecoveryDoesNotSubmitAnArchivedRun(t *testing.T) {
	t.Parallel()

	repo, g, p := recoveryFixture()
	repo.r.Snapshot.Pack = nil
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if g.starts != 0 || repo.r.Status != StatusCompleted {
		t.Fatal("the projector must observe an existing execution without submitting an archived run")
	}
}

func TestRecoveryLeavesQueuedRunToTheQueue(t *testing.T) {
	repo, g, p := recoveryFixture()
	repo.r.AdmittedAt = nil
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if g.starts != 0 || repo.r.Status != StatusPending {
		t.Fatal("projector started a queued run")
	}
}

func TestRecoveryCancellationDelivery(t *testing.T) {
	repo, g, p := recoveryFixture()
	repo.r.Status, repo.r.StartedAt = StatusCancelling, ptr(time.Now().UTC())
	g.cancelErr = errOutage
	g.events[1].Kind, g.status = "run-canceled", "canceled"
	finishedEvents := g.events
	g.events, g.status = nil, "running"
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if repo.r.Status != StatusCancelling {
		t.Fatal("cancel delivery failure lost the command")
	}
	g.cancelErr = nil
	g.events, g.status = finishedEvents, "canceled"
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if repo.r.Status != StatusCancelled || g.cancels != 2 || g.starts != 0 {
		t.Fatal("cancel recovery relaunched or failed to cancel")
	}
}

// A cancel Graphene does not acknowledge ends by the server: past
// cancelUnanswered the run is canceled, its resources are asked to go, the
// run's registry token is dropped and the reason says what happened.
func TestRecoveryCancelNobodyAnswersEndsTheRun(t *testing.T) {
	t.Parallel()

	// The reason says what the server did, never more: a workflow that is
	// still alive in Graphene can declare its resources again afterwards.
	for _, tc := range []struct {
		name      string
		deleteErr error
		want      string
	}{
		{name: "deleted", want: "the server deleted its resources in Graphene"},
		{name: "delete refused", deleteErr: errOutage, want: "the server could not delete its resources in Graphene"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, g, p := recoveryFixture()
			now := time.Now().UTC()
			repo.r.Status, repo.r.StartedAt, repo.r.UpdatedAt = StatusCancelling, ptr(now), now.Add(-cancelUnanswered-time.Minute)
			g.events, g.status, g.deleteErr = nil, "running", tc.deleteErr
			p.follow(context.Background(), Live{ID: repo.r.ID})
			if repo.r.Status != StatusCancelled || repo.r.Phase != PhaseDone || repo.r.FinishedAt == nil {
				t.Fatalf("the run did not end: %+v", repo.r)
			}
			if len(g.deleted) != 1 || g.deleted[0] != repo.r.GrapheneRef() {
				t.Fatalf("the run's resources were not asked to go: %v", g.deleted)
			}
			if !strings.Contains(repo.r.StatusReason, "not acknowledged") || !strings.Contains(repo.r.StatusReason, tc.want) {
				t.Fatalf("the reason does not say what happened: %q", repo.r.StatusReason)
			}
			if g.cancels != 1 || g.secrets != 1 {
				t.Fatalf("one more cancel delivery and one dropped registry token: %d %d", g.cancels, g.secrets)
			}
		})
	}
}

// A young cancel is Graphene's to finish: the server keeps delivering it.
func TestRecoveryYoungCancelIsLeftToGraphene(t *testing.T) {
	t.Parallel()

	repo, g, p := recoveryFixture()
	now := time.Now().UTC()
	repo.r.Status, repo.r.StartedAt, repo.r.UpdatedAt = StatusCancelling, ptr(now), now.Add(-cancelUnanswered+time.Minute)
	g.events, g.status = nil, "running"
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if repo.r.Status != StatusCancelling || len(g.deleted) != 0 || g.cancels != 1 {
		t.Fatalf("a young cancel was not left to Graphene: %+v %v %d", repo.r, g.deleted, g.cancels)
	}
}

func TestRecoveryKeepUsesRemoteDeadline(t *testing.T) {
	repo, g, p := recoveryFixture()
	repo.r.Keep, repo.r.State.Stand = time.Hour, &StandState{Root: "network/n"}
	deadline := time.Now().UTC().Add(10 * time.Minute)
	g.held = []Holding{{Ref: "network/n", KeepUntil: &deadline}, {Ref: "artifact/a"}}
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if !repo.r.StandKept || repo.r.KeepUntil == nil || !repo.r.KeepUntil.Equal(deadline) {
		t.Fatal("recovery moved the keep deadline")
	}
	g.held = []Holding{{Ref: "artifact/a"}}
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if repo.r.StandKept || len(repo.r.Result) == 0 {
		t.Fatal("expiry lost result or treated artifacts as infrastructure")
	}
}

func TestRecoveryOldMissingIdentityIsNotRelaunched(t *testing.T) {
	repo, g, p := recoveryFixture()
	long := time.Now().Add(-48 * time.Hour)
	repo.r.CreatedAt, repo.r.AdmittedAt = long, &long
	g.statusErr = ErrRemoteNotFound
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if g.starts != 0 || repo.r.Status != StatusPending {
		t.Fatal("possibly forgotten execution was recreated")
	}
}

func TestRecoveryLongQueuedRunStartsOnAdmission(t *testing.T) {
	repo, g, p := recoveryFixture()
	repo.r.CreatedAt = time.Now().Add(-48 * time.Hour)
	g.statusErr = ErrRemoteNotFound
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if g.starts != 1 {
		t.Fatal("a run admitted now after days in the queue is a fresh submission")
	}
}

// Graphene may compare a repeated start by the bytes of its params, and the
// queue (a spec marshaled in Go) and the projector (the stored jsonb) hold
// the same spec in different bytes: both must send one form.
func TestSubmitSendsCanonicalParams(t *testing.T) {
	t.Parallel()
	g := &recoveryGraphene{}
	for _, spec := range []string{`{"b":18446744073709551615,"a":{"y":100,"x":"<x>"}}`, `{ "a": {"x": "\u003cx>", "y": 100}, "b": 18446744073709551615 }`} {
		if err := Submit(context.Background(), g, time.Time{}, "r", "fixture", json.RawMessage(spec), nil); err != nil {
			t.Fatal(err)
		}
	}
	if g.params[0] != g.params[1] {
		t.Fatalf("one spec sent in two forms:\n%s\n%s", g.params[0], g.params[1])
	}
	if !strings.Contains(g.params[0], "18446744073709551615") {
		t.Fatalf("a uint64 lost its digits: %s", g.params[0])
	}
}

// A start Graphene answers with "already exists" names a run that is there:
// the projector keeps following it instead of failing a run that executes
// (stroppy-cloud lost a completed TPC-DS run this way).
func TestRecoverySubmissionConflictFollowsTheRun(t *testing.T) {
	t.Parallel()
	repo, g, p := recoveryFixture()
	g.startErr = ErrStartConflict
	p.follow(context.Background(), Live{ID: repo.r.ID})
	if repo.r.Status != StatusCompleted || string(repo.r.Result) != string(g.raw) {
		t.Fatalf("conflicting start lost the run: status=%s reason=%q", repo.r.Status, repo.r.StatusReason)
	}
}

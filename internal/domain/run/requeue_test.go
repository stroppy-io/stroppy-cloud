package run

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The closing result of an execution the cloud refused for a quota.
var refusedResult = json.RawMessage(`{"failure":{"type":"platform","key":"quota_exhausted",` +
	`"params":{"quota":"vpc.externalAddresses.count","machine":"db-1"},` +
	`"error":"db-1: vm: Instance/x: failed: Quota limit vpc.externalAddresses.count exceeded"}}`)

// refused is a package run whose execution failed the way the fixture's
// events say and closed with the given result.
func refused(result json.RawMessage) (*recoveryRepo, *recoveryGraphene, *Projector) {
	repo, g, p := recoveryFixture()
	g.status = "failed"
	g.events[1] = RawEvent{ID: 2, Kind: "run-failed", At: time.Now().UTC(), Error: "platform failure quota_exhausted"}
	g.raw = result

	return repo, g, p
}

func TestARunTheCloudRefusedReturnsToTheQueue(t *testing.T) {
	t.Parallel()

	t.Run("the refusal takes the run back, not to a failure", func(t *testing.T) {
		t.Parallel()

		repo, g, p := refused(refusedResult)
		repo.r.Status, repo.r.StartedAt, repo.r.FinishedAt = StatusRunning, ptr(time.Now().UTC()), ptr(time.Now().UTC())
		// Two runs of the tenant wait already: one queued before this run,
		// one after it.
		repo.queued = []Run{
			{ID: uuid.New(), Status: StatusPending, CreatedAt: repo.r.CreatedAt.Add(-time.Hour)},
			{ID: uuid.New(), Status: StatusPending, CreatedAt: repo.r.CreatedAt.Add(time.Hour)},
		}
		before := time.Now()

		p.follow(context.Background(), Live{ID: repo.r.ID})

		r := repo.r
		if !r.Queued() || r.Phase != PhaseQueued || r.StartedAt != nil || r.FinishedAt != nil {
			t.Fatalf("the refused run is not queued again: status %s phase %s started %v finished %v", r.Status, r.Phase, r.StartedAt, r.FinishedAt)
		}

		if r.Queue.WaitingFor != WaitQuota || r.Queue.Quota != "vpc.externalAddresses.count" {
			t.Fatalf("the queue does not name the quota: %+v", r.Queue)
		}

		// Its place is among the tenant's queued runs, in the order of creation.
		if r.Queue.Position != 2 {
			t.Fatalf("position %d in the queue, want 2", r.Queue.Position)
		}

		if r.Queue.NotBefore.Before(before.Add(QuotaRequeuePause)) || r.Queue.NotBefore.After(time.Now().Add(QuotaRequeuePause)) {
			t.Fatalf("the pause is not %s from the refusal: not before %s", QuotaRequeuePause, r.Queue.NotBefore)
		}

		if r.QuotaRefusals != 1 || repo.requeued != 1 {
			t.Fatalf("refusals %d, requeues %d", r.QuotaRefusals, repo.requeued)
		}

		if next, err := uuid.Parse(r.GrapheneRunID); err != nil || next == r.ID {
			t.Fatalf("the next attempt has no id of its own on the Graphene side: %q", r.GrapheneRunID)
		}

		if r.LastEventID != 0 || r.State.Close != nil {
			t.Fatalf("the execution's projection survived: cursor %d, close %+v", r.LastEventID, r.State.Close)
		}

		// The attempt is over for the platform: its registry secret is gone,
		// and its failure is not the run's result.
		if g.secrets != 1 || len(r.Result) != 0 {
			t.Fatalf("secrets deleted %d, result %s", g.secrets, r.Result)
		}
	})

	t.Run("a run that failed for another reason ends", func(t *testing.T) {
		t.Parallel()

		repo, _, p := refused(json.RawMessage(`{"failure":{"type":"platform","key":"machine_unavailable","error":"agent lost"}}`))
		p.follow(context.Background(), Live{ID: repo.r.ID})

		if repo.r.Status != StatusFailed || repo.requeued != 0 {
			t.Fatalf("status %s, requeues %d", repo.r.Status, repo.requeued)
		}
	})

	t.Run("a run nobody keeps waiting fails with the cause after the last refusal", func(t *testing.T) {
		t.Parallel()

		repo, _, p := refused(refusedResult)
		repo.r.QuotaRefusals = MaxQuotaRequeues
		p.follow(context.Background(), Live{ID: repo.r.ID})

		if repo.r.Status != StatusFailed || repo.requeued != 0 || !json.Valid(repo.r.Result) {
			t.Fatalf("status %s, requeues %d, result recorded %v", repo.r.Status, repo.requeued, json.Valid(repo.r.Result))
		}
	})

	t.Run("a run being canceled is not taken back", func(t *testing.T) {
		t.Parallel()

		repo, _, p := refused(refusedResult)
		repo.r.Status, repo.r.StartedAt = StatusCancelling, ptr(time.Now().UTC())
		p.follow(context.Background(), Live{ID: repo.r.ID})

		if !repo.r.Status.Terminal() || repo.requeued != 0 {
			t.Fatalf("status %s, requeues %d", repo.r.Status, repo.requeued)
		}
	})

	t.Run("a suite cell is not taken back: its suite owns its execution", func(t *testing.T) {
		t.Parallel()

		repo, _, p := refused(refusedResult)
		suite := uuid.New()
		repo.r.SuiteRunID = &suite
		p.follow(context.Background(), Live{ID: repo.r.ID})

		if repo.r.Status != StatusFailed || repo.requeued != 0 {
			t.Fatalf("status %s, requeues %d", repo.r.Status, repo.requeued)
		}
	})

	t.Run("a cleanup that fails leaves the run to the next pass", func(t *testing.T) {
		t.Parallel()

		repo, g, p := refused(refusedResult)
		g.secretErr = errOutage
		p.follow(context.Background(), Live{ID: repo.r.ID})

		if repo.r.Status.Terminal() || repo.requeued != 0 {
			t.Fatalf("the refusal was decided on a failed cleanup: status %s, requeues %d", repo.r.Status, repo.requeued)
		}

		g.secretErr = nil
		p.follow(context.Background(), Live{ID: repo.r.ID})

		if !repo.r.Queued() || repo.requeued != 1 {
			t.Fatalf("the next pass did not take the run back: status %s, requeues %d", repo.r.Status, repo.requeued)
		}
	})
}

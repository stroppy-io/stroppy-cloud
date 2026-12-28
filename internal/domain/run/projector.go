package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Projector follows the Graphene event stream of every live run and folds
// it into the stored projection: timeline events, runtime state, status
// and phase, the result when the run finishes. One goroutine per live
// run; Tick starts followers for runs nobody follows yet (fresh launches,
// runs inherited after a restart).
type Projector struct {
	pack      *PackAdmission
	repo      Repository
	graphene  Graphene
	publisher Publisher
	scope     func(ctx context.Context, namespace string) context.Context
	log       *xlog.Logger
	onFinish  func()
	window    time.Duration
	grace     time.Duration
	// cancelTimeout is how long a run may stay canceling with nothing new
	// from Graphene before the server ends it itself.
	cancelTimeout time.Duration
	// quotaPause is how long the queue leaves a run alone after the cloud
	// refused it for a quota.
	quotaPause time.Duration
	// now is the clock of the sweep's pause.
	now func() time.Time

	mu sync.Mutex
	// active are the runs a goroutine holds; released is when a follower
	// last let go (Live reads it); swept is when a cleanup last let go (the
	// sweep's pause reads it).
	active   map[uuid.UUID]struct{}
	released map[uuid.UUID]time.Time
	swept    map[uuid.UUID]time.Time
	wg       sync.WaitGroup
}

const (
	// cleanupRetry is how long the sweeper leaves a deleted run alone after
	// Graphene refused or failed to take its resources down.
	cleanupRetry = time.Minute
	// cleanupTimeout bounds one ask: Graphene answers when the cascade is
	// over, which takes minutes for a run that held machines.
	cleanupTimeout = 20 * time.Minute
)

// liveGrace bridges the gap between one follower's window closing and the
// next tick starting another, so a followed run does not flicker to stale.
const liveGrace = 10 * time.Second

const (
	// followWindow is how long one follower reads the event stream before
	// it hands over to the next tick, which reloads durable commands
	// (notably cancellation) even while the stream stays open and silent.
	followWindow = 30 * time.Second
	// followGrace is what the follower has after the window to store what
	// it read and to finish the run.
	followGrace = 15 * time.Second
)

// NewProjector wires the worker; cancelTimeout bounds how long a cancel
// nobody answers keeps a run open; quotaPause is how long the queue leaves
// a run alone after the cloud refused it for a quota.
func NewProjector(
	repo Repository, g Graphene, publisher Publisher,
	scope func(context.Context, string) context.Context, log *xlog.Logger, cancelTimeout, quotaPause time.Duration,
) *Projector {
	return &Projector{
		repo: repo, graphene: g, publisher: publisher, scope: scope, log: log, window: followWindow, grace: followGrace,
		cancelTimeout: cancelTimeout, quotaPause: quotaPause, now: time.Now,
		active: map[uuid.UUID]struct{}{}, released: map[uuid.UUID]time.Time{}, swept: map[uuid.UUID]time.Time{},
	}
}

// Run ticks until ctx ends, then waits for the followers.
func (p *Projector) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		p.Tick(ctx)
		select {
		case <-ctx.Done():
			p.wg.Wait()
			return
		case <-t.C:
		}
	}
}

// Tick starts a follower for every live run without one. Returns how many
// were started.
func (p *Projector) Tick(ctx context.Context) int {
	live, err := p.repo.LiveRuns(ctx)
	if err != nil {
		p.log.Warn("projector: live runs", xlog.Error("error", err))
		return 0
	}
	started := 0

	for i := range live {
		if p.claim(live[i].ID) {
			started++
			p.wg.Add(1)

			go func(l Live) {
				defer p.wg.Done()
				defer p.release(l.ID)
				p.follow(ctx, l)
			}(live[i])
		}
	}

	p.sweep(ctx)

	return started
}

// sweep asks Graphene to take down what deleted runs still hold in the
// cloud. One ask each: the call answers when the cascade is over, and until
// it answers success the run stays pending and is asked again. A timeout or
// a lost answer says nothing, so a repeated ask is the confirmation.
func (p *Projector) sweep(ctx context.Context) {
	pending, err := p.repo.CleanupPending(ctx)
	if err != nil {
		p.log.Warn("projector: pending cleanups", xlog.Error("error", err))

		return
	}

	for i := range pending {
		cleanup := &pending[i]

		// An ask that did not confirm waits for its pause before it is made again.
		if at, asked := p.lastSweep(cleanup.ID); asked && p.now().Sub(at) < cleanupRetry {
			continue
		}

		if p.claim(cleanup.ID) {
			p.wg.Add(1)

			go func(cleanup *Cleanup) {
				defer p.wg.Done()
				defer p.release(cleanup.ID)
				defer p.noteSwept(cleanup.ID)

				p.takeDown(ctx, cleanup)
			}(cleanup)
		}
	}
}

// lastSweep is when a cleanup last let go of the run (zero: never).
func (p *Projector) lastSweep(runID uuid.UUID) (time.Time, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	at, ok := p.swept[runID]

	return at, ok
}

// noteSwept notes that a cleanup let go of the run, and forgets those whose
// pause is long over.
func (p *Projector) noteSwept(runID uuid.UUID) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()

	for other, at := range p.swept {
		if now.Sub(at) >= cleanupRetry {
			delete(p.swept, other)
		}
	}

	p.swept[runID] = now
}

// takeDown asks Graphene once for a deleted run's resources; success is
// the confirmation, anything else leaves the run pending.
func (p *Projector) takeDown(ctx context.Context, cleanup *Cleanup) {
	ctx, cancel := context.WithTimeout(ctx, cleanupTimeout)
	defer cancel()

	sctx := p.scope(ctx, cleanup.GrapheneNamespace)
	if err := p.graphene.DeleteRef(sctx, cleanup.GrapheneRef()); err != nil {
		p.log.Warn("projector: delete graphene resources", xlog.String("run", cleanup.ID.String()), xlog.Error("error", err))

		return
	}

	if err := p.repo.CleanupDone(ctx, cleanup.ID); err != nil {
		p.log.Warn("projector: cleanup done", xlog.String("run", cleanup.ID.String()), xlog.Error("error", err))
	}
}

func (p *Projector) claim(id uuid.UUID) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.active[id]; ok {
		return false
	}
	p.active[id] = struct{}{}
	return true
}

func (p *Projector) release(id uuid.UUID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.active, id)
	p.released[id] = time.Now()
	for k, at := range p.released {
		if time.Since(at) > liveGrace {
			delete(p.released, k)
		}
	}
}

// Live reports whether the run's projection is being fed right now: a
// follower holds its Graphene event stream, or held it a moment ago.
func (p *Projector) Live(id uuid.UUID) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.active[id]; ok {
		return true
	}
	at, ok := p.released[id]
	return ok && time.Since(at) <= liveGrace
}

// Following reports whether a run has a follower (tests).
func (p *Projector) Following(id uuid.UUID) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.active[id]
	return ok
}

var errFinished = errors.New("run finished")

// follow streams events after the last projected id and applies them.
// When the stream closes without a terminal event the run status is
// asked once; a terminal answer finishes the run, anything else leaves it
// for the next tick.
func (p *Projector) follow(ctx context.Context, l Live) {
	// The window ends reading the stream (see followWindow); storing what
	// was read keeps the grace beyond it.
	ctx, cancel := context.WithTimeout(ctx, p.window+p.grace)
	defer cancel()
	r, err := p.repo.ByID(ctx, l.ID)
	if err != nil {
		p.log.Warn("projector: read run", xlog.String("run", l.ID.String()), xlog.Error("error", err))
		return
	}
	if r.Status.Terminal() {
		p.reconcileKeep(ctx, r)
		return
	}
	sctx := p.scope(ctx, r.GrapheneNamespace)
	if terminal := r.State.Close; terminal != nil {
		p.finish(ctx, sctx, r, terminal.Status, terminal.Reason, terminal.At)
		return
	}
	if r.Queued() {
		return // the queue starts it
	}

	if r.Snapshot.Pack != nil && (r.Status == StatusPending || (r.Status == StatusCancelling && r.StartedAt == nil)) {
		err := p.pack.submit(sctx, p.graphene, &r)
		switch {
		case errors.Is(err, ErrStartConflict):
			// The execution under the run's id is the run: follow it.
			p.log.Error("projector: submission conflict", xlog.String("run", r.ID.String()), xlog.Error("error", err))
		case err != nil:
			if errors.Is(err, ErrStartRejected) {
				if cleanupErr := p.pack.finish(ctx, sctx, &r, &spec.PackResult{}); cleanupErr != nil {
					p.log.Warn("projector: pack submission cleanup", xlog.Error("error", cleanupErr))

					return
				}
				_ = p.repo.SetStatus(ctx, r.ID, StatusFailed, PhaseDone, "start: "+err.Error(), nil, ptr(time.Now().UTC())) //nolint:errcheck // retried on the next tick
			}
			p.log.Warn("projector: submission", xlog.String("run", r.ID.String()), xlog.Error("error", err))
			return
		}
	}
	if r.Status == StatusCancelling {
		if err := p.graphene.CancelRun(sctx, r.GrapheneID()); err != nil {
			// The workflow may already have closed while cancellation was
			// in flight. Still observe its outcome; retry the command next tick.
			p.log.Debug("projector: cancel delivery", xlog.String("run", r.ID.String()), xlog.Error("error", err))
		}

		// Nothing came of the cancel for the whole time: its answer is not
		// coming (the run's worker cannot reach Temporal).
		if !r.UpdatedAt.IsZero() && time.Since(r.UpdatedAt) > p.cancelTimeout {
			p.abandonCancel(ctx, sctx, &r)

			return
		}
	}

	p.observeRefusal(ctx, sctx, &r)

	state, status, lastID := r.State, r.Status, r.LastEventID
	finished := false
	stream, stopStream := context.WithTimeout(sctx, p.window)
	defer stopStream()
	err = p.graphene.Events(stream, r.GrapheneID(), lastID, true, func(e RawEvent) error {
		if e.ID <= lastID {
			return nil
		}
		lastID = e.ID
		out := state.Apply(status, e)
		if out.Finished {
			state.Close = &CloseState{Status: out.Status, Reason: out.Reason, At: e.At}
		}
		if out.Timeline != nil {
			ev := *out.Timeline
			kind, known := EventKind(ev.Kind)
			if !known {
				return nil // a milestone this server does not know is not the timeline's
			}
			ev.Kind = kind
			ev.RunID = r.ID
			if _, err := p.repo.InsertEvent(ctx, ev); err != nil {
				return err
			}
		}
		if err := p.repo.SetProjection(ctx, r.ID, state, lastID); err != nil {
			return err
		}
		if !out.Finished && out.Status != "" && (out.Status != status || out.Phase != "") {
			var startedAt *time.Time
			if out.Status == StatusRunning && status == StatusPending {
				startedAt = ptr(e.At)
				if r.StartedAt == nil {
					r.StartedAt = startedAt
				}
			}
			phase := out.Phase
			if phase == "" {
				phase = r.Phase
			}
			// A cancel in flight keeps its status until the run ends.
			if status == StatusCancelling {
				out.Status = StatusCancelling
			}
			if err := p.repo.SetStatus(ctx, r.ID, out.Status, phase, out.Reason, startedAt, nil); err != nil {
				return err
			}
			status = out.Status
		}
		if out.Finished {
			finished = true
			r.State = state
			p.finish(ctx, sctx, r, out.Status, out.Reason, e.At)
			return errFinished
		}
		return nil
	})
	if err != nil && !errors.Is(err, errFinished) && stream.Err() == nil {
		// A run the pipeline has not started yet answers not_found:
		// the next tick retries.
		p.log.Debug("projector: events", xlog.String("run", r.ID.String()), xlog.Error("error", err))
	}
	if finished || stream.Err() != nil {
		return
	}
	// Stream closed without a terminal event: ask once.
	st, err := p.graphene.RunStatus(sctx, r.GrapheneID())
	if err != nil {
		return
	}
	if final, ok := TerminalOf(st); ok {
		state.finishPhases(string(final))
		_ = p.repo.SetProjection(ctx, r.ID, state, lastID) //nolint:errcheck // best-effort
		reason := ""
		if final == StatusFailed {
			reason = st
		}
		r.State = state
		p.finish(ctx, sctx, r, final, reason, time.Now().UTC())
	}
}

// observeRefusal notes what a run whose machines are being created waits for
// when the cloud refuses it, once a window; past that phase the note goes.
// Only a change is written: a write renews updated_at, which times a cancel
// nobody answers, so a run whose cancel is under way is left alone.
func (p *Projector) observeRefusal(ctx, sctx context.Context, followed *Run) {
	if followed.Status == StatusCancelling {
		return
	}

	var pending *PendingActivity

	if followed.Phase == PhaseProvisioning {
		refused, found, err := p.graphene.Refused(sctx, followed.GrapheneID())
		if err != nil {
			p.log.Debug("projector: refusal", xlog.String("run", followed.ID.String()), xlog.Error("error", err))

			return
		}

		if found {
			pending = &refused
		}
	}

	if before := followed.State.Pending; pending != nil {
		pending.Since = time.Now().UTC()
		if before != nil && before.Activity == pending.Activity {
			pending.Since = before.Since
		}
	}

	if samePending(followed.State.Pending, pending) {
		return
	}

	followed.State.Pending = pending
	if err := p.repo.SetProjection(ctx, followed.ID, followed.State, followed.LastEventID); err != nil {
		p.log.Warn("projector: refusal", xlog.String("run", followed.ID.String()), xlog.Error("error", err))
	}
}

func samePending(before, now *PendingActivity) bool {
	if before == nil || now == nil {
		return before == now
	}

	return *before == *now
}

// A release may finish after its HTTP caller disconnects, and expiry happens
// without a caller at all. Reconcile the projection from actual holdings;
// retained artifacts do not mean the infrastructure is still kept.
func (p *Projector) reconcileKeep(ctx context.Context, r Run) {
	if !r.StandKept {
		return
	}
	sctx := p.scope(ctx, r.GrapheneNamespace)

	held, err := p.graphene.Holdings(sctx, r.Snapshot.GrapheneStandRef(), r.GrapheneRef())
	if err != nil {
		p.log.Warn("projector: kept holdings", xlog.String("run", r.ID.String()), xlog.Error("error", err))
		return
	}
	if len(standHoldings(held)) != 0 {
		return
	}
	if err := p.repo.SetKeep(ctx, r.ID, false, nil); err != nil {
		p.log.Warn("projector: clear released keep", xlog.String("run", r.ID.String()), xlog.Error("error", err))
	}
}

// TerminalOf maps a Graphene phase to the server's terminal status.
// Graphene speaks one lowercase vocabulary for runs and records alike:
// running, completed, failed, canceled, terminated, timed-out, deleted.
func TerminalOf(s string) (Status, bool) {
	switch strings.ToLower(s) {
	case "completed":
		return StatusCompleted, true
	case "failed", "timed-out", "terminated":
		return StatusFailed, true
	case "canceled":
		return StatusCancelled, true
	}
	return "", false
}

// finish stores the result of a finished run and tells the webhooks.
// OnFinish is called after a run finished: its slot and quota are free
// for the queue.
func (p *Projector) OnFinish(fn func()) { p.onFinish = fn }

func (p *Projector) finish(ctx, sctx context.Context, r Run, status Status, reason string, at time.Time) {
	if p.onFinish != nil {
		defer p.onFinish()
	}
	// A run that did not complete still collected something: its partial
	// result rides in the failure. Keep the raw envelope so explicit zeroes
	// and opaque report extensions survive storage.
	raw, failure, err := p.graphene.RunClose(sctx, r.GrapheneID())
	switch {
	case err != nil:
		p.log.Warn("projector: result", xlog.String("run", r.ID.String()), xlog.Error("error", err))
		return
	case r.Snapshot.Pack != nil:
		if p.requeue(ctx, sctx, &r, status, raw) {
			return
		}

		if err := p.finishPack(ctx, sctx, &r, status, raw); err != nil {
			p.log.Warn("projector: pack result", xlog.String("run", r.ID.String()), xlog.Error("error", err))

			return
		}
	default:
		// A run of the old path, or one that died before its first phase:
		// nothing to record.
		p.log.Debug("projector: no result", xlog.String("run", r.ID.String()), xlog.String("failure", failure))
	}
	// The stand is kept when the pipeline says so (stand.kept), not
	// because keep was asked: a failed run tears everything down.
	cur, err := p.repo.ByID(ctx, r.ID)
	if err != nil {
		return
	}
	if cur.State.Stand != nil && r.Keep > 0 {
		held, err := p.graphene.Holdings(sctx, r.Snapshot.GrapheneStandRef(), r.GrapheneRef())
		if err != nil {
			return
		}
		infra := standHoldings(held)
		var until *time.Time
		if len(infra) > 0 {
			until = infra[0].KeepUntil
		}
		if err := p.repo.SetKeep(ctx, r.ID, len(infra) > 0, until); err != nil {
			return
		}
	}
	// Do this LAST: active rows are the durable finalization queue. If the
	// result RPC or any write failed, the next follower resumes this work.
	if err := p.repo.SetStatus(ctx, r.ID, status, PhaseDone, reason, nil, ptr(at)); err != nil {
		return
	}

	p.publishFinished(ctx, &r, status, reason)
}

// requeue sends a run the cloud refused for an exhausted quota back to the
// queue in place of a failure, and says whether it did: the caller then
// leaves the run alone. The run keeps its row and its place in the queue;
// its next start is another execution on the Graphene side, not before
// the pause ends. What did not go through is retried by the next pass,
// which finds the same closing state: true then too.
func (p *Projector) requeue(ctx, sctx context.Context, refused *Run, status Status, raw json.RawMessage) bool {
	if status != StatusFailed || refused.Status == StatusCancelling {
		return false
	}

	if refused.QuotaRefusals >= MaxQuotaRequeues {
		return false
	}

	var result spec.PackResult
	if len(raw) == 0 || json.Unmarshal(raw, &result) != nil || result.Failure == nil {
		return false
	}

	failure := result.Failure
	if failure.Type != spec.FailurePlatform || failure.Key != spec.FailQuota {
		return false
	}

	// The execution is over for the platform whatever comes next.
	if err := p.pack.finish(ctx, sctx, refused, &result); err != nil {
		p.log.Warn("projector: quota refusal cleanup", xlog.String("run", refused.ID.String()), xlog.Error("error", err))

		return true
	}

	// The run takes its place among the tenant's queued runs at once: the
	// queue pass writes the place again, but the run is on a page before.
	queued, err := p.repo.QueuedOf(ctx, refused.TenantID)
	if err != nil {
		p.log.Warn("projector: quota refusal queue", xlog.String("run", refused.ID.String()), xlog.Error("error", err))

		return true
	}

	now := time.Now().UTC()
	queue := Queue{
		WaitingFor: WaitQuota, Position: queuePosition(queued, refused),
		Quota: failure.Params["quota"], Detail: failure.Error, NotBefore: now.Add(p.quotaPause),
	}

	ok, err := p.repo.Requeue(ctx, refused.ID, uuid.NewString(), failure.Error, queue)
	if err != nil || !ok {
		p.log.Warn("projector: quota refusal requeue", xlog.String("run", refused.ID.String()), xlog.Error("error", err))

		return true
	}

	p.log.Info("projector: the cloud refused the run's machines for a quota, back to the queue",
		xlog.String("run", refused.ID.String()), xlog.String("quota", failure.Params["quota"]),
		xlog.Int("refusals", refused.QuotaRefusals+1))

	return true
}

// queuePosition is the place a run takes among the tenant's queued runs,
// which the queue orders by creation.
func queuePosition(queued []Run, refused *Run) int {
	position := 1

	for i := range queued {
		created := queued[i].CreatedAt
		if created.Before(refused.CreatedAt) ||
			(created.Equal(refused.CreatedAt) && queued[i].ID.String() < refused.ID.String()) {
			position++
		}
	}

	return position
}

// publishFinished tells the webhooks a run ended; its slot and quota are
// free for the queue.
func (p *Projector) publishFinished(ctx context.Context, row *Run, status Status, reason string) {
	if p.publisher == nil {
		return
	}

	event := EventRunFinished

	switch status { //nolint:exhaustive // finish sees terminal statuses only
	case StatusFailed:
		event = EventRunFailed
	case StatusCancelled:
		event = EventRunCancelled
	}

	cur := row

	if stored, err := p.repo.ByID(ctx, row.ID); err == nil {
		cur = &stored
	}

	payload := map[string]any{
		"id": cur.ID, "name": cur.Label(), "test": cur.TestName(), "status": status, "status_reason": reason,
		"summary": cur.Summary, "tps": cur.TPS,
	}
	_ = p.publisher.Publish(ctx, row.TenantID, event, payload) // delivery is best-effort
}

// abandonCancel ends a run whose cancel Graphene did not acknowledge for
// the configured time: nobody is left to tear its stand down, so the
// server asks for the run's resources itself, drops the run's registry
// token and closes the run. The reason says only what the server did: a
// workflow still alive in Graphene can declare the resources again.
func (p *Projector) abandonCancel(ctx, sctx context.Context, row *Run) {
	reason := fmt.Sprintf("canceled by the server: the cancel was not acknowledged within %s", p.cancelTimeout)

	if err := p.graphene.DeleteRef(sctx, row.GrapheneRef()); err != nil {
		reason += "; the server could not delete its resources in Graphene: " + err.Error()
		p.log.Warn("projector: cancel nobody answered, resources",
			xlog.String("run", row.ID.String()), xlog.Error("error", err))
	} else {
		reason += "; the server deleted its resources in Graphene"
	}

	if row.Snapshot.Pack != nil {
		if err := p.pack.finish(ctx, sctx, row, &spec.PackResult{}); err != nil {
			p.log.Warn("projector: cancel nobody answered, pack finish",
				xlog.String("run", row.ID.String()), xlog.Error("error", err))
		}
	}

	now := time.Now().UTC()

	if err := p.repo.SetStatus(ctx, row.ID, StatusCancelled, PhaseDone, reason, nil, &now); err != nil {
		p.log.Warn("projector: cancel nobody answered, close",
			xlog.String("run", row.ID.String()), xlog.Error("error", err))

		return
	}

	p.publishFinished(ctx, row, StatusCancelled, reason)
}

func (p *Projector) finishPack(ctx, sctx context.Context, row *Run, status Status, raw json.RawMessage) error {
	var result spec.PackResult
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &result); err != nil {
			return fmt.Errorf("decode pack result: %w", err)
		}

		if err := p.pack.results.Record(ctx, row, &result); err != nil {
			return err
		}

		summary := row.Summary
		if status == StatusCompleted {
			summary.ProgressPct = 100
		}

		if err := p.repo.SetResult(ctx, row.ID, raw, summary, nil); err != nil {
			return err
		}
	}

	return p.pack.finish(ctx, sctx, row, &result)
}

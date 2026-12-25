package application

import (
	"context"
	"sync"
	"time"

	"github.com/gopherex/xlog"
)

/*
WORKERS: the background loops of the process, all under the shutdown
manager. Webhook dispatch leases its rows, so every replica runs it; every
other loop runs on the leader only (postgres.Leader), so a rolling update
overlaps two replicas without admitting, projecting or scheduling twice.
*/

const (
	webhookTick = 5 * time.Second
	quotaSweep  = 15 * time.Minute
	// leakGrace is how long a finished run's machines may take to go before
	// the sweep counts them as leaked.
	leakGrace     = 15 * time.Minute
	projectorTick = 3 * time.Second
	// queueTick re-checks queued runs; launches, finished runs and pushed
	// pipelines nudge the queue sooner.
	queueTick    = 15 * time.Second
	scheduleTick = 30 * time.Second
	// leaderRetry is how often a replica tries for the leadership and the
	// leader checks its session.
	leaderRetry = 5 * time.Second
	// leaderKey is the installation's advisory lock: "stroppy".
	leaderKey int64 = 0x7374726f707079
)

func (a *Application) startWorkers() {
	a.shutdown.Go(func(ctx context.Context) {
		a.services.Dispatcher.Run(ctx, webhookTick)
	})
	a.shutdown.Go(func(ctx context.Context) {
		a.leader.Lead(ctx, a.ledWorkers)
	})
}

// ledWorkers are the loops one replica runs at a time, until ctx ends (the
// shutdown or a lost leadership).
func (a *Application) ledWorkers(ctx context.Context) {
	var loops sync.WaitGroup

	loop := func(fn func(ctx context.Context)) {
		loops.Go(func() { fn(ctx) })
	}

	loop(func(ctx context.Context) {
		a.services.Projector.Run(ctx, projectorTick)
	})
	loop(func(ctx context.Context) {
		a.services.Runs.RunQueue(ctx, queueTick)
	})
	loop(func(ctx context.Context) {
		a.services.Schedules.Run(ctx, scheduleTick)
	})
	if a.cfg.Infra.Pipelines.Dir != "" {
		loop(func(ctx context.Context) {
			a.services.Pipelines.Run(ctx, a.cfg.Infra.Pipelines.Interval)
		})
	}

	loop(func(ctx context.Context) {
		recoverProviders := func(ctx context.Context) {
			if err := a.services.Providers.RecoverPending(ctx); err != nil {
				a.log.Ctx().Warn(ctx, "provider recovery failed", xlog.ErrorCause(err))
			}
			// Yandex profiles from before the profile network get one; their
			// queued runs wait for it (run queue: provider not configured).
			if err := a.services.Providers.UpgradeStale(ctx); err != nil {
				a.log.Ctx().Warn(ctx, "provider upgrade failed", xlog.ErrorCause(err))
			}
		}
		recoverProviders(ctx)
		every(ctx, 15*time.Second, recoverProviders)
	})

	if a.cfg.Infra.Archive.enabled() {
		loop(func(ctx context.Context) {
			every(ctx, a.cfg.Infra.Archive.Interval, a.keepTelemetry)
		})
	}

	loop(func(ctx context.Context) {
		every(ctx, quotaSweep, func(ctx context.Context) {
			if err := a.services.Providers.RefreshAllReady(ctx); err != nil {
				a.log.Ctx().Warn(ctx, "quota sweep failed", xlog.ErrorCause(err))
			}

			a.reportLeaks(ctx)
		})
	})

	loops.Wait()
}

// every runs fn on a ticker until ctx ends (first run after one interval).
func every(ctx context.Context, interval time.Duration, fn func(ctx context.Context)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn(ctx)
		}
	}
}

// reportLeaks logs every run whose cloud machines outlived it: they cost
// money and nothing else would show them. The tenants see the same list
// in the console (GET /t/{slug}/leaks).
func (a *Application) reportLeaks(ctx context.Context) {
	found, err := a.services.Leaks.Find(ctx)
	if err != nil {
		a.log.Ctx().Warn(ctx, "leak sweep failed", xlog.ErrorCause(err))

		return
	}

	for i := range found {
		leak := &found[i]
		a.log.Ctx().Warn(ctx, "cloud machines outlived their run",
			xlog.String("tenant_id", leak.TenantID.String()), xlog.String("run", leak.Run),
			xlog.String("reason", string(leak.Reason)), xlog.Int("machines", len(leak.Machines)))
	}
}

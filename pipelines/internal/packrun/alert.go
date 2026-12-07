package packrun

import (
	"time"

	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const RunAlert = "run.alert"

type alertHold struct {
	since time.Time
	fired bool
}

func (hold *alertHold) observe(now time.Time, violating bool, duration time.Duration) bool {
	if hold.fired {
		return false
	}

	if !violating {
		hold.since = time.Time{}

		return false
	}

	if hold.since.IsZero() {
		hold.since = now
	}

	if now.Sub(hold.since) < duration {
		return false
	}

	hold.fired = true

	return true
}

func alertQuery(alert *abi.Alert) string {
	if alert.Measure == nil {
		return ""
	}

	series := sourceOf(alert.Measure.Series)
	if series == "" {
		return ""
	}

	if alert.Above != nil {
		return "max(" + series + ")"
	}

	return "min(" + series + ")"
}

func (r *run) armAlerts(ctx pipeline.Context, cancelRun func()) {
	declared := r.loaded.test.Test.Alerts
	if len(declared) == 0 || r.metrics == "" {
		return
	}

	workflow.Go(ctx.Context, func(gctx workflow.Context) {
		holds := make([]alertHold, len(declared))

		queries := make([]string, len(declared))
		for i, alert := range declared {
			queries[i] = alertQuery(alert)
		}

		for workflow.Sleep(gctx, r.in.Limits.ProgressInterval()) == nil {
			for i, alert := range declared {
				if holds[i].fired || queries[i] == "" {
					continue
				}

				value, ok := r.metric(gctx, queries[i])
				if gctx.Err() != nil {
					return
				}

				violated := ok && ((alert.Above != nil && value > *alert.Above) || (alert.Below != nil && value < *alert.Below))
				if holds[i].observe(workflow.Now(gctx), violated, alert.Hold) &&
					r.recordAlert(pipeline.Context{Context: gctx}, alert, value) {
					cancelRun()

					return
				}
			}
		}
	})
}

func (r *run) recordAlert(ctx pipeline.Context, alert *abi.Alert, value float64) bool {
	hit := spec.AlertHit{
		Key: alert.Key, Step: r.st.currentStep(), Value: value, Level: alert.Level, At: workflow.Now(ctx.Context),
	}
	r.st.mu.Lock()
	r.st.alerts = append(r.st.alerts, hit)
	r.st.mu.Unlock()
	events.Emit(ctx, RunAlert, events.Payload{
		"key": hit.Key, "step": hit.Step, "value": hit.Value, "level": hit.Level, "at": hit.At,
	})

	if alert.Level == "fail" && r.failure == nil {
		r.failure = &FailureError{Failure: &spec.Failure{Type: spec.FailureTest, Key: alert.Key, Step: hit.Step}}
		r.loaded.test.Thread.Cancel("alert threshold")

		return true
	}

	return false
}

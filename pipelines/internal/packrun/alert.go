package packrun

import (
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const RunAlert = "run.alert"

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

// armAlerts watches the test's alerts, each in one activity that asks
// Victoria until the measure breaks its bound for the hold; the alert is
// then recorded once. A measure that behaves costs the run's history nothing.
func (r *run) armAlerts(ctx pipeline.Context, cancelRun func()) {
	declared := r.loaded.test.Test.Alerts
	if len(declared) == 0 || r.metrics == "" {
		return
	}

	for _, alert := range declared {
		query := alertQuery(alert)
		if query == "" {
			continue
		}

		workflow.Go(ctx.Context, func(gctx workflow.Context) {
			result, waited := r.awaitMetric(gctx, query, alert.Above, alert.Below, alert.Hold, 0)
			if !waited {
				return
			}

			if r.recordAlert(pipeline.Context{Context: gctx}, alert, result.Value) {
				cancelRun()
			}
		})
	}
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

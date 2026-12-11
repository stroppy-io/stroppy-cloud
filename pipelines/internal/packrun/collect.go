package packrun

import (
	"errors"
	"fmt"
	"time"

	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

var errCollectShape = errors.New("result aggregate has no supported source or window")

const aggregateMaxSamples = 1024

func aggregateQuery(aggregate, expr string, gap time.Duration) string {
	if expr == "" || gap <= 0 {
		return ""
	}

	step := max(time.Second, gap/aggregateMaxSamples)
	window := fmt.Sprintf("(%s)[%dms:%dms]", expr, max(1, gap.Milliseconds()), step.Milliseconds())

	switch aggregate {
	case "avg", "min", "max", "last":
		return aggregate + "_over_time(" + window + ")"
	case "p50", "p95", "p99":
		return "quantile_over_time(0." + aggregate[1:] + "," + window + ")"
	default:
		return ""
	}
}

// collectMeasures computes every measure's result over each finished
// window of its step: a step that ran several times has a result per run.
func (r *run) collectMeasures(ctx pipeline.Context) error {
	steps := r.st.result().Steps

	for i := range steps {
		if steps[i].TimedOut || !steps[i].FinishedAt.After(steps[i].StartedAt) {
			continue
		}

		for _, measure := range r.loaded.test.Test.Measures {
			if measure.Result == nil || measure.Result.Over == nil || measure.Result.Over.Key != steps[i].Key {
				continue
			}

			if err := r.collectMeasure(ctx, measure, steps[i]); err != nil {
				return err
			}
		}
	}

	return nil
}

func (r *run) collectMeasure(ctx pipeline.Context, measure *abi.Measure, step spec.StepWindow) error {
	query := aggregateQuery(measure.Result.Fn, sourceOf(measure.Series), step.FinishedAt.Sub(step.StartedAt))
	if query == "" {
		return fmt.Errorf("measure %s: %w", measure.Key, errCollectShape)
	}

	if r.metrics == "" {
		return platform(spec.FailMetrics, ErrNoVictoria, step.Key, nil)
	}

	var answer activities.MetricQueryResult

	actx := workflow.WithActivityOptions(ctx.Context, runQueue(ctx, probeTimeout))

	err := workflow.ExecuteActivity(actx, activities.NameMetricQuery, activities.MetricQueryRequest{
		URL: r.metrics, Query: query, Labels: r.runLabels(), At: step.FinishedAt,
	}).Get(ctx.Context, &answer)
	if err != nil {
		return platform(spec.FailMetrics, err, step.Key, map[string]string{"measure": measure.Key})
	}

	r.st.mu.Lock()
	defer r.st.mu.Unlock()

	for _, sample := range answer.Samples {
		if r.st.records >= r.st.maxRows {
			break
		}

		labels := make(map[string]string, len(measure.By))
		for _, key := range measure.By {
			if val, found := sample.Metric[key]; found {
				labels[key] = val
			}
		}

		r.st.rows = append(r.st.rows, spec.Row{
			Measure: measure.Key, Value: sample.Value, Labels: labels, Step: step.Key, Run: step.Name, At: step.FinishedAt,
		})
		r.st.records++
	}

	return nil
}

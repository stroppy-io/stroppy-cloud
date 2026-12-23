package packrun

import (
	"strings"
	"testing"
	"time"

	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// windowsSrc runs one tool twice under named windows of one step, then a
// background job whose window is split by the tool's own signal.
const windowsSrc = `
load("stroppy/std@v0/stroppy.star", "stroppy")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = seconds(10))
s_load = step("load")
s_measure = step("measure")
tps = measure("tps", unit = "reqps", better = "higher")
report = file("report")
broken = failure("broken", params = ["check"])
def stand(i, env):
    db = role("db", count = 1)
    svc = service("svc", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"])
    return [db, svc, link(db, svc)]
def run(ctx, i, st):
    for vus in [8, 16]:
        ctx.container(st.db.first(), "ghcr.io/stroppy-io/tool:1", args = [str(vus)], step = s_run, name = "vus%d" % vus)
        ctx.record({tps: vus * 10.0})
        ctx.save(report, {"vus": vus})
    job = ctx.start(st.db.first(), "ghcr.io/stroppy-io/tool:1", args = ["phases"],
                    step = [s_load, at(metric("phase_workload"), s_measure)], name = "phased")
    ctx.wait.done(job)
    ctx.fail(broken, check = "after")
x = test("acme/x", "0.1.0", inputs = [warehouses], stand = stand, steps = [s_run, s_load, s_measure], measures = [tps], files = [report], failures = [broken], run = run)
`

// A window a metric opens is a metric condition: with no Victoria the run
// fails as the step opens, not at the limit of a step whose next window
// polls a query nobody can answer.
func TestSimulatedPhasedStepWithoutVictoria(t *testing.T) {
	t.Parallel()

	closure := mountClosure("0.1.0", windowsSrc)
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})

	input := simInput(digest, "0.1.0")
	input.MetricsURL = ""

	result, _ := s.execute(t, input, nil)

	failure := typedFailure(t, result)
	require.Equal(t, spec.FailurePlatform, failure.Type)
	require.Equal(t, spec.FailMetrics, failure.Key)
	require.Equal(t, "load", failure.Step)
}

func TestSimulatedWindows(t *testing.T) {
	t.Parallel()

	closure := mountClosure("0.1.0", windowsSrc)
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})

	// The signal turns positive one ask after the wait for it starts; the
	// phased job ends after the signal was seen.
	pipelinetest.Handle1(s.w, activities.NameMetricAwait,
		func(ctx workflow.Context, _ activities.MetricAwaitRequest) (activities.MetricAwaitResult, error) {
			_ = workflow.Sleep(ctx, time.Second)

			return activities.MetricAwaitResult{Value: 1, Held: true}, nil
		})

	// The wait asks Victoria from inside its activity: the run's own code
	// never polls the signal, so its history holds no poll.
	polls := 0
	pipelinetest.Handle1(s.w, activities.NameMetricQuery,
		func(_ workflow.Context, req activities.MetricQueryRequest) (activities.MetricQueryResult, error) {
			if strings.Contains(req.Query, "phase_workload") {
				polls++
			}

			return activities.MetricQueryResult{}, nil
		})
	pipelinetest.Handle1(s.w, "docker.job", func(ctx workflow.Context, job dockerlib.JobSpec) (dockerlib.JobReport, error) {
		if len(job.Config.Cmd) > 0 && job.Config.Cmd[0] == "phases" {
			_ = workflow.Sleep(ctx, 3*time.Second)
		}

		return dockerlib.JobReport{}, nil
	})

	result, _ := s.execute(t, simInput(digest, "0.1.0"), nil)

	type window struct{ key, name string }
	var got []window
	for _, step := range result.Steps {
		got = append(got, window{step.Key, step.Name})
		require.False(t, step.FinishedAt.Before(step.StartedAt), step.Key)
	}

	require.Equal(t, []window{{"run", "vus8"}, {"run", "vus16"}, {"load", "phased"}, {"measure", "phased"}}, got)
	require.Zero(t, polls, "a signal is waited for in one activity, not polled from the workflow")
	require.Equal(t, result.Steps[2].FinishedAt, result.Steps[3].StartedAt, "the signal closes load as it opens measure")

	// A record after a window belongs to it: the run's name tags the value.
	var runs []string
	for _, row := range result.Rows {
		if row.Measure == "tps" {
			runs = append(runs, row.Run)
		}
	}

	require.Equal(t, []string{"vus8", "vus16"}, runs)

	// A file saved in a window is the run's own: one per run, apart.
	type saved struct{ key, run, name string }
	var files []saved
	for _, f := range result.Files {
		files = append(files, saved{f.Key, f.Run, f.Name})
	}

	require.Equal(t, []saved{
		{"report", "vus8", spec.ArtifactName(simRunID, "report-vus8")},
		{"report", "vus16", spec.ArtifactName(simRunID, "report-vus16")},
	}, files)

	// A failure after the last window is placed at it.
	require.NotNil(t, result.Failure)
	require.Equal(t, "measure", result.Failure.Step)
	require.Equal(t, spec.FailureTest, result.Failure.Type)
}

// plannedSrc runs one step twice: the first run's plan is the action's own,
// the second outlives the step's plan many times over.
const plannedSrc = `
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = seconds(10))
def stand(i, env):
    return [role("db", count = 1)]
def run(ctx, i, st):
    ctx.container(st.db.first(), "ghcr.io/stroppy-io/tool:1", args = ["short"], step = s_run, name = "a",
                  expected = minutes(5))
    ctx.container(st.db.first(), "ghcr.io/stroppy-io/tool:1", args = ["long"], step = s_run, name = "b")
x = test("acme/x", "0.1.0", inputs = [warehouses], stand = stand, steps = [s_run], run = run)
`

// A plan is an estimate, never a limit: a step that runs far longer than
// planned (a TPC-DS sequence takes days at a large scale) runs to its end.
// The run's own bound is the only one.
func TestSimulatedActionOutlivesItsPlan(t *testing.T) {
	t.Parallel()

	closure := mountClosure("0.1.0", plannedSrc)
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})
	pipelinetest.Handle1(s.w, "docker.job", func(ctx workflow.Context, job dockerlib.JobSpec) (dockerlib.JobReport, error) {
		if len(job.Config.Cmd) > 0 && job.Config.Cmd[0] == "long" {
			_ = workflow.Sleep(ctx, 30*time.Minute)
		}

		return dockerlib.JobReport{}, nil
	})

	result, _ := s.execute(t, simInput(digest, "0.1.0"), nil)

	require.Len(t, result.Steps, 2)
	require.Equal(t, int64(5*60*1000), result.Steps[0].ExpectedMS, "the action's plan wins over the step's")
	require.Equal(t, int64(10*1000), result.Steps[1].ExpectedMS, "without one the step's plan holds")
	require.False(t, result.Steps[1].TimedOut, "a plan is no limit")
	require.Equal(t, 30*time.Minute, result.Steps[1].FinishedAt.Sub(result.Steps[1].StartedAt))
	require.Nil(t, result.Failure)
}

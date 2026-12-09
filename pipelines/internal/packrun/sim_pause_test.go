package packrun

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// progressStep is a step with a planned duration and a progress metric: the
// step the pause scenarios run, so that both its clock and its polling
// have something to resume.
const progressStep = `s_run = step("run", expected = seconds(30), progress = progress(ratio = metric("share_done")))`

// After a pause the step goes on as if the operator's time were not its
// own: the progress is polled again, and the clock runs from what was left
// of the limit.
func TestSimulatedPackRunAfterAPause(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		body  string
		check func(t *testing.T, s *sim, result spec.PackResult, werr error)
	}{
		{
			name: "progress resumes after a pause",
			body: `    ctx.step(s_run)
    ctx.pause(reason = "operator look")
    ctx.sleep(d = seconds(40))`,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()

				require.NoError(t, werr)
				require.True(t, before(s.events, RunContinued, RunProgress), "polled after the resume: %v", s.events)
				require.False(t, result.Steps[0].TimedOut)
			},
		},
		{
			// The limit is 30 s x 1.5 + 60 s: a sleep past it after the
			// resume is the step's timeout, not the pause's.
			name: "the step clock resumes after a pause",
			body: `    ctx.step(s_run)
    ctx.pause(reason = "operator look")
    ctx.sleep(d = minutes(3))`,
			check: func(t *testing.T, _ *sim, result spec.PackResult, werr error) {
				t.Helper()

				failure := typedFailure(t, result)
				require.Equal(t, spec.FailureTimeout, failure.Type)
				require.Equal(t, spec.FailStepTimeout, failure.Key)
				require.Equal(t, "run", failure.Step)
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			closure := packOf(t, "0.1.0-rc.1", c.body, progressStep)
			digest, err := closure.Digest()
			require.NoError(t, err)

			s := newSim(t, closure, packruntest.Options{Metric: func(string) (float64, bool) { return 0.5, true }})
			in := simInput(digest, "0.1.0-rc.1")

			result, werr := s.execute(t, in, func(env *testsuite.TestWorkflowEnvironment) {
				env.RegisterDelayedCallback(func() { env.SignalWorkflow(continueSignal, nil) }, 10*time.Minute)
			})
			c.check(t, s, result, werr)
		})
	}
}

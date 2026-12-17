package packrun

import (
	"fmt"
	"time"

	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.starlark.net/starlark"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// windows are the windows one action carries (step = ...): the first opens
// with the action, every next one on its signal, each closing the one
// before; the last closes with the action.
type windows struct {
	run    *run
	phases []decl.Phase
	// expected are the phases' planned durations, evaluated on the run's
	// thread when the action starts: a signal opens a phase off that thread.
	expected []time.Duration
	name     string
	// current is the open window's index in the state (-1: none) and its
	// phase; watch stops the signal watcher.
	current int
	phase   int
	watch   func()
	// action is the context the action's own work runs in (a container's
	// pull and job); stopAction cancels it when the action ends.
	action     pipeline.Context
	stopAction func()
}

// openWindows opens the first window of an action's step = argument; an
// action without one carries no window.
func (r *run) openWindows(
	thread *starlark.Thread, frame *threadFrame, args map[string]starlark.Value,
) (*windows, error) {
	phases, err := decl.PhasesOf(args["step"], args["expected"])
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrActivity, err)
	}

	name, _ := starlark.AsString(args[wordName])
	set := &windows{run: r, phases: phases, name: name, current: -1, expected: make([]time.Duration, len(phases))}

	for i, phase := range phases {
		if own, isDuration := builtins.AsDuration(phase.Expected); isDuration {
			set.expected[i] = own

			continue
		}

		if set.expected[i], err = r.expectedOf(thread, phase.Step); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}
	}

	// A window a metric opens is a metric condition: without Victoria it
	// would poll a query nobody answers until the run's bound.
	if len(phases) > 1 && r.metrics == "" {
		return nil, platform(spec.FailMetrics, ErrNoVictoria, phases[0].Step.Key(), nil)
	}

	actx, stopAction := workflow.WithCancel(frame.ctx.Context)
	set.action, set.stopAction = pipeline.Context{Context: actx}, stopAction

	if len(phases) == 0 {
		return set, nil
	}

	set.enter(frame.ctx, 0)

	if len(phases) > 1 {
		set.watchSignals(frame.ctx)
	}

	return set, nil
}

// enter closes the open window and opens the phase's. A window has no
// limit: its plan is an estimate, and a step may rightly run for days; the
// run's own bound is the only one.
func (w *windows) enter(ctx pipeline.Context, phase int) {
	w.leave(ctx)

	step, expected := w.phases[phase].Step, w.expected[phase]
	ratio, activities := w.run.progressOf(step)
	index, window := w.run.st.openWindow(step.Key(), w.name, expected, ratio, activities)
	w.current, w.phase = index, phase

	events.Emit(ctx, StepStarted, stepPayload(window))
}

// leave closes the open window, if any.
func (w *windows) leave(ctx pipeline.Context) {
	if w.current < 0 {
		return
	}

	if closed, ok := w.run.st.closeWindow(w.current); ok {
		events.Emit(ctx, StepFinished, stepPayload(closed))
	}

	w.current = -1
}

// close ends the action's windows: the watcher stops, the open one closes.
func (w *windows) close(ctx pipeline.Context) {
	if w.watch != nil {
		w.watch()
		w.watch = nil
	}

	w.leave(ctx)

	if w.stopAction != nil {
		w.stopAction()
		w.stopAction = nil
	}
}

// watchSignals opens every next phase when its source turns positive. The
// wait is one activity that asks Victoria itself: a signal that is long in
// coming costs the run's history nothing while it waits.
func (w *windows) watchSignals(ctx pipeline.Context) {
	wctx, cancel := workflow.WithCancel(ctx.Context)
	w.watch = cancel

	workflow.Go(wctx, func(gctx workflow.Context) {
		inner := pipeline.Context{Context: gctx}

		for next := 1; next < len(w.phases); next++ {
			// A signal is positive above zero.
			if _, arrived := w.run.awaitMetric(gctx, sourceOf(w.phases[next].When), threshold(0), nil, 0, 0); !arrived {
				return
			}

			w.enter(inner, next)
		}
	})
}

// progressOf is a step's progress as Victoria tells it: the expression whose
// value is the step's share of work and the one counting its activities.
// The server reads them while the step is open; a run without Victoria has
// none to read.
func (r *run) progressOf(step *builtins.Object) (string, string) {
	if r.metrics == "" {
		return "", ""
	}

	declared, ok := builtins.AsPayload[*abi.Step](step)
	if !ok || declared.Progress == nil {
		return "", ""
	}

	return sourceOf(declared.Progress.Ratio), sourceOf(declared.Progress.Activities)
}

// expectedOf is a step's planned duration: a duration, or a function of
// the inputs evaluated on the thread.
func (r *run) expectedOf(thread *starlark.Thread, step *builtins.Object) (time.Duration, error) {
	declared, ok := builtins.AsPayload[*abi.Step](step)
	if !ok || declared.Expected == nil {
		return 0, nil
	}

	if d, isDuration := builtins.AsDuration(declared.Expected); isDuration {
		return d, nil
	}

	value, err := starlark.Call(thread, declared.Expected, starlark.Tuple{r.loaded.test.Inputs}, nil)
	if err != nil {
		return 0, fmt.Errorf("step %q: expected: %w", declared.Key, err)
	}

	d, isDuration := builtins.AsDuration(value)
	if !isDuration {
		return 0, fmt.Errorf("step %q: expected: got %s, %w", declared.Key, value.Type(), ErrWantDuration)
	}

	return d, nil
}

// closeWindows ends every window still open at the end of run().
func (r *run) closeWindows(ctx pipeline.Context) {
	closed := r.st.closeAll()

	for i := range closed {
		events.Emit(ctx, StepFinished, stepPayload(closed[i]))
	}
}

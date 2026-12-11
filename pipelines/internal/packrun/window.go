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
	// phase; stop ends its clock and progress, watch the signal watcher.
	current int
	phase   int
	stop    func()
	watch   func()
	// limit stops the action's own timeout; limitKey is its deadline's key.
	limit    func()
	limitKey int
	// action is the context the action's own work runs in (a container's
	// pull and job); stopAction cancels it when a limit runs out, so the
	// work stops at once instead of ending in its own time.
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
	// would poll a query nobody answers until the step's limit.
	if len(phases) > 1 && r.metrics == "" {
		return nil, platform(spec.FailMetrics, ErrNoVictoria, phases[0].Step.Key(), nil)
	}

	actx, stopAction := workflow.WithCancel(frame.ctx.Context)
	set.action, set.stopAction = pipeline.Context{Context: actx}, stopAction

	if len(phases) == 0 {
		return set, nil
	}

	set.enter(thread, frame.ctx, 0)

	if timeout, isDuration := builtins.AsDuration(args["timeout"]); isDuration && timeout > 0 {
		set.armTimeout(thread, frame.ctx, timeout)
	}

	if len(phases) > 1 {
		set.watchSignals(thread, frame.ctx)
	}

	return set, nil
}

// enter closes the open window and opens the phase's.
func (w *windows) enter(thread *starlark.Thread, ctx pipeline.Context, phase int) {
	w.leave(ctx)

	step, expected := w.phases[phase].Step, w.expected[phase]
	index, window := w.run.st.openWindow(step.Key(), w.name, expected)
	w.current, w.phase = index, phase

	events.Emit(ctx, StepStarted, stepPayload(window))

	tctx, cancel := workflow.WithCancel(ctx.Context)
	w.stop = cancel

	w.run.armLimit(tctx, thread, index, step.Key(), expected, w.stopAction)
	w.run.armProgress(tctx, step, window)
}

// leave closes the open window, if any.
func (w *windows) leave(ctx pipeline.Context) {
	if w.current < 0 {
		return
	}

	w.stop()
	w.run.clearDeadline(w.current)

	if closed, ok := w.run.st.closeWindow(w.current); ok {
		events.Emit(ctx, StepFinished, stepPayload(closed))
	}

	w.current = -1
}

// close ends the action's windows: the watcher and the action's limit
// stop, the open one closes.
func (w *windows) close(ctx pipeline.Context) {
	if w.watch != nil {
		w.watch()
		w.watch = nil
	}

	if w.limit != nil {
		w.limit()
		w.limit = nil
		w.run.clearDeadline(w.limitKey)
	}

	w.leave(ctx)

	if w.stopAction != nil {
		w.stopAction()
		w.stopAction = nil
	}
}

// armTimeout bounds the whole action: past the timeout the open window
// times out, the action is canceled and the run's thread is canceled, as a
// step's own limit does.
func (w *windows) armTimeout(thread *starlark.Thread, ctx pipeline.Context, timeout time.Duration) {
	lctx, cancel := workflow.WithCancel(ctx.Context)
	w.limit = cancel
	// The action's limit sits among the windows' under a key no window has.
	w.limitKey = -1 - w.current
	w.run.deadlines[w.limitKey] = workflow.Now(lctx).Add(timeout)

	workflow.Go(lctx, func(gctx workflow.Context) {
		if workflow.Sleep(gctx, timeout) != nil {
			return
		}

		w.run.timedOut = w.phases[w.phase].Key()
		if closed, ok := w.run.st.timedOut(w.current); ok {
			events.Emit(pipeline.Context{Context: gctx}, StepFinished, stepPayload(closed))
		}

		w.stopAction()
		thread.Cancel("action timeout")
	})
}

// watchSignals opens every next phase when its source turns positive.
func (w *windows) watchSignals(thread *starlark.Thread, ctx pipeline.Context) {
	wctx, cancel := workflow.WithCancel(ctx.Context)
	w.watch = cancel

	workflow.Go(wctx, func(gctx workflow.Context) {
		inner := pipeline.Context{Context: gctx}

		for next := 1; next < len(w.phases); {
			if workflow.Sleep(gctx, untilInterval) != nil {
				return
			}

			value, found := w.run.metric(gctx, sourceOf(w.phases[next].When))
			if !found || value <= 0 {
				continue
			}

			w.enter(thread, inner, next)
			next++
		}
	})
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

// armLimit starts a window's clock: past its limit the action is canceled,
// the run's thread is canceled and the run ends in a timeout failure at that
// step. A step without an expected duration is bounded by the run alone.
func (r *run) armLimit(
	ctx workflow.Context, thread *starlark.Thread, index int, key string, expected time.Duration, stopAction func(),
) {
	limit := r.in.Limits.StepLimit(expected)
	if limit <= 0 {
		return
	}

	r.deadlines[index] = workflow.Now(ctx).Add(limit)

	workflow.Go(ctx, func(gctx workflow.Context) {
		if workflow.Sleep(gctx, limit) != nil {
			return
		}

		r.timedOut = key
		if closed, ok := r.st.timedOut(index); ok {
			events.Emit(pipeline.Context{Context: gctx}, StepFinished, stepPayload(closed))
		}

		stopAction()
		thread.Cancel("step timeout")
	})
}

// clearDeadline forgets a closed window's limit.
func (r *run) clearDeadline(index int) { delete(r.deadlines, index) }

// deadline is the earliest limit of the open windows (zero: none).
func (r *run) deadline() time.Time {
	var earliest time.Time

	for _, at := range r.deadlines {
		if earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
	}

	return earliest
}

// armProgress polls a window's share and activities from Victoria while
// it is open; a step without progress, or a run without Victoria, has none.
func (r *run) armProgress(ctx workflow.Context, step *builtins.Object, window spec.StepWindow) {
	declared, ok := builtins.AsPayload[*abi.Step](step)
	if !ok || declared.Progress == nil || r.metrics == "" {
		return
	}

	ratio, activityQuery := sourceOf(declared.Progress.Ratio), sourceOf(declared.Progress.Activities)
	if ratio == "" && activityQuery == "" {
		return
	}

	workflow.Go(ctx, func(gctx workflow.Context) {
		for {
			if workflow.Sleep(gctx, r.in.Limits.ProgressInterval()) != nil {
				return
			}

			progress := map[string]any{wordStep: window.Key, wordName: window.Name}

			if value, found := r.metric(gctx, ratio); found {
				progress["ratio"] = value
			}

			if value, found := r.metric(gctx, activityQuery); found {
				progress["activities"] = value
			}

			events.Emit(pipeline.Context{Context: gctx}, RunProgress, events.Payload(progress))
		}
	})
}

// closeWindows ends every window still open at the end of run().
func (r *run) closeWindows(ctx pipeline.Context) {
	for _, closed := range r.st.closeAll() {
		events.Emit(ctx, StepFinished, stepPayload(closed))
	}

	r.deadlines = map[int]time.Time{}
}

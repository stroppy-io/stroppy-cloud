package packrun

import (
	"errors"
	"regexp"
	"strconv"

	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.starlark.net/starlark"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// workload is the test's own phase: run(ctx, i, st) on the run's thread,
// every ctx primitive acting through the run.
func (r *run) workload(ctx pipeline.Context) error {
	return r.phase(ctx, PhaseWorkload, func() error {
		r.armNoise(ctx)

		workloadContext, cancel := workflow.WithCancel(ctx.Context)
		defer cancel()

		frame := pipeline.Context{Context: workloadContext}
		r.armAlerts(frame, cancel)

		thread := r.loaded.test.Thread
		thread.SetLocal(frameKey, &threadFrame{run: r, ctx: frame})

		registry := abi.NewRegistry(abi.Modules(), provider.Modules())

		module, err := builtins.Module(registry, r.impls(), abi.ModCtx)
		if err != nil {
			return packageFailure(err)
		}

		_, err = starlark.Call(
			thread,
			r.loaded.test.Test.Run,
			starlark.Tuple{module["ctx"], r.loaded.test.Inputs, r.bound.St},
			nil,
		)
		r.stopNoise()
		r.closeWindows(ctx)

		return r.outcomeOf(err)
	})
}

// outcomeOf maps the end of run() to the run's failure: the step whose
// limit ran out, ctx.fail's own (typed by the package), or a package
// error at its place in Starlark.
func (r *run) outcomeOf(err error) error {
	if r.failure != nil && r.ctx.Err() == nil {
		return r.failure
	}

	if err == nil {
		return nil
	}

	// The run's own cancellation is the run's end, not a failure of the
	// test's code: it goes back as it came, and Temporal closes the run
	// canceled.
	if r.ctx.Err() != nil {
		return r.cancellation(err)
	}

	// A step past its limit canceled its own action, and that ends with a
	// canceled error: it is the step's timeout, a failure, not the run's.
	if r.timedOut != "" {
		return &FailureError{Failure: failure(spec.FailureTimeout, spec.FailStepTimeout, err, nil, r.timedOut)}
	}

	if canceled := r.cancellation(err); canceled != nil {
		return canceled
	}

	// A ctx primitive that ended on a platform failure keeps its type and
	// key: Starlark only carries the error out of run().
	var typed *FailureError
	if errors.As(err, &typed) {
		return typed
	}

	return packageFailure(err)
}

// packageFailure is a failure of the package's code: the message with the
// place in Starlark the error's first frame names.
func packageFailure(err error) *FailureError {
	result := failure(spec.FailurePackage, spec.FailEval, err, nil, "")
	result.Position = innermost(err)

	return &FailureError{Failure: result}
}

// framePlace is a backtrace frame: file:line:col.
var framePlace = regexp.MustCompile(`\s*(\S+):(\d+):(\d+): in \S+`)

// innermost is the place of a Starlark error's innermost frame (the last
// one its backtrace names), zero when there is none.
func innermost(err error) spec.Position {
	var evalErr *starlark.EvalError
	if !errors.As(err, &evalErr) {
		return spec.Position{}
	}

	frames := framePlace.FindAllStringSubmatch(evalErr.Backtrace(), -1)
	if len(frames) == 0 {
		return spec.Position{}
	}

	frame := frames[len(frames)-1]
	line, _ := strconv.Atoi(frame[2])
	col, _ := strconv.Atoi(frame[3])

	return spec.Position{File: frame[1], Line: line, Col: col}
}

// collect freezes recorded and telemetry-derived measurements.
func (r *run) collect(ctx pipeline.Context) error {
	return r.phase(ctx, PhaseCollecting, func() error {
		if err := r.collectMeasures(ctx); err != nil {
			return err
		}

		result := r.result()
		events.Emit(ctx, PlatformCollect, events.Payload{"rows": len(result.Rows), "files": len(result.Files)})
		events.Emit(
			ctx,
			events.ResultPublished,
			events.Payload{"rows": len(result.Rows), "files": len(result.Files), "steps": len(result.Steps)},
		)

		return nil
	})
}

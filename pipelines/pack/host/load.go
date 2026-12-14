package host

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Errors of loading a package for a run.
var (
	// ErrLoadFailed is a package that did not evaluate: the LoadError's
	// diagnostics say where.
	ErrLoadFailed = errors.New("the package did not load")
	// ErrNoSuchTest is a test key the package does not export.
	ErrNoSuchTest = errors.New("no such test")
)

// Loaded is a package loaded for a run (the pipeline interpreter's): the
// test with its live functions — stand, can_start, run — and the inputs
// record of the run's values. The publication pass reads manifests; a run
// calls the functions.
type Loaded struct {
	Manifest *abi.Manifest
	Test     *abi.Test
	Inputs   starlark.Value
	// Thread is the one the test's functions run on: the run's context
	// cancels it and the limits bound it.
	Thread *starlark.Thread
	stop   func()
}

// Stop ends the run thread's limits and context watch.
func (l *Loaded) Stop() { l.stop() }

// StandRefusalError is a stand function's `fail`: the package refuses the launch
// itself, and Cause is what it says, in its own words.
type StandRefusalError struct{ Cause string }

func (e *StandRefusalError) Error() string { return "the stand refuses the launch: " + e.Cause }

// LoadError is a package that did not load, with its diagnostics.
type LoadError struct {
	Diagnostics []check.Diagnostic
}

func (e *LoadError) Error() string {
	msgs := make([]string, 0, len(e.Diagnostics))
	for _, diag := range e.Diagnostics {
		msgs = append(msgs, diag.String())
	}

	return ErrLoadFailed.Error() + ": " + strings.Join(msgs, "; ")
}

// Unwrap is the sentinel the load failed with.
func (e *LoadError) Unwrap() error { return ErrLoadFailed }

// traceback opens the call stack an evaluation error's diagnostic ends with.
const traceback = " (Traceback (most recent call last)"

// failedToEvaluate is the diagnostic of a file the host could not evaluate.
func failedToEvaluate(diag check.Diagnostic) bool { return diag.Code == check.CodeEvalFailed }

// Summary is the failure as a launch is told of it: every diagnostic at its
// position, without the call stacks a package author reads in the editor.
func (e *LoadError) Summary() string {
	msgs := make([]string, 0, len(e.Diagnostics))

	for _, diag := range e.Diagnostics {
		message, _, _ := strings.Cut(diag.Message, traceback)
		msgs = append(msgs, fmt.Sprintf("%s:%d:%d: %s: %s", diag.File, diag.Line, diag.Col, diag.Code, message))
	}

	return "the package did not evaluate: " + strings.Join(msgs, "; ")
}

// Load evaluates the package of a closure and returns the test named by
// key, with the inputs record built from plain values (the launch form's
// JSON). The stand is evaluated once on the reference profile — what does
// not evaluate there does not run anywhere; the run binds it itself.
func (h *Host) Load(
	ctx context.Context, closure Closure, pkg version.Module, key string, values map[string]any,
) (*Loaded, error) {
	h.reset()

	if err := validateClosure(closure); err != nil {
		return nil, err
	}

	res := &EvalResult{Stands: map[string]map[string]any{}}

	manifest, ok := h.evalPack(ctx, closure, pkg, res)
	if !ok {
		return nil, &LoadError{Diagnostics: res.Diagnostics}
	}

	mod := closure[pkg.String()]
	if mod == nil || mod.Version.String() != manifest.Version {
		return nil, fmt.Errorf("%w: the manifest's version differs from the closure's", ErrLoadFailed)
	}

	_, diags := readLocales(manifest, mod.Files)
	res.Diagnostics = append(res.Diagnostics, diags...)

	tests, thread, err := h.evalExports(ctx, closure, pkg, manifest, res)
	if err != nil {
		return nil, err
	}

	var test *abi.Test

	for _, candidate := range tests {
		if candidate.Key == key {
			test = candidate
		}
	}

	if test == nil {
		// An export that did not evaluate leaves no test to find: a launch
		// is told why the file failed, as any other load failure is.
		if slices.ContainsFunc(res.Diagnostics, failedToEvaluate) {
			return nil, &LoadError{Diagnostics: res.Diagnostics}
		}

		return nil, fmt.Errorf("%w %q in %s", ErrNoSuchTest, key, pkg)
	}

	inputs, err := decl.InputsFrom(test, values)
	if err != nil {
		return nil, fmt.Errorf("%w: inputs: %w", ErrLoadFailed, err)
	}

	h.standOf(thread, test, inputs, res)

	if res.refused != "" {
		return nil, &StandRefusalError{Cause: res.refused}
	}

	if hasErrors(res.Diagnostics) {
		return nil, &LoadError{Diagnostics: res.Diagnostics}
	}

	run, stop, err := h.thread(ctx, "run", closure, nil)
	if err != nil {
		return nil, err
	}

	return &Loaded{Manifest: manifest, Test: test, Inputs: inputs, Thread: run, stop: stop}, nil
}

// hasErrors tells whether any diagnostic is an error (warnings load).
func hasErrors(diags []check.Diagnostic) bool {
	for _, diag := range diags {
		if diag.Severity != check.SevWarning {
			return true
		}
	}

	return false
}

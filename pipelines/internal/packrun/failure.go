// Package packrun is the pipeline interpreter (design §11): stroppy-pack-run
// executes one published test's run(ctx, i, st) on a stand the platform
// provisions, deploys and tears down around it, every ctx primitive an
// activity or a Graphene resource, every outcome typed.
package packrun

import (
	"errors"
	"fmt"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Platform failure keys (the core's enum, §15).
const (
	FailClosure         = "closure_unavailable"
	FailEval            = "evaluation_failed"
	FailProvision       = "provision_failed"
	FailMachine         = "machine_unavailable"
	FailAgent           = "agent_lost"
	FailDocker          = "docker_unavailable"
	FailPull            = "image_pull_failed"
	FailDeploy          = "deploy_failed"
	FailServiceNotReady = "service_not_ready"
	FailLink            = "link_unreachable"
	FailMetrics         = "metrics_unavailable"
	FailRunTimeout      = "run_timeout"
	FailStepTimeout     = "step_timeout"
	FailPauseTimeout    = "pause_timeout"
	FailRefused         = "refused"
)

// FailureError is how a run ends with a typed failure: the workflow returns
// the partial result and fails with it, so Graphene and the server read
// the type, the key and the place.
type FailureError struct {
	Failure *spec.Failure
}

func (e *FailureError) Error() string {
	return fmt.Sprintf("%s failure %s: %s", e.Failure.Type, e.Failure.Key, e.Failure.Error)
}

// failure builds a typed failure at a step.
func failure(typ, key string, err error, params map[string]string, step string) *spec.Failure {
	message := ""
	if err != nil {
		message = err.Error()
	}

	return &spec.Failure{Type: typ, Key: key, Params: params, Step: step, Error: message, Attempt: attempt}
}

// attempt is the run's attempt: one for a fresh run (reruns are new runs).
const attempt = 1

// platform ends the run where the platform failed.
func platform(key string, err error, step string, params map[string]string) *FailureError {
	return &FailureError{Failure: failure(spec.FailurePlatform, key, err, params, step)}
}

// failureOf turns an error into the run's failure: a typed one passes, a
// cancellation is `canceled`, anything else is a platform failure under
// the key given.
func failureOf(err error, key string) *FailureError {
	if err == nil {
		return nil
	}

	var typed *FailureError
	if errors.As(err, &typed) {
		return typed
	}

	return platform(key, err, "", nil)
}

// position is a Starlark place on the wire.
func position(pos abi.Position) spec.Position {
	return spec.Position{File: pos.File, Line: pos.Line, Col: pos.Col}
}

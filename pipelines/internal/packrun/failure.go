// Package packrun is the pipeline interpreter (design §11): stroppy-pack-run
// executes one published test's run(ctx, i, st) on a stand the platform
// provisions, deploys and tears down around it, every ctx primitive an
// activity or a Graphene resource, every outcome typed.
package packrun

import (
	"errors"
	"fmt"
	"maps"
	"strconv"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/provision"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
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

// platform ends the run where the platform failed. A machine or a provider
// resource the cloud refused because a quota has no room is its own
// failure: the server returns such a run to the queue, and the quota it
// names is what the run waits for.
func platform(key string, err error, step string, params map[string]string) *FailureError {
	if key == spec.FailMachine || key == spec.FailProvision {
		if quota, refused := provision.QuotaRefused(err); refused {
			params = maps.Clone(params)
			if params == nil {
				params = map[string]string{}
			}

			params[wordQuota] = quota
			key = spec.FailQuota
		}
	}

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

// What a too_large failure names in its parameters, and the two answers of a
// file that is not there to be read.
const (
	wordFiles          = "files"
	wordSavedFile      = "saved file"
	wordContainerFiles = "container files"
	wordHostFile       = "host file"
	fileNotFound       = "not_found"
	fileTooLarge       = "too_large"
)

// wordQuota names the quota the cloud refused in a failure's parameters.
const wordQuota = "quota"

// ErrTooLarge marks what the engine cannot carry between a workflow and an
// activity.
var ErrTooLarge = errors.New("too large for the engine")

// tooLarge fails the run on a value that was about to cross between the
// workflow and an activity past what the engine carries: sent, it would be
// refused as a payload and the call retried without end. Size is the value
// as the engine carries it.
func tooLarge(what string, size int, step string) *FailureError {
	return platform(spec.FailTooLarge,
		fmt.Errorf("%w: %d bytes, the engine carries %d", ErrTooLarge, size, spec.MaxPayloadBytes), step,
		map[string]string{"what": what, "size": strconv.Itoa(size), "limit": strconv.Itoa(spec.MaxPayloadBytes)})
}

// position is a Starlark place on the wire.
func position(pos abi.Position) spec.Position {
	return spec.Position{File: pos.File, Line: pos.Line, Col: pos.Col}
}

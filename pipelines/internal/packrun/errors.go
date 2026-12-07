package packrun

import "errors"

// Errors of the interpreter's own checks: what a primitive refuses, what
// the platform could not find. Each is wrapped with the details at its
// place, so errors.Is still sees the sentinel.
var (
	ErrImageUnresolved = errors.New("boot image was not resolved")
	ErrAgentTimeout    = errors.New("agent did not connect in time")
	ErrResourceType    = errors.New("resource is not of its type")
	ErrReferenceNoRole = errors.New("reference has no role")
	ErrReferenceEmpty  = errors.New("reference's role has no machines")
	ErrWantMachine     = errors.New("want a machine of st")
	ErrForeignMachine  = errors.New("machine is not this run's")
	ErrWantStep        = errors.New("step: want a step")
	ErrWantDuration    = errors.New("want a duration")
	ErrWantJob         = errors.New("wait.done: job: want a started container")
	ErrUnknownService  = errors.New("wait.ready: unknown service")
	ErrNoVictoria      = errors.New("no Victoria for this run")
	ErrWantList        = errors.New("parallel: fns: want a list")
	ErrWantFile        = errors.New("save: file: want a declared file")
	ErrCancelled       = errors.New("the run ended")
	ErrWantFailure     = errors.New("fail: failure: want a declared failure")
	ErrPauseTimeout    = errors.New("the pause ran out of time")
	ErrRunTimeout      = errors.New("the run ran out of time")
	ErrCommandExit     = errors.New("a command of a host setting failed")
	ErrJobFailed       = errors.New("a job of the stand failed")
	ErrPanicked        = errors.New("a workflow goroutine panicked")
	ErrLinkUnreachable = errors.New("a link of the stand does not pass")
	ErrParallelShape   = errors.New("parallel: names and fns differ in length")
	ErrWantCommand     = errors.New("cmd: want a list or a function of the machine")
	ErrActivity        = errors.New("activity failed")
	ErrStarlark        = errors.New("starlark call failed")
)

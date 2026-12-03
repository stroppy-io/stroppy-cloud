// Package executor is the server's side of the Starlark executor: the
// process pool (the server binary's pack-exec workers under an
// heap limit) behind the registry's Executor port.
package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/exec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/logsql"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// errEmptyAnswer is a worker that answered without the expected payload.
var errEmptyAnswer = errors.New("pack executor: empty answer")

// Config shapes the pool.
type Config struct {
	// Worker is the worker command: the binary and its arguments before
	// the flags. Empty = this executable with the pack-exec subcommand.
	Worker []string
	// Pool is the number of worker processes.
	Pool int
	// MemoryMB is a worker's memory bound, enforced by the kernel; the
	// step and time limits bound the run otherwise.
	MemoryMB int
	// Limits bound every evaluation inside the workers.
	Limits host.Limits
	// Logs is the VictoriaLogs the workers' publication checks ask about
	// LogsQL; empty = none, every logs query is reported unchecked.
	Logs logsql.Target
	// Timeout bounds one request from the server's side.
	Timeout time.Duration
}

// Executor runs host operations on the pool.
type Executor struct {
	pool   *exec.Pool
	limits host.Limits
	logs   logsql.Target
}

// New builds the executor; workers start on first use.
func New(cfg Config) (*Executor, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("pack executor: %w", err)
	}

	args := []string{exec.Subcommand}
	if len(cfg.Worker) > 0 {
		exe, args = cfg.Worker[0], cfg.Worker[1:]
	}

	pool := exec.NewPool(exec.PoolConfig{
		Exe: exe, Args: args, Size: cfg.Pool, Limits: cfg.Limits,
		MemoryMB: cfg.MemoryMB, Timeout: cfg.Timeout,
	})

	return &Executor{pool: pool, limits: cfg.Limits, logs: cfg.Logs}, nil
}

// Close stops every worker.
func (e *Executor) Close() { e.pool.Close() }

// Evaluate runs the publish-time pass. A worker that answers with an
// error (not a verdict) is reported as an evaluation diagnostic.
func (e *Executor) Evaluate(ctx context.Context, closure host.Closure, pkg version.Module) (*host.EvalResult, error) {
	resp, err := e.do(ctx, exec.Request{Op: exec.OpEvaluate, Closure: closure, Package: pkg})
	if err != nil {
		return nil, err
	}

	if resp.Eval == nil {
		return nil, fmt.Errorf("%w: evaluate", errEmptyAnswer)
	}

	return resp.Eval, nil
}

// Test runs the package's *_test.star.
func (e *Executor) Test(ctx context.Context, closure host.Closure, pkg version.Module) (*host.TestResult, error) {
	resp, err := e.do(ctx, exec.Request{Op: exec.OpTest, Closure: closure, Package: pkg})
	if err != nil {
		return nil, err
	}

	if resp.Test == nil {
		return nil, fmt.Errorf("%w: test", errEmptyAnswer)
	}

	return resp.Test, nil
}

// do performs a request; a worker's own error becomes a diagnostic of
// the answer so the caller sees one shape (an evaluation that failed).
func (e *Executor) do(ctx context.Context, req exec.Request) (*exec.Response, error) {
	req.Limits = e.limits
	req.Logs = e.logs

	resp, err := e.pool.Do(ctx, req)
	if err != nil {
		return nil, err
	}

	if resp.Error != "" {
		failed := check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: host.PackFile, Message: resp.Error,
		}

		switch req.Op {
		case exec.OpEvaluate:
			resp.Eval = &host.EvalResult{Diagnostics: []check.Diagnostic{failed}}
		case exec.OpTest:
			resp.Test = &host.TestResult{Diagnostics: []check.Diagnostic{failed}}
		}

		resp.Error = ""
	}

	return resp, nil
}

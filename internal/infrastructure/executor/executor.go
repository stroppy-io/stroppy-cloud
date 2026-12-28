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

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/exec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/logsql"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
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

// Test runs the selected cases of the package's *_test.star (all of them
// when the selection is empty).
func (e *Executor) Test(
	ctx context.Context, closure host.Closure, pkg version.Module, selection host.Selection,
) (*host.TestResult, error) {
	resp, err := e.do(ctx, exec.Request{Op: exec.OpTest, Closure: closure, Package: pkg, Tests: selection})
	if err != nil {
		return nil, err
	}

	if resp.Test == nil {
		return nil, fmt.Errorf("%w: test", errEmptyAnswer)
	}

	return resp.Test, nil
}

// Preview runs the launch preflight in the same bounded pool as publication.
func (e *Executor) Preview(
	ctx context.Context, closure host.Closure, pkg version.Module, run *spec.PackRun,
) (bind.Plan, error) {
	resp, err := e.pool.Do(ctx, exec.Request{
		Op: exec.OpPreview, Closure: closure, Package: pkg, Run: run, Limits: e.limits, Logs: e.logs,
	})
	if err != nil {
		return bind.Plan{}, fmt.Errorf("preview worker: %w", err)
	}

	return previewAnswer(resp)
}

// Roles is what the stand of the run's test asks of its launch on the run's
// inputs, evaluated in the same pool as a preview.
func (e *Executor) Roles(
	ctx context.Context, closure host.Closure, pkg version.Module, run *spec.PackRun,
) ([]bind.RoleNeed, error) {
	resp, err := e.pool.Do(ctx, exec.Request{
		Op: exec.OpRoles, Closure: closure, Package: pkg, Run: run, Limits: e.limits, Logs: e.logs,
	})
	if err != nil {
		return nil, fmt.Errorf("roles worker: %w", err)
	}

	if err := refusalOf(resp); err != nil {
		return nil, err
	}

	return resp.Roles, nil
}

// previewAnswer is the plan of a worker's answer to a launch preview, or
// the problem the launch is refused with.
func previewAnswer(resp *exec.Response) (bind.Plan, error) {
	if err := refusalOf(resp); err != nil {
		return bind.Plan{}, err
	}

	if resp.Plan == nil {
		return bind.Plan{}, fmt.Errorf("%w: preview: %s", errEmptyAnswer, resp.Error)
	}

	return *resp.Plan, nil
}

// refusalOf is the problem a worker's answer about a launch refuses it
// with; nil when it refuses nothing.
func refusalOf(resp *exec.Response) error {
	switch resp.Refusal {
	case "":
		return nil
	case "test_address":
		return errs.Invalid("invalid test address").Because("test_address")
	case "pack_launch_refused":
		// The stand refuses the launch in so many words: nothing was
		// provisioned, and the cause is the package's own.
		return errs.Invalid(resp.Error).Because("package_launch_refused", "message", resp.Error)
	case "pack_inputs_invalid":
		// A stand that failed in any other way is answered with what is
		// known of it, under the reason of a refusal: the launch was refused
		// before anything was provisioned.
		if resp.Error != "" {
			return errs.Invalid(resp.Error).Because("package_launch_refused", "message", resp.Error)
		}

		problem := errs.Invalid("package inputs are invalid").Because("pack_inputs_invalid")

		if len(resp.Validation) > 0 {
			var validation schemapb.ValidationResult
			if err := protojson.Unmarshal(resp.Validation, &validation); err != nil {
				return fmt.Errorf("decode input validation: %w", err)
			}

			problem.Validation = &validation
		}

		return problem
	case "spec_mismatch":
		return errs.Conflict("the stand's kept services do not match the test").Because("spec_mismatch")
	case "pack_binding_invalid":
		cause := resp.Error
		if cause == "" {
			cause = "stand binding is invalid"
		}

		if resp.BindReason != "" {
			return bindingProblem(resp.BindReason, resp.BindParams, cause)
		}

		return errs.Invalid(cause).Because("pack_binding_invalid", "message", cause)
	default:
		return fmt.Errorf("%w: unknown preview refusal", errEmptyAnswer)
	}
}

// bindingProblem is the problem of a stand the launch's own options cannot
// bind: its reason, with what the reason names. Every reason of
// spec.BindingRefusalReasons is named here.
func bindingProblem(reason string, params map[string]string, detail string) error {
	// named are the reason's parameters, in the order its text reads them;
	// one the worker did not send is left out.
	named := func(keys ...string) []string {
		var out []string

		for _, key := range keys {
			if value, sent := params[key]; sent {
				out = append(out, key, value)
			}
		}

		return out
	}

	switch reason {
	case spec.BindContainersDisposable:
		return errs.Invalid(detail).Because("pack_needs_disposable_machines", named("key", "machine")...)
	case spec.BindTLSContainer:
		return errs.Invalid(detail).Because("pack_tls_needs_created_container", named("key", "machine")...)
	case spec.BindTooManyMachines:
		return errs.Invalid(detail).Because("pack_too_many_machines", named("count", "max")...)
	case spec.BindMachineNotGiven:
		return errs.Invalid(detail).Because("pack_machine_not_given", named("role")...)
	case spec.BindMachineInvalid:
		return errs.Invalid(detail).Because("pack_machine_invalid", named("role")...)
	case spec.BindMachineVCPU:
		return errs.Invalid(detail).Because("pack_machine_vcpu", named("role", "platform", "vcpu", "allowed")...)
	case spec.BindMachineAndStand:
		return errs.Invalid(detail).Because("pack_machine_and_stand", named("role")...)
	case spec.BindDiskNotSized:
		return errs.Invalid(detail).Because("pack_disk_not_sized", named("role", "disk")...)
	default:
		return standBindingProblem(reason, named, detail)
	}
}

// standBindingProblem is the problem of binding a role to a stand's machines.
func standBindingProblem(reason string, named func(keys ...string) []string, detail string) error {
	switch reason {
	case spec.BindStandNotBrought:
		return errs.Invalid(detail).Because("pack_stand_not_brought", named("stand")...)
	case spec.BindStandUnnamed:
		return errs.Invalid(detail).Because("pack_stand_binding_unnamed", named("stand")...)
	case spec.BindStandCount:
		return errs.Invalid(detail).Because("pack_stand_binding_count", named("stand", "named", "count")...)
	case spec.BindStandMachine:
		return errs.Invalid(detail).Because("pack_stand_binding_machine", named("stand", "machine")...)
	case spec.BindStandLabels:
		return errs.Invalid(detail).Because("pack_stand_binding_labels", named("stand", "found", "count")...)
	default:
		return fmt.Errorf("%w: unknown binding refusal %q", errEmptyAnswer, reason)
	}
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
			Severity: check.SevError, Code: check.CodeEvalFailed, Message: resp.Error,
			File: req.Closure.ManifestFile(req.Package),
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

package exec

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/logsql"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
)

// Subcommand is the server binary's argument that selects the worker.
const Subcommand = "pack-exec"

// inputBufferSize is the worker's request reader buffer: a closure with
// its files fits many times over.
const inputBufferSize = 16 << bitsPerMB

// errMemoryRequired refuses a worker without a memory bound: the limit
// is never disabled, only sized.
var errMemoryRequired = errors.New("pack worker: --memory-mb is required")

// Main is the pack-exec subcommand's entry: the kernel-enforced memory
// limit is applied first, then requests are read until EOF.
func Main(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet(Subcommand, flag.ContinueOnError)

	memory := fs.Int("memory-mb", 0, "memory limit of the worker, MB (required: the kernel enforces it)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("pack worker: flags: %w", err)
	}

	if *memory <= 0 {
		return errMemoryRequired
	}

	if err := setMemoryLimit(*memory); err != nil {
		return err
	}

	// A signal ends the worker: the evaluation in flight is canceled too.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return loop(ctx, stdin, stdout)
}

// loop reads requests until EOF, one response line per request.
func loop(ctx context.Context, in io.Reader, out io.Writer) error {
	dec := json.NewDecoder(bufio.NewReaderSize(in, inputBufferSize))
	writer := bufio.NewWriter(out)

	for {
		var req Request
		if err := dec.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return wrapFlush(writer)
			}

			return fmt.Errorf("pack worker: decode: %w", err)
		}

		raw, err := json.Marshal(guarded(func() Response { return perform(ctx, req) }))
		if err != nil {
			return fmt.Errorf("pack worker: encode: %w", err)
		}

		if limits := req.Limits.MaxOutputBytes; limits > 0 && len(raw) > limits {
			if raw, err = tooLarge(limits); err != nil {
				return err
			}
		}

		if _, err := writer.Write(raw); err != nil {
			return fmt.Errorf("pack worker: write: %w", err)
		}

		if _, err := writer.WriteString("\n"); err != nil {
			return fmt.Errorf("pack worker: write: %w", err)
		}

		if err := writer.Flush(); err != nil {
			return fmt.Errorf("pack worker: flush: %w", err)
		}
	}
}

// tooLarge is the response of a result over the output cap.
func tooLarge(limits int) ([]byte, error) {
	raw, err := json.Marshal(Response{Error: fmt.Sprintf("response exceeds %d bytes", limits)})
	if err != nil {
		return nil, fmt.Errorf("pack worker: encode: %w", err)
	}

	return raw, nil
}

// wrapFlush finishes the output at EOF.
func wrapFlush(writer *bufio.Writer) error {
	if err := writer.Flush(); err != nil {
		return fmt.Errorf("pack worker: flush: %w", err)
	}

	return nil
}

// guarded performs one request, turning a panic into an error response.
func guarded(perform func() Response) Response {
	resp := new(Response)

	func() {
		defer catchPanic(resp)

		*resp = perform()
	}()

	return *resp
}

// catchPanic turns a panic of a request into its error response.
func catchPanic(resp *Response) {
	if r := recover(); r != nil {
		*resp = Response{Error: fmt.Sprintf("worker panic: %v\n%s", r, debug.Stack())}
	}
}

// perform is one request on a fresh host.
func perform(ctx context.Context, req Request) Response {
	limits := req.Limits
	if limits == (host.Limits{}) {
		limits = host.DefaultLimits()
	}

	evaluator := host.New(provider.Builtin(), limits, logsql.New(req.Logs, nil))

	switch req.Op {
	case OpPreview:
		return preview(ctx, evaluator, req)
	case OpRoles:
		return roles(ctx, evaluator, req)
	case OpEvaluate:
		res, err := evaluator.Evaluate(ctx, req.Closure, req.Package)
		if err != nil {
			return Response{Error: err.Error()}
		}

		return Response{OK: !check.HasErrors(res.Diagnostics), Eval: res}
	case OpTest:
		res, err := evaluator.TestPackage(ctx, req.Closure, req.Package, req.Root, req.Tests)
		if err != nil {
			return Response{Error: err.Error()}
		}

		// The package's own test run is where its writer learns that no run
		// could receive it.
		res.Diagnostics = append(res.Diagnostics, host.ClosureSize(req.Closure, req.Package)...)

		return Response{OK: testsPassed(res), Test: res}
	}

	return Response{Error: fmt.Sprintf("unknown op %q", req.Op)}
}

// testsPassed reports whether a package test run has no diagnostic and
// every test case passed.
func testsPassed(res *host.TestResult) bool {
	if len(res.Diagnostics) > 0 {
		return false
	}

	for _, tc := range res.Tests {
		if !tc.OK {
			return false
		}
	}

	return true
}

func preview(ctx context.Context, evaluator *host.Host, req Request) Response {
	if req.Run == nil {
		return Response{Refusal: refusalTestAddress, Error: "preview requires a run"}
	}

	if _, _, err := req.Run.Address(); err != nil {
		return Response{Refusal: refusalTestAddress, Error: err.Error()}
	}

	loaded, err := evaluator.Load(ctx, req.Closure, req.Package, req.Run.Inputs)
	if err != nil {
		return previewLoadFailure(err)
	}
	defer loaded.Stop()

	plan, err := bind.Preview(loaded.Thread, loaded.Test, loaded.Inputs, req.Run)
	if err != nil {
		reason := "pack_binding_invalid"
		if errors.Is(err, bind.ErrSpecMismatch) {
			reason = "spec_mismatch"
		}

		// A stand the launch's own options cannot bind is told by its reason.
		var refused *bind.BindingError
		if errors.As(err, &refused) {
			return Response{Refusal: reason, Error: err.Error(), BindReason: refused.Reason, BindParams: refused.Params}
		}

		return Response{Refusal: reason, Error: err.Error()}
	}

	return Response{OK: len(plan.Refusals) == 0, Plan: &plan}
}

// The refusals a worker answers a launch with: the test address does not
// parse, or the stand refuses the launch in its own words.
const (
	refusalTestAddress = "test_address"
	refusalLaunch      = "pack_launch_refused"
)

// roles is what the stand of the run's test asks of its launch on the
// run's inputs; a load failure answers as a preview's does.
func roles(ctx context.Context, evaluator *host.Host, req Request) Response {
	if req.Run == nil {
		return Response{Refusal: refusalTestAddress, Error: "roles require a run"}
	}

	if _, _, err := req.Run.Address(); err != nil {
		return Response{Refusal: refusalTestAddress, Error: err.Error()}
	}

	loaded, err := evaluator.Load(ctx, req.Closure, req.Package, req.Run.Inputs)
	if err != nil {
		return previewLoadFailure(err)
	}
	defer loaded.Stop()

	declared, err := bind.Declare(loaded.Thread, loaded.Test, loaded.Inputs, bind.ProfileOf(req.Run), req.Run.Stands,
		req.Run.Binding)
	if err != nil {
		return Response{Refusal: refusalLaunch, Error: err.Error()}
	}

	return Response{OK: true, Roles: declared}
}

func previewLoadFailure(err error) Response {
	var form *decl.InputValidationError
	if errors.As(err, &form) {
		raw, encodeErr := protojson.Marshal(form.Report)
		if encodeErr != nil {
			return Response{Error: "encode input validation"}
		}

		return Response{Refusal: "pack_inputs_invalid", Validation: raw}
	}

	var refused *host.StandRefusalError
	if errors.As(err, &refused) {
		return Response{Refusal: refusalLaunch, Error: refused.Cause}
	}

	// A stand that fails by a bug refuses the launch the same way: told
	// at its position, without the call stack.
	var failed *host.LoadError
	if errors.As(err, &failed) {
		return Response{Refusal: refusalLaunch, Error: failed.Summary()}
	}

	return Response{Refusal: "pack_inputs_invalid", Error: err.Error()}
}

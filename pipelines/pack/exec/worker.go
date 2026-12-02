package exec

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime/debug"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
)

// Subcommand is the server binary's argument that selects the worker.
const Subcommand = "pack-exec"

// inputBufferSize is the worker's request reader buffer: a closure with
// its files fits many times over.
const inputBufferSize = 16 << bitsPerMB

// Main is the pack-exec subcommand's entry: the memory limit is applied
// first, then requests are read until EOF.
func Main(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet(Subcommand, flag.ContinueOnError)

	memory := fs.Int("memory-mb", 0, "heap limit of the worker, MB")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("pack worker: flags: %w", err)
	}

	setMemoryLimit(*memory)

	return loop(stdin, stdout)
}

// setMemoryLimit bounds the worker's heap: the collector keeps it under the
// limit or fails the process trying. An address-space limit (RLIMIT_AS)
// was measured unusable for a Go process: the runtime's own reservations
// vary with ASLR, so a worker died at start under 6 GB and ran under 2 GB
// on the same machine; the steps and time limits stay the hard bounds.
func setMemoryLimit(megabytes int) {
	if megabytes > 0 {
		debug.SetMemoryLimit(int64(megabytes) << bitsPerMB)
	}
}

// loop reads requests until EOF, one response line per request.
func loop(in io.Reader, out io.Writer) error {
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

		raw, err := json.Marshal(run(req))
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

// run performs one request, turning a panic into an error response.
func run(req Request) Response {
	resp := new(Response)
	defer catchPanic(resp)

	*resp = perform(req)

	return *resp
}

// catchPanic turns a panic of a request into its error response.
func catchPanic(resp *Response) {
	if r := recover(); r != nil {
		*resp = Response{Error: fmt.Sprintf("worker panic: %v\n%s", r, debug.Stack())}
	}
}

// perform is one request on a fresh host.
func perform(req Request) Response {
	limits := req.Limits
	if limits == (host.Limits{}) {
		limits = host.DefaultLimits()
	}

	evaluator := host.New(nil, limits)

	switch req.Op {
	case OpEvaluate:
		res, err := evaluator.Evaluate(req.Closure, req.Package)
		if err != nil {
			return Response{Error: err.Error()}
		}

		return Response{OK: !check.HasErrors(res.Diagnostics), Eval: res}
	case OpTest:
		res, err := evaluator.TestPackage(req.Closure, req.Package, req.Root)
		if err != nil {
			return Response{Error: err.Error()}
		}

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

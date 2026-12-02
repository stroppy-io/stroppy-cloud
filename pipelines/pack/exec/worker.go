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

// Main is the pack-exec subcommand's entry: the address-space limit is
// applied first, then requests are read until EOF.
func Main(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet(Subcommand, flag.ContinueOnError)
	memory := fs.Int("memory-mb", 0, "address-space limit of the worker, MB")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := setMemoryLimit(*memory); err != nil {
		return err
	}
	return loop(stdin, stdout)
}

// loop reads requests until EOF, one response line per request.
func loop(in io.Reader, out io.Writer) error {
	dec := json.NewDecoder(bufio.NewReaderSize(in, 16<<20))
	w := bufio.NewWriter(out)
	for {
		var req Request
		if err := dec.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return w.Flush()
			}
			return err
		}
		raw, err := json.Marshal(run(req))
		if err != nil {
			return err
		}
		if limits := req.Limits.MaxOutputBytes; limits > 0 && len(raw) > limits {
			raw, err = json.Marshal(Response{Error: fmt.Sprintf("response exceeds %d bytes", limits)})
			if err != nil {
				return err
			}
		}
		if _, err := w.Write(raw); err != nil {
			return err
		}
		if _, err := w.WriteString("\n"); err != nil {
			return err
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
}

// run performs one request, turning a panic into an error response.
func run(req Request) (resp Response) {
	defer func() {
		if r := recover(); r != nil {
			resp = Response{Error: fmt.Sprintf("worker panic: %v\n%s", r, debug.Stack())}
		}
	}()
	limits := req.Limits
	if limits == (host.Limits{}) {
		limits = host.DefaultLimits
	}
	h := host.New(nil, limits)
	switch req.Op {
	case OpEvaluate:
		res, err := h.Evaluate(req.Closure, req.Package)
		if err != nil {
			return Response{Error: err.Error()}
		}
		return Response{OK: !check.HasErrors(res.Diagnostics), Eval: res}
	case OpTest:
		res, err := h.TestPackage(req.Closure, req.Package, req.Root)
		if err != nil {
			return Response{Error: err.Error()}
		}
		ok := len(res.Diagnostics) == 0
		for _, tc := range res.Tests {
			if !tc.OK {
				ok = false
			}
		}
		return Response{OK: ok, Test: res}
	}
	return Response{Error: fmt.Sprintf("unknown op %q", req.Op)}
}

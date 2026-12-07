package lsp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"time"

	"github.com/go-json-experiment/json"
	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// ErrClosed is a server whose stream closed before a clean shutdown.
var ErrClosed = errors.New("lsp: the connection closed")

// Options open a session: the package under the editor, the closure of
// its dependencies (read-only) and the package's files as the client
// holds them.
type Options struct {
	Pkg     version.Module
	Closure host.Closure
	// Texts are the package's files; a package file missing here is read
	// from the closure (not open in the editor yet).
	Texts map[string]string
	// Root is the path prefix of every document: the package directory for
	// stdio, a virtual path for the web.
	Root string
	// Deps is where the client holds the dependencies' files: a definition
	// in a dependency opens there.
	Deps Layout
	// Limits bound the live checks (the host's defaults when zero).
	Limits host.Limits
	// LogsQL validates the logs queries of the live checks through the
	// installation's VictoriaLogs; nil reports every one as unchecked.
	LogsQL check.LogsQL
	// Command runs «pack test» for the code lens; nil hides the lens.
	Command func(ctx context.Context, file string) (string, error)
	// Reauth proves, before every request, that the session may go on (the
	// token still valid, the caller still a member); nil never checks.
	// A failed check answers the request with the error and closes the session.
	Reauth func(ctx context.Context) error
	// Renew takes a fresh credential of the same caller for the re-proofs
	// that follow (RenewRequest): a browser's token lives minutes, the
	// session lives as long as the editor. A refused renewal ends the
	// session; nil refuses every renewal as an unknown method.
	Renew func(ctx context.Context, token string) error
	// Log hears a panicking request as a technical failure, once, with its
	// stack; the request gets an internal error and the session goes on.
	Log *xlog.Logger
	// Deadline bounds one request (the re-proof, the handler, its answer): a
	// request still running past it is answered with a cancellation error,
	// its context is canceled and the session goes on; zero bounds nothing.
	Deadline time.Duration
}

// DefaultDeadline bounds one request when nothing configures it.
const DefaultDeadline = 90 * time.Second

// serverCancelled is the LSP's JSON-RPC code of a request the server gave
// up on (LSPServerCancelled).
const serverCancelled jsonrpc2.Code = -32802

// Serve runs the language server over a stream until the client goes
// away: nil on a clean shutdown, ErrClosed otherwise.
func Serve(ctx context.Context, stream jsonrpc2.Stream, opts Options) error {
	texts := opts.Texts
	if texts == nil {
		texts = map[string]string{}

		if module, ok := opts.Closure.Get(opts.Pkg.String()); ok {
			for name, file := range module.Files {
				texts[name] = string(file.Content)
			}
		}
	}

	session := &Session{
		ws:   Open(NewABI(), opts.Pkg, opts.Closure, texts),
		Root: opts.Root, Deps: opts.Deps, Command: opts.Command,
	}
	session.ws.Limits = opts.Limits
	session.ws.LogsQL = opts.LogsQL

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// The connection's read loop is started here once, gated: the
	// protocol's NewServer would start its own. The chain leaves out the
	// protocol's AsyncHandler: the gate detaches each request itself, once,
	// before it runs the handler under the deadline.
	conn := jsonrpc2.NewConn(stream)
	session.client = protocol.ClientDispatcher(conn)

	inner := protocol.CancelHandler(protocol.ServerHandler(session, jsonrpc2.MethodNotFoundHandler))
	base := protocol.WithClient(ctx, session.client)
	conn.Go(base, gate(base, session, inner, opts, cancel))

	endWithSession(ctx, stream)

	<-conn.Done()

	if session.stopped.Load() {
		return nil
	}

	return ErrClosed
}

// endWithSession closes the stream when the session's context ends: the
// read loop ends on a stream error alone, and a detached reader may already
// sit in a blocking read when the session is canceled (a failed re-proof) —
// closing the stream is the one thing that wakes it.
func endWithSession(ctx context.Context, stream jsonrpc2.Stream) {
	go func() {
		<-ctx.Done()

		_ = stream.Close()
	}()
}

// gate wraps a handler: every request runs on the session's context
// (base), never the request's — the library's request context is the
// pooled request object, recycled the moment the handler returns, and a
// context derived from it (protocol.CancelHandler's WithCancel) or kept by
// a step past its deadline would read a recycled object; a client's
// $/cancelRequest still reaches the handler through CancelHandler. Every
// request first proves the session may go on
// (a failed proof is answered with the error and ends the session), runs
// under the deadline (a request past it is answered with a cancellation
// error, its context canceled, and the session goes on), and a panic in a
// handler is that request's internal error — the server runs inside the
// API server, one crafted request must never kill the process or hold
// the connection.
func gate(
	base context.Context, session *Session, inner jsonrpc2.Handler, opts Options, cancel context.CancelFunc,
) jsonrpc2.Handler {
	reauth, deadline, log := opts.Reauth, opts.Deadline, opts.Log

	return func(_ context.Context, req *jsonrpc2.Request) (any, error) {
		// Messages keep their wire order: a didOpen or didChange is applied
		// before the request after it is handled. Detaching the handler from
		// the read loop (jsonrpc2.Async) ran the two concurrently, and the
		// first hover after an open answered null (the protocol conformance
		// test caught it). A handler that overruns the deadline below still
		// frees the loop: the bound is what keeps a hung request from
		// holding the session, not concurrency.
		// The step runs on a copy of the request: the read loop recycles the
		// pooled request the moment this handler returns, and a step outliving the
		// return (the deadline) must never read it again.
		owned := ownRequest(req)
		method, call := req.Method(), req.IsCall()

		step := func(ctx context.Context) (any, error) {
			// A renewal proves itself: the credential it replaces may have
			// expired already.
			if method == RenewRequest && opts.Renew != nil {
				return nil, renew(ctx, owned, opts.Renew, cancel)
			}

			if reauth != nil {
				if err := reauth(ctx); err != nil {
					cancel()

					return nil, err
				}
			}

			return guarded(custom(session, inner), log)(ctx, owned)
		}

		if deadline <= 0 {
			return step(base)
		}

		return within(base, method, call, deadline, step, log)
	}
}

// within runs one request under its deadline: a handler still running when
// the deadline passes is answered with a cancellation error and left to its
// canceled context (an evaluation stops at its next step; a handler stuck
// in Go code keeps its goroutine until it returns — the price of never
// dropping a request silently). The abandoned handler holds its own copy of
// the request (ownRequest) and the session's context, never the library's
// recycled request. The session goes on.
func within(
	ctx context.Context, method string, call bool, deadline time.Duration,
	step func(context.Context) (any, error), log *xlog.Logger,
) (any, error) {
	out := &outcome{}
	done := make(chan struct{})

	// The step's context is the session's with the deadline: the session
	// ending cancels it, a step outliving the answer keeps a valid context.
	stepCtx, stop := context.WithTimeout(ctx, deadline)
	defer stop()

	go func() {
		defer close(done)

		out.result, out.err = step(stepCtx)
	}()

	select {
	case <-done:
		return out.result, out.err
	case <-stepCtx.Done():
	case <-ctx.Done():
	}

	// The step's context carries the deadline; the session's ends with the
	// session. A step that gives up on its canceled context and returns a
	// value is still past the deadline: the cancellation is the answer.
	timedOut := errors.Is(stepCtx.Err(), context.DeadlineExceeded)

	if timedOut && log != nil {
		log.Error("lsp: request timed out",
			xlog.String("method", method),
			xlog.String("deadline", deadline.String()),
		)
	}

	if !call {
		// A notification has nothing to answer, and an error here would
		// fail the connection: the cancellation and the log are its outcome.
		return nil, nil
	}

	if !timedOut {
		return nil, fmt.Errorf("lsp: %s: %w", method, ctx.Err())
	}

	return nil, fmt.Errorf("lsp: %w", jsonrpc2.NewError(serverCancelled,
		fmt.Sprintf("%s: the request exceeded %s and was canceled", method, deadline)))
}

// ownRequest is a copy of the request for a step that may outlive the
// handler's return: the read loop zeroes the pooled request at the return,
// while the parameters' bytes (allocated per message, never rewritten) stay
// valid, so the copied slice header is all the step needs.
func ownRequest(req *jsonrpc2.Request) *jsonrpc2.Request {
	owned := *req

	return &owned
}

// RenewRequest is the custom request that hands the session a fresh
// credential of its caller (Options.Renew).
const RenewRequest = "stroppy/renewSession"

// RenewParams are the renewal's parameters.
type RenewParams struct {
	Token string `json:"token"`
}

// renew applies a renewal; a refused one ends the session.
func renew(
	ctx context.Context, req *jsonrpc2.Request, apply func(context.Context, string) error, cancel context.CancelFunc,
) error {
	var params RenewParams
	if err := json.Unmarshal(req.Params(), &params); err != nil {
		cancel()

		return fmt.Errorf("lsp: %s: %w", RenewRequest, err)
	}

	if err := apply(ctx, params.Token); err != nil {
		cancel()

		return fmt.Errorf("lsp: %s: %w", RenewRequest, err)
	}

	return nil
}

// custom answers the session's own requests before the protocol's dispatch.
func custom(session *Session, inner jsonrpc2.Handler) jsonrpc2.Handler {
	return func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		if req.Method() == StubRequest {
			var params protocol.TextDocumentIdentifier
			if err := json.Unmarshal(req.Params(), &params); err != nil {
				return nil, fmt.Errorf("lsp: %s: %w", StubRequest, err)
			}

			return session.Stub(ctx, &params)
		}

		if req.Method() == LockedLinesRequest {
			var params protocol.TextDocumentIdentifier
			if err := json.Unmarshal(req.Params(), &params); err != nil {
				return nil, fmt.Errorf("lsp: %s: %w", LockedLinesRequest, err)
			}

			return session.LockedLines(ctx, &params)
		}

		return inner(ctx, req)
	}
}

// outcome carries a handler's answer across a recover: the values a deferred
// function assigns reach the caller only through a shared box.
type outcome struct {
	result any
	err    error
}

// guarded runs a handler with a panic turned into that request's internal
// error, logged once with its stack.
func guarded(inner jsonrpc2.Handler, log *xlog.Logger) jsonrpc2.Handler {
	return func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		out := &outcome{}

		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					out.result, out.err = nil, jsonrpc2.ErrInternal

					if log != nil {
						log.Error("lsp: request panicked",
							xlog.String("method", req.Method()),
							xlog.String("panic", fmt.Sprint(recovered)),
							xlog.String("stack", string(debug.Stack())),
						)
					}
				}
			}()

			out.result, out.err = inner(ctx, req)
		}()

		return out.result, out.err
	}
}

// Stdio is the server over the process's standard streams, for a client
// that spawns `stroppy-cloud pack lsp`.
func Stdio(ctx context.Context, opts Options) error {
	return Serve(ctx, jsonrpc2.NewHeaderStream(stdio{}), opts)
}

// stdio is the process's standard streams as one read-write-closer.
type stdio struct{}

func (stdio) Read(buf []byte) (int, error) {
	n, err := os.Stdin.Read(buf)
	if err != nil {
		return n, fmt.Errorf("lsp: stdin: %w", err)
	}

	return n, nil
}

func (stdio) Write(buf []byte) (int, error) {
	n, err := os.Stdout.Write(buf)
	if err != nil {
		return n, fmt.Errorf("lsp: stdout: %w", err)
	}

	return n, nil
}
func (stdio) Close() error { return io.EOF }

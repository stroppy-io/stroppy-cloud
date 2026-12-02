package lsp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"

	"github.com/go-json-experiment/json"
	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"

	"github.com/gopherex/xlog"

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
	// Limits bound the live checks (the host's defaults when zero).
	Limits host.Limits
	// Command runs «pack test» for the code lens; nil hides the lens.
	Command func(ctx context.Context, file string) (string, error)
	// Reauth proves, before every request, that the session may go on (the
	// token still valid, the caller still a member); nil never checks.
	// A failed check answers the request with the error and closes the session.
	Reauth func(ctx context.Context) error
	// Log hears a panicking request as a technical failure, once, with its
	// stack; the request gets an internal error and the session goes on.
	Log *xlog.Logger
}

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
		Root: opts.Root, Command: opts.Command,
	}
	session.ws.Limits = opts.Limits

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// The connection's read loop is started here once, gated: the
	// protocol's NewServer would start its own.
	conn := jsonrpc2.NewConn(stream)
	session.client = protocol.ClientDispatcher(conn)

	inner := protocol.Handlers(protocol.ServerHandler(session, jsonrpc2.MethodNotFoundHandler))
	conn.Go(protocol.WithClient(ctx, session.client), gate(session, inner, opts.Reauth, cancel, opts.Log))

	<-conn.Done()

	if session.stopped.Load() {
		return nil
	}

	return ErrClosed
}

// gate wraps a handler: every request first proves the session may go on
// (a failed proof is answered with the error and ends the session), and a
// panic in a handler is that request's internal error — the server runs
// inside the API server, one crafted request must never kill the process.
func gate(
	session *Session, inner jsonrpc2.Handler, reauth func(context.Context) error,
	cancel context.CancelFunc, log *xlog.Logger,
) jsonrpc2.Handler {
	return func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		handler := guarded(custom(session, inner), log)

		if reauth == nil {
			return handler(ctx, req)
		}

		if err := reauth(ctx); err != nil {
			cancel()

			return nil, err
		}

		return handler(ctx, req)
	}
}

// custom answers the session's own requests before the protocol's dispatch.
func custom(session *Session, inner jsonrpc2.Handler) jsonrpc2.Handler {
	return func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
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

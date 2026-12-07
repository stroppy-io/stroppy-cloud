package lsp

import (
	"context"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// A crafted request must never kill the process: the server runs inside
// the API server, one session per WebSocket, so a panic in one request is
// that request's internal error and nothing more.

func TestParseAddressRefusesMalformed(t *testing.T) {
	t.Parallel()

	cases := map[string]bool{
		"stroppy/std@v0/stroppy.star":       true,
		"acme/s3-compat@v0/locales/en.json": true,
		"":                                  false,
		"x.star":                            false,
		"@":                                 false,
		"@v0/x.star":                        false,
		"a@v0":                              false,
		"a@v0/":                             false,
		"a/b@v0/../etc/passwd":              false,
		"/abs/path@v0/x.star":               false,
		"a/b@vx0/x.star":                    false,
		"a/b/c@v0/x.star":                   false,
	}

	for value, ok := range cases {
		addr, err := ParseAddress(value)
		if ok {
			require.NoError(t, err, value)
			require.Equal(t, value, addr.String())
		} else {
			require.Error(t, err, value)
		}
	}
}

// An empty package file is a file, not a dependency address: asking for
// its line is "" and nothing panics (the original bug sliced "" as an
// address).
func TestLineTextOfEmptyAndMalformedFiles(t *testing.T) {
	t.Parallel()

	mod, _ := version.ParseModule("a/b@v0")
	ver, _ := version.Parse("0.1.0")

	file, _ := host.NewFile("empty.star", []byte("x = 1\n"))
	closure := host.Closure{}
	closure.Put(mod, ver, map[string]host.File{"empty.star": file})

	space := Open(NewABI(), mod, closure, map[string]string{"empty.star": ""})

	for _, name := range []string{"empty.star", "x.star", "@", "a@v0", "a@v0/", "stroppy/std@v0", "../..", ""} {
		require.Empty(t, space.LineText(name, 1), name)
	}

	require.Equal(t, "x = 1", space.LineText("a/b@v0/empty.star", 1))
}

// A panicking handler answers the request with an internal error, is logged
// once with a stack, and the session goes on serving.
func TestAPanicIsOneRequestsInternalError(t *testing.T) {
	t.Parallel()

	logs := &strings.Builder{}
	client := pipes(t, func(ctx context.Context, cancel context.CancelFunc) jsonrpc2.Handler {
		return gate(ctx, &Session{}, crashOn("test/panic"), Options{Log: xlog.NewConsole(xlog.WithWriter(logs))}, cancel)
	})

	var answer any
	_, err := client.Call(t.Context(), "test/panic", nil, &answer)
	require.Error(t, err)

	var failure *jsonrpc2.Error
	require.ErrorAs(t, err, &failure)
	require.Equal(t, jsonrpc2.InternalError, failure.Code)
	require.Equal(t, 1, strings.Count(logs.String(), "request panicked"))
	require.Contains(t, logs.String(), "runtime/debug.Stack")

	_, err = client.Call(t.Context(), "test/fine", nil, &answer)
	require.NoError(t, err)
	require.Equal(t, "still here", answer)
}

const (
	// cutAfter is the deadline of the slow-request test.
	cutAfter = 50 * time.Millisecond
	// cutWithin is how soon the cut-off request must be answered.
	cutWithin = 5 * time.Second
	// fuzzBudget bounds one handler call of the fuzz target: a hang inside
	// a server-embedded LSP is the class of a panic.
	fuzzBudget = 5 * time.Second
)

// A request past its deadline is answered with a cancellation error, its
// handler sees the cancellation, and the session answers the next request:
// a hung handler costs its request, not the connection.
func TestASlowRequestIsCutOffAtTheDeadline(t *testing.T) {
	t.Parallel()

	logs := &strings.Builder{}
	slow, canceled := slowOn("test/slow")
	client := pipes(t, func(ctx context.Context, cancel context.CancelFunc) jsonrpc2.Handler {
		return gate(ctx, &Session{}, slow, Options{Deadline: cutAfter, Log: xlog.NewConsole(xlog.WithWriter(logs))}, cancel)
	})

	var answer any

	started := time.Now()
	_, err := client.Call(t.Context(), "test/slow", nil, &answer)
	require.Error(t, err)
	require.Less(t, time.Since(started), cutWithin)

	var failure *jsonrpc2.Error
	require.ErrorAs(t, err, &failure)
	require.Equal(t, serverCancelled, failure.Code)
	require.Equal(t, 1, strings.Count(logs.String(), "request timed out"))
	require.Eventually(t, canceled, cutWithin, 10*time.Millisecond)

	_, err = client.Call(t.Context(), "test/fine", nil, &answer)
	require.NoError(t, err)
	require.Equal(t, "still here", answer)
}

// pipes joins a client to a server through two pipes; the server's handler
// is built with the session's cancel. The cleanup closes everything.
func pipes(t *testing.T, server func(ctx context.Context, cancel context.CancelFunc) jsonrpc2.Handler) jsonrpc2.Conn {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	serverRead, clientWrite := io.Pipe()
	clientRead, serverWrite := io.Pipe()
	t.Cleanup(func() {
		cancel()
		_ = serverRead.Close()
		_ = serverWrite.Close()
		_ = clientRead.Close()
		_ = clientWrite.Close()
	})

	serving := jsonrpc2.NewConn(jsonrpc2.NewHeaderStream(rwc{serverRead, serverWrite}))
	serving.Go(ctx, server(ctx, cancel))
	client := jsonrpc2.NewConn(jsonrpc2.NewHeaderStream(rwc{clientRead, clientWrite}))
	client.Go(ctx, jsonrpc2.MethodNotFoundHandler)

	return client
}

// rwc is two pipes as one read-write-closer.
type rwc struct {
	io.Reader
	io.Writer
}

func (rwc) Close() error { return io.EOF }

// crashOn is a handler that crashes (a runtime panic, the shape a bug
// takes) on one method and answers the others.
func crashOn(method string) jsonrpc2.Handler {
	return func(_ context.Context, req *jsonrpc2.Request) (any, error) {
		if req.Method() == method {
			// An index the compiler cannot check: the runtime panics.
			index := len(req.Method())

			return []int{1}[index], nil
		}

		return "still here", nil
	}
}

// slowOn is a handler that waits for its context's cancellation on one
// method and answers the others; the second value reports whether the
// handler saw the cancellation.
func slowOn(method string) (jsonrpc2.Handler, func() bool) {
	var seen atomic.Bool

	return func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		if req.Method() == method {
			<-ctx.Done()
			seen.Store(true)

			return nil, ctx.Err()
		}

		return "still here", nil
	}, seen.Load
}

// FuzzRequests drives the main handlers with arbitrary document paths and
// positions: none of them may panic. The seeds run with every go test; the
// fuzzing itself is `make fuzz-lsp`.
func FuzzRequests(f *testing.F) {
	for _, seed := range []string{
		"x.star", "", "@", "a@v0/", "stroppy/std@v0/stroppy.star", "../x.star", "/packs/a/b@v0/0.1.0/x.star",
		// Inside a call of a builtin: on the callee's name, on the string.
		"call.star",
	} {
		f.Add(seed, uint32(0), uint32(0))
		f.Add(seed, uint32(7), uint32(13))
	}

	f.Add("call.star", uint32(0), uint32(4))
	f.Add("call.star", uint32(0), uint32(14))
	f.Add("call.star", uint32(0), uint32(16))

	f.Fuzz(func(t *testing.T, document string, line, col uint32) {
		space := fuzzWorkspace(t)
		session := &Session{ws: space, Root: "/packs/a/b@v0/0.1.0"}
		params := protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(document)},
			Position:     protocol.Position{Line: line, Character: col},
		}
		ctx := t.Context()

		bounded(t, "at", func() { _, _, _ = session.at(params) })
		bounded(t, "hover", func() { _, _ = session.Hover(ctx, &protocol.HoverParams{TextDocumentPositionParams: params}) })
		bounded(t, "definition", func() {
			_, _ = session.Definition(ctx, &protocol.DefinitionParams{TextDocumentPositionParams: params})
		})
		bounded(t, "references", func() {
			_, _ = session.References(ctx, &protocol.ReferenceParams{TextDocumentPositionParams: params})
		})
		bounded(t, "completion", func() {
			_, _ = session.Completion(ctx, &protocol.CompletionParams{TextDocumentPositionParams: params})
		})
		bounded(t, "rename", func() {
			_, _ = session.Rename(ctx, &protocol.RenameParams{TextDocumentPositionParams: params, NewName: "renamed"})
		})
		bounded(t, "semantic tokens", func() {
			_, _ = session.SemanticTokensFull(ctx, &protocol.SemanticTokensParams{TextDocument: params.TextDocument})
		})
		bounded(t, "symbols", func() {
			_, _ = session.DocumentSymbol(ctx, &protocol.DocumentSymbolParams{TextDocument: params.TextDocument})
		})
		bounded(t, "inlay hints", func() {
			_, _ = session.InlayHint(ctx, &protocol.InlayHintParams{TextDocument: params.TextDocument})
		})
		bounded(t, "formatting", func() {
			_, _ = session.Formatting(ctx, &protocol.DocumentFormattingParams{TextDocument: params.TextDocument})
		})
		bounded(t, "line text", func() { _ = space.LineText(session.path(params.TextDocument.URI), int32(line)) })
	})
}

// bounded fails the test when a handler call outlives fuzzBudget: a hang
// is caught like a panic, by the test, not by a waiting client.
func bounded(t *testing.T, name string, call func()) {
	t.Helper()

	done := make(chan struct{})

	go func() {
		defer close(done)

		call()
	}()

	select {
	case <-done:
	case <-time.After(fuzzBudget):
		t.Fatalf("%s: no answer within %s", name, fuzzBudget)
	}
}

// fuzzWorkspace is a package with an empty file, a broken file and a
// dependency: the shapes that once sliced wrongly.
func fuzzWorkspace(tb testing.TB) *Workspace {
	tb.Helper()

	mod, err := version.ParseModule("a/b@v0")
	require.NoError(tb, err)

	dep, err := version.ParseModule("stroppy/std@v0")
	require.NoError(tb, err)

	ver, _ := version.Parse("0.1.0")

	file, _ := host.NewFile("stroppy.star", []byte("load(\"x.star\", \"x\")\ndef helper():\n    return x\n"))
	closure := host.Closure{}
	closure.Put(dep, ver, map[string]host.File{"stroppy.star": file})

	texts := map[string]string{
		"empty.star":  "",
		"broken.star": "def broken(:\n    pass\n",
		"x.star":      "x = 1\ny = x\nпривет = \"мир\"\n",
		"call.star":   "k = input.int(\"k\", min = 1)\n",
	}

	return Open(NewABI(), mod, closure, texts)
}

// A handler's context outlives the request's answer: the library recycles
// its request object (the request's own context) once the handler returns,
// so the gate hands handlers a context of the session, never the request's.
// A context derived inside a handler (protocol.CancelHandler's
// WithCancel), or kept by a step past its deadline, must stay valid after
// the answer, synchronous gate or not.
func TestAHandlerContextOutlivesItsRequest(t *testing.T) {
	t.Parallel()

	for _, deadline := range []time.Duration{0, time.Minute} {
		t.Run(deadline.String(), func(t *testing.T) {
			t.Parallel()

			kept := make(chan context.Context, keptRequests)
			handler := func(ctx context.Context, _ *jsonrpc2.Request) (any, error) {
				child, stop := context.WithCancel(ctx)
				stop()
				<-child.Done()
				kept <- ctx

				return "ok", nil
			}
			client := pipes(t, func(ctx context.Context, cancel context.CancelFunc) jsonrpc2.Handler {
				return gate(ctx, &Session{}, handler, Options{Deadline: deadline}, cancel)
			})

			var answer any
			for range keptRequests {
				_, err := client.Call(t.Context(), "test/fine", nil, &answer)
				require.NoError(t, err)
			}

			close(kept)

			for ctx := range kept {
				require.NotPanics(t, func() {
					_ = ctx.Done()
					_ = ctx.Value(keptKey{})
					_, stop := context.WithCancel(ctx)
					stop()
				})
			}
		})
	}
}

// keptRequests is how many answered requests' contexts the test reads.
const keptRequests = 64

// keptKey is a context key no one sets.
type keptKey struct{}

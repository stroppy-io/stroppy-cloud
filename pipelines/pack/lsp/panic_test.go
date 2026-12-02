package lsp

import (
	"context"
	"io"
	"strings"
	"testing"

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
	ctx, cancel := context.WithCancel(t.Context())

	serverRead, clientWrite := io.Pipe()
	clientRead, serverWrite := io.Pipe()
	t.Cleanup(func() {
		_ = serverRead.Close()
		_ = serverWrite.Close()
		_ = clientRead.Close()
		_ = clientWrite.Close()
	})

	server := jsonrpc2.NewConn(jsonrpc2.NewHeaderStream(rwc{serverRead, serverWrite}))
	server.Go(ctx, gate(&Session{}, crashOn("test/panic"), nil, cancel, xlog.NewConsole(xlog.WithWriter(logs))))
	client := jsonrpc2.NewConn(jsonrpc2.NewHeaderStream(rwc{clientRead, clientWrite}))
	client.Go(ctx, jsonrpc2.MethodNotFoundHandler)

	var answer any
	_, err := client.Call(ctx, "test/panic", nil, &answer)
	require.Error(t, err)

	var failure *jsonrpc2.Error
	require.ErrorAs(t, err, &failure)
	require.Equal(t, jsonrpc2.InternalError, failure.Code)
	require.Equal(t, 1, strings.Count(logs.String(), "request panicked"))
	require.Contains(t, logs.String(), "runtime/debug.Stack")

	_, err = client.Call(ctx, "test/fine", nil, &answer)
	require.NoError(t, err)
	require.Equal(t, "still here", answer)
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

		_, _, _ = session.at(params)
		_, _ = session.Hover(ctx, &protocol.HoverParams{TextDocumentPositionParams: params})
		_, _ = session.Definition(ctx, &protocol.DefinitionParams{TextDocumentPositionParams: params})
		_, _ = session.References(ctx, &protocol.ReferenceParams{TextDocumentPositionParams: params})
		_, _ = session.Completion(ctx, &protocol.CompletionParams{TextDocumentPositionParams: params})
		_, _ = session.Rename(ctx, &protocol.RenameParams{TextDocumentPositionParams: params, NewName: "renamed"})
		_, _ = session.SemanticTokensFull(ctx, &protocol.SemanticTokensParams{TextDocument: params.TextDocument})
		_, _ = session.DocumentSymbol(ctx, &protocol.DocumentSymbolParams{TextDocument: params.TextDocument})
		_, _ = session.InlayHint(ctx, &protocol.InlayHintParams{TextDocument: params.TextDocument})
		_, _ = session.CodeLens(ctx, &protocol.CodeLensParams{TextDocument: params.TextDocument})
		_, _ = session.Formatting(ctx, &protocol.DocumentFormattingParams{TextDocument: params.TextDocument})
		_ = space.LineText(session.path(params.TextDocument.URI), int32(line))
	})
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

package lsp

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-json-experiment/json"
	"github.com/go-json-experiment/json/jsontext"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
	"github.com/stroppy-io/stroppy-cloud/internal/transport/wstoken"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/lsp"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// stubs answer the door without a registry: every caller is a member, the
// package is a one-file closure, the check passes. The verifier knows the
// tokens of two users ("x" and "x2" are one user's, "y" another's),
// refuses an expired token and everyone once revoked.
type stubVerifier struct {
	revoked atomic.Bool
	expired sync.Map
}

var (
	userA = uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	userB = uuid.MustParse("00000000-0000-0000-0000-00000000000b")
)

func (v *stubVerifier) Verify(_ context.Context, token string) (auth.Actor, error) {
	if _, gone := v.expired.Load(token); gone || v.revoked.Load() {
		return auth.Actor{}, errors.New("token expired or revoked")
	}

	switch token {
	case "x", "x2":
		return auth.Actor{UserID: userA}, nil
	case "y":
		return auth.Actor{UserID: userB}, nil
	default:
		return auth.Actor{}, errors.New("unknown token")
	}
}

type stubOpener struct{}

func (stubOpener) Tenant(context.Context, auth.Actor, string) (tenant.Tenant, error) {
	return tenant.Tenant{}, nil
}

func (stubOpener) Open(context.Context, auth.Actor, string, version.Module, string) (lsp.Options, error) {
	mod, _ := version.ParseModule("a/b@v0")
	ver, _ := version.Parse("0.1.0")

	file, _ := host.NewFile("x.star", []byte("x = 1\ny = x\n"))
	closure := host.Closure{}
	closure.Put(mod, ver, map[string]host.File{"x.star": file})

	return lsp.Options{Pkg: mod, Closure: closure, Root: "/p"}, nil
}

func (stubOpener) Check(context.Context, auth.Actor, string, lsp.Options, string) (string, error) {
	return "ok", nil
}

// session is a client's open session against the door. published receives
// the document of every diagnostics push: the server handles requests
// concurrently, so a test waits for a document's push before asking about
// the text it sent in didOpen.
type session struct {
	client    protocol.Server
	conn      jsonrpc2.Conn
	published chan string
}

// definition is the raw wire answer of a jump (its shape is the test's to
// read: an empty result has no concrete type for the Go client's type set).
func (s *session) definition(ctx context.Context, document string) (string, error) {
	var raw jsontext.Value

	_, err := s.conn.Call(ctx, "textDocument/definition", &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.MustParse(document)},
			Position:     protocol.Position{Line: 1, Character: 4},
		},
	}, &raw)

	return string(raw), err
}

// dial opens a session against the door with the real protocol client.
func dial(t *testing.T, srv *httptest.Server) *session {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/t/ten/packs/lsp?owner=a&name=b&version=0.1.0"
	socket, response, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: wstoken.Offer("x")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = socket.CloseNow() })

	// The door echoes its own protocol alone, never the entry with the token.
	require.Equal(t, wstoken.Protocol, response.Header.Get("Sec-WebSocket-Protocol"))

	conn := jsonrpc2.NewConn(jsonrpc2.NewHeaderStream(&socketIO{socket: socket}))
	client := protocol.ServerDispatcher(conn)
	s := &session{client: client, conn: conn, published: make(chan string, 16)}
	inner := protocol.ClientHandler(protocol.UnimplementedClient{}, nil)
	conn.Go(ctx, func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		if req.Method() == protocol.MethodTextDocumentPublishDiagnostics {
			var params protocol.PublishDiagnosticsParams

			_ = json.Unmarshal(req.Params(), &params)
			s.published <- params.URI.String()
		}

		return inner(ctx, req)
	})

	_, err = client.Initialize(ctx, &protocol.InitializeParams{})
	require.NoError(t, err)

	return s
}

// renew hands the session a fresh token.
func (s *session) renew(ctx context.Context, token string) error {
	_, err := s.conn.Call(ctx, lsp.RenewRequest, lsp.RenewParams{Token: token}, nil)

	return err
}

func (s *session) hover(ctx context.Context) error {
	_, err := s.client.Hover(ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.MustParse("file:///p/x.star")},
			Position:     protocol.Position{Line: 1, Character: 4},
		},
	})

	return err
}

func newDoor(t *testing.T) (*stubVerifier, *httptest.Server) {
	t.Helper()

	verifier := &stubVerifier{}
	srv := httptest.NewServer(New(verifier, stubOpener{}, lsp.DefaultDeadline, xlog.NewConsole(xlog.WithWriter(io.Discard))))
	t.Cleanup(srv.Close)

	return verifier, srv
}

// A member's session works end to end: the handshake, an open, a jump.
func TestDoorServesAMember(t *testing.T) {
	t.Parallel()

	_, srv := newDoor(t)
	s := dial(t, srv)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	require.NoError(t, s.client.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{
		TextDocument: protocol.TextDocumentItem{URI: uri.MustParse("file:///p/x.star"), Text: "x = 1\ny = x\n"},
	}))

	// Every request is detached and concurrent: the push proves the open
	// landed before the jump asks about it.
	select {
	case <-s.published:
	case <-ctx.Done():
		t.Fatal("no diagnostics pushed after didOpen")
	}

	// `x` on line 2 is a use of the line-1 binding: the jump lands on line 1.
	raw, err := s.definition(ctx, "file:///p/x.star")
	require.NoError(t, err)
	require.Contains(t, raw, `"line":0`)
}

// A token revoked mid-session ends the session at its next request: the
// request fails and the connection closes.
func TestDoorRevokedTokenEndsSession(t *testing.T) {
	t.Parallel()

	verifier, srv := newDoor(t)
	s := dial(t, srv)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	require.NoError(t, s.hover(ctx))

	verifier.revoked.Store(true)

	require.Error(t, s.hover(ctx), "a revoked token stops the session")

	select {
	case <-s.conn.Done():
	case <-ctx.Done():
		t.Fatal("the session stayed open after the re-check failed")
	}
}

// A browser's token lives minutes: the client hands the session a fresh
// one before the old expires, and the session outlives the first token.
func TestDoorRenewedTokenKeepsSession(t *testing.T) {
	t.Parallel()

	verifier, srv := newDoor(t)
	s := dial(t, srv)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	require.NoError(t, s.renew(ctx, "x2"))
	verifier.expired.Store("x", true)

	require.NoError(t, s.hover(ctx), "the session goes on with the renewed token")
}

// A renewal never changes who the session is: another user's token, or a
// token the verifier refuses, ends the session.
func TestDoorRefusesForeignRenewal(t *testing.T) {
	t.Parallel()

	for _, token := range []string{"y", "bogus"} {
		t.Run(token, func(t *testing.T) {
			t.Parallel()

			_, srv := newDoor(t)
			s := dial(t, srv)

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			t.Cleanup(cancel)

			require.Error(t, s.renew(ctx, token))

			select {
			case <-s.conn.Done():
			case <-ctx.Done():
				t.Fatal("the session stayed open after a refused renewal")
			}
		})
	}
}

// The token never travels in the URL: a query-string token is refused
// before the upgrade, and a revoked token is refused at the upgrade.
func TestDoorRefusesQueryAndRevokedTokens(t *testing.T) {
	t.Parallel()

	verifier, srv := newDoor(t)

	dialAt(t, srv, "/api/v1/t/ten/packs/lsp?owner=a&name=b&version=0.1.0&token=x", nil, http.StatusUnauthorized)

	verifier.revoked.Store(true)
	dialAt(t, srv, "/api/v1/t/ten/packs/lsp?owner=a&name=b&version=0.1.0", wstoken.Offer("x"), http.StatusUnauthorized)
}

// dialAt dials the door and requires the status of its refusal.
func dialAt(t *testing.T, srv *httptest.Server, path string, protocols []string, want int) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	_, response, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+path, &websocket.DialOptions{Subprotocols: protocols})
	require.Error(t, err)
	require.NotNil(t, response)
	require.Equal(t, want, response.StatusCode)
}

// A document larger than one read of the header stream (4 KiB) must reach
// the server whole: the socket is a byte stream, not a message per read.
// The first shape of the adapter dropped the tail of a long message, the
// framing lost sync and every later request of the session was swallowed.
func TestDoorKeepsALongDocumentOnTheWire(t *testing.T) {
	t.Parallel()

	_, srv := newDoor(t)
	s := dial(t, srv)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	const padding = 200

	text := strings.Repeat("# a comment line padding the document past one read\n", padding) + "x = 1\ny = x\n"
	require.NoError(t, s.client.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{
		TextDocument: protocol.TextDocumentItem{URI: uri.MustParse("file:///p/x.star"), Text: text},
	}))

	// Requests run concurrently on the server: the push proves the text
	// landed before the jump asks about it.
	select {
	case <-s.published:
	case <-ctx.Done():
		t.Fatal("no diagnostics pushed after didOpen")
	}

	var raw jsontext.Value

	_, err := s.conn.Call(ctx, "textDocument/definition", &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.MustParse("file:///p/x.star")},
			Position:     protocol.Position{Line: padding + 1, Character: 4},
		},
	}, &raw)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"line":200`)
}

const (
	// longMessageKiB is a message eight bufio fills of the header stream long.
	longMessageKiB = 32
	// streamRead is the header stream's read size.
	streamRead = 4096
)

// The socket as a byte stream serves a message longer than the reader's
// buffer whole: the tail waits for the next read.
func TestSocketStreamServesALongMessageAcrossReads(t *testing.T) {
	t.Parallel()

	payload := []byte(strings.Repeat("0123456789abcdef", longMessageKiB*64))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}

		defer socket.CloseNow()

		_ = socket.Write(r.Context(), websocket.MessageText, payload)
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	socket, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = socket.CloseNow() })

	got := make([]byte, len(payload))
	_, err = io.ReadFull(bufio.NewReaderSize(&socketIO{socket: socket}, streamRead), got)
	require.NoError(t, err)
	require.Equal(t, payload, got)
}

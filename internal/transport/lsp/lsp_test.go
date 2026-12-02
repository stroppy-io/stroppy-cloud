package lsp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-json-experiment/json/jsontext"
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
// package is a one-file closure, the check passes. The verifier refuses
// everyone once revoked.
type stubVerifier struct{ revoked atomic.Bool }

func (v *stubVerifier) Verify(context.Context, string) (auth.Actor, error) {
	if v.revoked.Load() {
		return auth.Actor{}, errors.New("token revoked")
	}

	return auth.Actor{}, nil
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

// session is a client's open session against the door.
type session struct {
	client protocol.Server
	conn   jsonrpc2.Conn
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

	conn := jsonrpc2.NewConn(jsonrpc2.NewHeaderStream(socketIO{socket: socket}))
	client := protocol.ServerDispatcher(conn)
	conn.Go(ctx, protocol.ClientHandler(protocol.UnimplementedClient{}, nil))

	_, err = client.Initialize(ctx, &protocol.InitializeParams{})
	require.NoError(t, err)

	return &session{client: client, conn: conn}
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
	srv := httptest.NewServer(New(verifier, stubOpener{}, xlog.NewConsole(xlog.WithWriter(io.Discard))))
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

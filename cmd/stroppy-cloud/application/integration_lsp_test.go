//go:build integration

package application

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-json-experiment/json/jsontext"
	"github.com/stretchr/testify/require"
	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/token"
	"github.com/stroppy-io/stroppy-cloud/internal/transport/wstoken"
)

/*
LSP DOOR: the web editor's language server over a WebSocket. The door
applies the registry's rules on every step: a non-member never gets a
socket; a member of one tenant cannot open another tenant's package, over
a new socket or an open session; a definition reaches only the files of
the session's closure (its dependencies, read-only); a token revoked
mid-session ends the session at its next request.
*/

// lspURL is the door's address for a package version.
func lspURL(e *e2e, slug, owner, name, ver string) string {
	return "ws" + strings.TrimPrefix(e.ts.URL, "http") +
		"/api/v1/t/" + slug + "/packs/lsp?owner=" + owner + "&name=" + name + "&version=" + ver
}

// lspSession is one LSP client over the door.
type lspSession struct {
	conn   jsonrpc2.Conn
	client protocol.Server
}

// dialLSP opens a session; the response's status is returned for refusals
// (the door answers before upgrading).
func dialLSP(t *testing.T, e *e2e, tokenValue, url string) (*lspSession, int, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	t.Cleanup(cancel)

	socket, response, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: wstoken.Offer(tokenValue)})
	if err != nil {
		return nil, statusOf(response), err
	}
	t.Cleanup(func() { _ = socket.CloseNow() })

	conn := jsonrpc2.NewConn(jsonrpc2.NewHeaderStream(socketStream{socket: socket}))
	client := protocol.ServerDispatcher(conn)
	conn.Go(ctx, protocol.ClientHandler(protocol.UnimplementedClient{}, nil))

	return &lspSession{conn: conn, client: client}, http.StatusOK, nil
}

// statusOf is a response's status (0 when none came).
func statusOf(response *http.Response) int {
	if response == nil {
		return 0
	}

	return response.StatusCode
}

// socketStream is a WebSocket as the byte stream the header framing wants.
type socketStream struct{ socket *websocket.Conn }

func (s socketStream) Read(buf []byte) (int, error) {
	_, raw, err := s.socket.Read(context.Background())

	return copy(buf, raw), err
}

func (s socketStream) Write(buf []byte) (int, error) {
	err := s.socket.Write(context.Background(), websocket.MessageText, buf)

	return len(buf), err
}

func (s socketStream) Close() error { return s.socket.Close(websocket.StatusNormalClosure, "done") }

// definition is the raw wire answer of a jump at a 0-based position.
func (s *lspSession) definition(ctx context.Context, document string, line, col uint32) (string, error) {
	var raw jsontext.Value

	_, err := s.conn.Call(ctx, "textDocument/definition", &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.MustParse(document)},
			Position:     protocol.Position{Line: line, Character: col},
		},
	}, &raw)

	return string(raw), err
}

// initialize completes the LSP handshake.
func (s *lspSession) initialize(t *testing.T, ctx context.Context) {
	t.Helper()

	_, err := s.client.Initialize(ctx, &protocol.InitializeParams{})
	require.NoError(t, err)
}

func TestIntegrationLSPDoor(t *testing.T) {
	e := e2eServer(t)

	// Two tenants with a package each; the shared std for everyone.
	ownerA := e.person("lsp-a@example.com", "A")
	tenA := e.tenant(ownerA, "Alpha")
	e.member(tenA, ownerA, "admin")
	tokA := e.token(ownerA, tenA)

	ownerB := e.person("lsp-b@example.com", "B")
	tenB := e.tenant(ownerB, "Beta")
	e.member(tenB, ownerB, "admin")
	tokB := e.token(ownerB, tenB)

	// A stranger: a user of another tenant, with a valid token of their own.
	stranger := e.person("lsp-outsider@example.com", "Outsider")
	tenC := e.tenant(stranger, "Gamma")
	e.member(tenC, stranger, "admin")
	strangerTok := e.token(stranger, tenC)

	// std goes to the shared area through the admin door with a CI token
	// (the platform admin mints it); each tenant's package through its door.
	root := e.person("root@example.com", "Root")
	ci, err := e.app.services.Tokens.CreateCI(auth.WithActor(context.Background(), root), root, "lsp-std", nil)
	require.NoError(t, err)

	publishSharedStd(t, e, ci.Secret)
	e.want(e.req("POST", "/api/v1/t/"+tenA.Slug+"/packs:publish", publishBody(t, "alpha/x", alphaFiles(t)), tokA), 200, new(packRelease))
	e.want(e.req("POST", "/api/v1/t/"+tenB.Slug+"/packs:publish", publishBody(t, "beta/y", betaFiles(t)), tokB), 200, new(packRelease))

	// The token never travels in the URL: a query-string token is refused
	// before the upgrade, whatever else the URL says.
	_, status, err := dialLSP(t, e, "", lspURL(e, tenA.Slug, "alpha", "x", "0.1.0")+"&token="+tokA)
	require.Error(t, err, "a query-string token is refused")
	require.Equal(t, http.StatusUnauthorized, status)

	// A stranger (no membership) never gets a socket: refused before the
	// upgrade, with the registry's own answer.
	_, status, err = dialLSP(t, e, strangerTok, lspURL(e, tenB.Slug, "beta", "y", "0.1.0"))
	require.Error(t, err, "the upgrade is refused")
	require.Equal(t, http.StatusForbidden, status)

	// A member of Alpha cannot open Beta's package, under Alpha's door
	// (not found) nor under Beta's (not a member).
	_, status, err = dialLSP(t, e, tokA, lspURL(e, tenA.Slug, "beta", "y", "0.1.0"))
	require.Error(t, err)
	require.Equal(t, http.StatusNotFound, status)

	_, status, err = dialLSP(t, e, tokA, lspURL(e, tenB.Slug, "beta", "y", "0.1.0"))
	require.Error(t, err)
	require.Equal(t, http.StatusForbidden, status)

	// A member's session works: a definition into a dependency (std's
	// release) lands in std's file of the closure; std is shared and
	// read-only.
	ctx, cancel := context.WithTimeout(e.ctx, time.Minute)
	t.Cleanup(cancel)

	session, _, err := dialLSP(t, e, tokA, lspURL(e, tenA.Slug, "alpha", "x", "0.1.0"))
	require.NoError(t, err)
	session.initialize(t, ctx)

	require.NoError(t, session.client.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{
		TextDocument: protocol.TextDocumentItem{
			URI: "file:///packs/alpha/x@v0/0.1.0/x.star", LanguageID: "starlark", Version: 1, Text: string(alphaFiles(t)["x.star"]),
		},
	}))

	// `stroppy` on line 3 of x.star (loaded from std): its definition is in
	// std's file of the closure; std is shared and read-only. The wire
	// answer is read raw: an empty result has no concrete type for the Go
	// client's type set.
	defs, err := session.definition(ctx, "file:///packs/alpha/x@v0/0.1.0/x.star", 2, 10)
	require.NoError(t, err)
	unescaped, err := url.PathUnescape(defs)
	require.NoError(t, err)
	require.Regexp(t, `file:///packs/stroppy/std@v0/[0-9.]+/stroppy\.star`, unescaped)

	// A foreign tenant's file is not in the closure: a path of Beta's
	// package is simply not a document of this session (no jump).
	defs, err = session.definition(ctx, "file:///packs/beta/y@v0/0.1.0/y.star", 0, 0)
	require.NoError(t, err)
	require.JSONEq(t, "[]", defs, "nothing outside the closure")

	// Withdrawal removes a release from resolution, not from history. A
	// reader opens exactly the pinned module, including a different major.
	t.Run("withdrawn major-one release", func(t *testing.T) {
		const ver = "1.0.0-rc.1"
		files := alphaFiles(t)
		files["pack.star"] = []byte(strings.Replace(string(files["pack.star"]), `version = "0.1.0"`, `version = "`+ver+`"`, 1))
		e.want(e.req("POST", "/api/v1/t/"+tenA.Slug+"/packs:publish", publishBody(t, "alpha/x", files), tokA), 200, new(packRelease))
		e.want(e.req("POST", "/api/v1/t/"+tenA.Slug+"/packs/alpha/x/"+ver+":yank", map[string]string{"reason": "fixture"}, tokA), 200, new(packRelease))
		history, _, openErr := dialLSP(t, e, tokA, lspURL(e, tenA.Slug, "alpha", "x", ver))
		require.NoError(t, openErr)
		history.initialize(t, ctx)
		const document = "file:///packs/alpha/x@v1/" + ver + "/x.star"
		// The use in ctx.sleep(seconds(0), step = s_run) jumps to the definition in this version.
		location, jumpErr := history.definition(ctx, document, 9, 35)
		require.NoError(t, jumpErr)
		text, decodeErr := url.PathUnescape(location)
		require.NoError(t, decodeErr)
		require.Contains(t, text, document)
		location, jumpErr = history.definition(ctx, document, 2, 10)
		require.NoError(t, jumpErr)
		text, decodeErr = url.PathUnescape(location)
		require.NoError(t, decodeErr)
		require.Contains(t, text, "/packs/stroppy/std@v0/"+stdVersion(t)+"/stroppy.star")
	})

	// Revoked mid-session: the next request fails and the session ends.
	for _, tk := range sessionTokens(t, e, ownerA) {
		if tk.Prefix == tokenPrefixOf(tokA) {
			require.NoError(t, e.app.services.Tokens.RevokeMine(ctx, ownerA, tk.ID))
		}
	}

	_, err = session.client.Hover(ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: "file:///packs/alpha/x@v0/0.1.0/x.star"},
			Position:     protocol.Position{Line: 1, Character: 4},
		},
	})
	require.Error(t, err, "a revoked token stops the session")
}

// alphaFiles and betaFiles are the tenants' packages: the fixture with the
// package owner equal to the tenant slug.
func alphaFiles(t *testing.T) map[string][]byte { t.Helper(); return ownedFiles(t, "alpha/x") }

func betaFiles(t *testing.T) map[string][]byte { t.Helper(); return ownedFiles(t, "beta/y") }

func ownedFiles(t *testing.T, pkg string) map[string][]byte {
	t.Helper()

	files := xFiles(t)
	files["pack.star"] = []byte(strings.ReplaceAll(xPack(t), "acropack/x", pkg))

	return files
}

// sessionTokens lists the owner's live personal tokens.
func sessionTokens(t *testing.T, e *e2e, owner auth.Actor) []token.Token {
	t.Helper()

	tokens, err := e.app.services.Tokens.Mine(context.Background(), owner)
	require.NoError(t, err)

	return tokens
}

// tokenPrefixOf is the wire token's prefix part.
func tokenPrefixOf(wire string) string {
	_, rest, _ := strings.Cut(wire, "stc_")

	return strings.SplitN(rest, "_", 2)[0]
}

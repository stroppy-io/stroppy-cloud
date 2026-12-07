// Package lsp is the language server's WebSocket door: the web editor
// speaks LSP to the same server the CLI serves over stdio. The socket
// carries the protocol's header framing; a client opens
// /api/v1/t/{slug}/packs/lsp?owner=O&name=N&version=V with its token
// (Authorization: Bearer, or the subprotocol a browser offers — never
// the URL, internal/transport/wstoken) and the server runs the session for
// that package version: its dependencies read-only from the registry, the
// version's files as the initial documents.
package lsp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"go.lsp.dev/jsonrpc2"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
	"github.com/stroppy-io/stroppy-cloud/internal/transport/wstoken"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/lsp"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// errForeignRenewal is a renewal with another caller's token.
var errForeignRenewal = errors.New("lsp: the renewed token belongs to another caller")

// Verifier resolves a bearer token.
type Verifier interface {
	Verify(ctx context.Context, token string) (auth.Actor, error)
}

// Opener is what a session needs from the registry: the tenant membership
// rule, the package's closure and files, and a live check (the §7.3
// checks and the tests) of files as the editor holds them.
type Opener interface {
	// Tenant resolves the tenant for a verified actor and refuses a
	// non-member.
	Tenant(ctx context.Context, actor auth.Actor, tenantSlug string) (tenant.Tenant, error)
	// Open resolves the package version's closure for the tenant and
	// returns it with the version's files.
	Open(ctx context.Context, actor auth.Actor, tenantSlug string, pkg version.Module, ver string) (lsp.Options, error)
	// Check runs the publication checks and the tests over the session's
	// files and returns the verdict as text.
	Check(ctx context.Context, actor auth.Actor, tenantSlug string, opts lsp.Options, file string) (string, error)
}

// Handler is the LSP WebSocket door.
type Handler struct {
	verifier Verifier
	opener   Opener
	log      *xlog.Logger
	// deadline bounds one request of a session (zero bounds nothing).
	deadline time.Duration
	// Origins are allowed WebSocket origins (nil = any).
	Origins []string
}

// New builds the door; deadline bounds one request of a session.
func New(verifier Verifier, opener Opener, deadline time.Duration, log *xlog.Logger) *Handler {
	return &Handler{verifier: verifier, opener: opener, log: log, deadline: deadline}
}

// ServeHTTP validates the request and runs one session.
func (h *Handler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	slug, ok := slugFromPath(request.URL.Path)
	if !ok {
		http.Error(response, "not an lsp path", http.StatusNotFound)

		return
	}

	query := request.URL.Query()

	owner, name, ver := query.Get("owner"), query.Get("name"), query.Get("version")
	if owner == "" || name == "" || ver == "" {
		http.Error(response, "owner, name and version are required", http.StatusBadRequest)

		return
	}

	h.serve(response, request, slug, owner, name, ver)
}

// serve authenticates and runs one session until the client goes away.
func (h *Handler) serve(response http.ResponseWriter, request *http.Request, slug, owner, name, ver string) {
	token, ok := wstoken.FromRequest(request)
	if !ok {
		http.Error(response, "unauthenticated", http.StatusUnauthorized)

		return
	}

	actor, err := h.verifier.Verify(request.Context(), token)
	if err != nil {
		http.Error(response, "unauthenticated", http.StatusUnauthorized)

		return
	}

	// Membership before the upgrade: a caller outside the tenant never
	// gets a socket, whatever it asks for afterwards.
	if _, err := h.opener.Tenant(request.Context(), actor, slug); err != nil {
		h.log.Warn("lsp door refused: " + err.Error())
		http.Error(response, "forbidden", http.StatusForbidden)

		return
	}

	pkg, err := releaseModule(owner, name, ver)
	if err != nil {
		http.Error(response, err.Error(), http.StatusBadRequest)

		return
	}

	opts, err := h.opener.Open(request.Context(), actor, slug, pkg, ver)
	if err != nil {
		http.Error(response, err.Error(), http.StatusNotFound)

		return
	}

	h.finish(&opts, actor, slug, token, pkg, ver)

	socket, err := websocket.Accept(response, request, wstoken.AcceptOptions(h.Origins))
	if err != nil {
		return
	}

	ctx, cancel := context.WithCancel(request.Context())
	defer cancel()

	go func() { <-ctx.Done(); _ = socket.Close(websocket.StatusGoingAway, "server shutdown") }()

	err = lsp.Serve(ctx, jsonrpc2.NewHeaderStream(&socketIO{socket: socket}), opts)
	if err != nil && !errors.Is(err, lsp.ErrClosed) {
		h.log.Warn("lsp session: " + err.Error())
	}
}

func releaseModule(owner, name, ver string) (version.Module, error) {
	parsed, err := version.Parse(ver)
	if err != nil {
		return version.Module{}, err
	}

	return version.ParseModule(fmt.Sprintf("%s/%s@v%d", owner, name, parsed.Major))
}

// finish completes the opener's options with what only the door knows: the
// pack-test command, the session's re-proof, the documents' root and the log.
func (h *Handler) finish(opts *lsp.Options, actor auth.Actor, slug, token string, pkg version.Module, ver string) {
	opts.Command = func(ctx context.Context, file string) (string, error) {
		return h.opener.Check(ctx, actor, slug, *opts, file)
	}

	// Every request on the session proves the token is still valid and the
	// caller still a member: a revoked token ends the session at its next
	// request, not at the next reconnect. The browser's token lives
	// minutes: the client renews it on the session, and a renewal must be
	// the same caller's.
	var current atomic.Pointer[string]

	current.Store(&token)

	opts.Reauth = func(ctx context.Context) error {
		proven, err := h.verifier.Verify(ctx, *current.Load())
		if err != nil {
			return err
		}

		_, err = h.opener.Tenant(ctx, proven, slug)

		return err
	}
	opts.Renew = func(ctx context.Context, fresh string) error {
		proven, err := h.verifier.Verify(ctx, fresh)
		if err != nil {
			return err
		}

		if proven.UserID != actor.UserID || proven.TokenID != actor.TokenID {
			return errForeignRenewal
		}

		if _, err := h.opener.Tenant(ctx, proven, slug); err != nil {
			return err
		}

		current.Store(&fresh)

		return nil
	}

	opts.Root = "/packs/" + pkg.String() + "/" + ver
	// The web editor holds every package's files the same way: a
	// dependency's under /packs/<owner>/<name>@vN/<version>.
	opts.Deps = lsp.Layout{Root: "/packs", Versioned: true, Stubs: "/abi"}
	opts.Log = h.log
	opts.Deadline = h.deadline
}

// slugFromPath reads the tenant slug of /api/v1/t/{slug}/packs/lsp.
func slugFromPath(path string) (string, bool) {
	const mark = "/api/v1/t/"

	at := strings.Index(path, mark)
	if at < 0 {
		return "", false
	}

	rest := path[at+len(mark):]

	slash := strings.IndexByte(rest, '/')
	if slash <= 0 || rest[slash:] != "/packs/lsp" {
		return "", false
	}

	return rest[:slash], true
}

// socketIO is a WebSocket as a byte stream. The header framing reads in
// 4 KiB pieces while a message (a whole document in didOpen) is larger:
// the unread tail of a message waits for the next read, never dropped,
// or the framing loses sync and swallows every later message of the session.
// A blocked read ends with the socket: the door closes it when the request
// that owns the session ends.
type socketIO struct {
	socket *websocket.Conn
	rest   []byte
}

func (s *socketIO) Read(buf []byte) (int, error) {
	for len(s.rest) == 0 {
		_, raw, err := s.socket.Read(context.Background())
		if err != nil {
			return 0, fmt.Errorf("lsp socket read: %w", err)
		}

		s.rest = raw
	}

	n := copy(buf, s.rest)
	s.rest = s.rest[n:]

	return n, nil
}

func (s *socketIO) Write(buf []byte) (int, error) {
	err := s.socket.Write(context.Background(), websocket.MessageText, buf)
	if err != nil {
		return 0, fmt.Errorf("lsp socket write: %w", err)
	}

	return len(buf), nil
}

func (s socketIO) Close() error {
	if err := s.socket.Close(websocket.StatusNormalClosure, "done"); err != nil {
		return fmt.Errorf("lsp socket close: %w", err)
	}

	return nil
}

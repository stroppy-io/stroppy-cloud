package application

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gopherex/xlog"
	"github.com/gopherex/xprobe"
	"github.com/gopherex/xshutdown"

	"github.com/stroppy-io/stroppy-cloud/internal/api"
	"github.com/stroppy-io/stroppy-cloud/internal/build"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/kratos/courier"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	transport "github.com/stroppy-io/stroppy-cloud/internal/transport/http"
	lsptransport "github.com/stroppy-io/stroppy-cloud/internal/transport/lsp"
	"github.com/stroppy-io/stroppy-cloud/internal/transport/ws"
	"github.com/stroppy-io/stroppy-cloud/web"
)

/*
ROOT: config -> observability -> infra -> schema -> services -> transport.
The order is not decorative: the logger is needed by infra, infra by the
services, the services by the transport.

Fail early and loudly: a process that came up without its database would
answer clients with errors while pretending to be alive.
*/

// With http.stop_delay before it, the shutdown fits into the 30 seconds
// Kubernetes gives a stopping pod.
const (
	shutdownTimeout = 20 * time.Second
	drainTimeout    = 15 * time.Second
)

// Application is what has been assembled.
type Application struct {
	cfg      *Config
	log      *xlog.Logger
	infra    *Infra
	services *Services
	shutdown *xshutdown.Manager
	ready    *xprobe.Bool
	fatal    chan error
	// leader runs the loops one replica at a time (workers.go).
	leader *postgres.Leader
	// authMode is decided by handler() before the transport is built;
	// httpHandler decides it itself when a test builds the transport
	// directly.
	authMode authMode
}

// New raises everything except the listener; Run starts it.
func New(ctx context.Context) (*Application, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	log, traceShutdown, err := setupObservability(ctx, cfg)
	if err != nil {
		return nil, err
	}
	manager := xshutdown.New(ctx,
		xshutdown.WithTimeout(shutdownTimeout),
		xshutdown.WithErrorHandler(func(err error) {
			log.Error("shutdown task failed", xlog.ErrorCause(err))
		}),
	)
	manager.RegisterFnErr(traceShutdown)

	infra, err := connectInfra(ctx, &cfg.Infra, log)
	if err != nil {
		return nil, err
	}
	manager.RegisterFnErr(func(context.Context) error { infra.Close(); return nil })

	if cfg.Migrate {
		if err := infra.Postgres.Migrate(ctx); err != nil {
			infra.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
		log.Info("schema applied")
	}

	services, err := buildServices(ctx, cfg, infra, manager, log)
	if err != nil {
		infra.Close()
		return nil, fmt.Errorf("services: %w", err)
	}
	return &Application{
		cfg:      cfg,
		log:      log,
		infra:    infra,
		services: services,
		shutdown: manager,
		ready:    xprobe.NewBool(),
		fatal:    make(chan error, 1),
		leader:   postgres.NewLeader(infra.Postgres.Pool, leaderKey, leaderRetry),
	}, nil
}

// Run raises the listener, then waits for a signal or a fatal failure and
// shuts down within the timeout.
func (a *Application) Run(ctx context.Context) (runErr error) {
	a.log.Info("stroppy-cloud starting", xlog.String("addr", a.cfg.HTTP.Addr))
	defer func() {
		a.ready.Set(false)
		if err := a.shutdown.Stop(); err != nil {
			runErr = stderrors.Join(runErr, fmt.Errorf("shutdown: %w", err))
		}
	}()

	handler, err := a.handler()
	if err != nil {
		return err
	}
	if err := a.serve(ctx, "http", a.cfg.HTTP.Addr, handler); err != nil {
		return err
	}
	// Empty = no internal listener (tests, a stand without Kratos mail).
	if a.cfg.HTTP.InternalAddr != "" {
		if err := a.serve(ctx, "internal http", a.cfg.HTTP.InternalAddr, courier.Handler()); err != nil {
			return err
		}
	}
	a.startWorkers()
	a.ready.Set(true)
	a.log.Info("stroppy-cloud is up")

	signalCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	select {
	case <-signalCtx.Done():
		// A second signal ends the process at once.
		stopSignals()

		return a.leave()
	case err := <-a.fatal:
		return err
	}
}

// leave tells the balancer the server is going and keeps serving while the
// balancer still sends requests here: it learns about a stopping pod later
// than the pod itself, and a closed listener would drop those requests.
func (a *Application) leave() error {
	a.ready.Set(false)
	a.log.Info("stroppy-cloud is stopping", xlog.String("listener closes in", a.cfg.HTTP.StopDelay.String()))

	select {
	case <-time.After(a.cfg.HTTP.StopDelay):
		return nil
	case err := <-a.fatal:
		return err
	}
}

// handler assembles the HTTP surface: the verifier, then the transport. The
// auth mode is decided once here; the proxy and the public config read it.
func (a *Application) handler() (http.Handler, error) {
	a.authMode = resolveAuthMode(a.cfg.Auth, a.cfg.Dev)
	chain := verifierChain{tokens: a.services.Tokens}

	if a.authMode.Kratos {
		kratos, err := newKratosVerifier(&a.cfg.Auth, a.services.Profiles, a.services.Tenants, a.log)
		if err != nil {
			return nil, err
		}

		chain.kratos = kratos

		a.log.Info("kratos is active",
			xlog.String("jwks", a.cfg.Auth.JWKSFile+""+a.cfg.Auth.JWKSURL),
			xlog.String("issuer", a.cfg.Auth.Issuer))
	}

	if a.authMode.Mode == modeDev {
		dev, err := newDevVerifier(&a.cfg.Dev, a.services.Profiles, a.services.Tenants, a.log)
		if err != nil {
			return nil, err
		}

		chain.dev = dev

		a.log.Warn(devWarning, xlog.Int("users", len(a.cfg.Dev.Users)))
	}

	return a.httpHandler(chain)
}

// devWarning names the exposure development tokens bring: the tokens are
// the passwords, and dev mode has no other sign-in.
const devWarning = "DEV MODE: static tokens log in, Kratos is not asked — never expose this installation"

// httpHandler is the transport over an already-built verifier: the API
// server, the SPA and the probes. Tests build it with a verifier of their
// own.
// lspDoor is the web editor's language server: the same server the CLI
// serves over stdio, over a WebSocket, for a package version of the
// registry.
func (a *Application) lspDoor(verifier api.Verifier, handler *api.Handler) http.Handler {
	door := lsptransport.New(verifier, api.NewPackOpener(handler), a.cfg.Infra.Packs.LSPRequestTimeout, a.log)
	door.Origins = a.cfg.HTTP.CORSOrigins

	return door
}

func (a *Application) httpHandler(verifier api.Verifier) (http.Handler, error) {
	// The auth mode decides the public config and the proxy together; a
	// test that builds the transport directly gets the same decision.
	mode := a.authMode
	if mode.Mode == "" {
		mode = resolveAuthMode(a.cfg.Auth, a.cfg.Dev)
		a.authMode = mode
	}
	handler := api.New(api.Deps{
		Profiles:    a.services.Profiles,
		Tenants:     a.services.Tenants,
		Tokens:      a.services.Tokens,
		Audit:       a.services.Audit,
		Settings:    a.services.Settings,
		Providers:   a.services.Providers,
		Leaks:       a.services.Leaks,
		Webhooks:    a.services.Webhooks,
		Runs:        a.services.Runs,
		Schedules:   a.services.Schedules,
		Shares:      a.services.Shares,
		Compare:     a.services.Compare,
		Admin:       a.services.Admin,
		Observe:     a.services.Observe,
		Shell:       a.services.Shell,
		Packages:    a.services.Packs,
		PackPages:   a.services.PackPages,
		PackLibrary: a.services.PackLibrary,
		Queries:     a.services.Queries,
		PackRating:  a.services.PackRating,

		Stands:    a.services.Stands,
		StandRuns: a.services.StandRuns,
		LogsQL:    a.services.LogsQL,
		Live:      a.services.Projector,
		Progress:  a.services.Progress,
		Schemas:   a.services.Schemas,
		Public: api.PublicConfig{
			AuthMode: mode.Mode, KratosPublicURL: mode.publicKratosURL(a.cfg.Auth.KratosPublicURL),
			TenantCreation: "anyone", PublicRating: true, Examples: true, DemoReportURL: a.cfg.DemoReportURL,
			EmbedOrigins: a.cfg.HTTP.PublicCORSOrigins,
		},
		Probes:    a.infra.Probes(),
		Pipelines: pipelineReadiness{p: a.services.Pipelines, enabled: a.cfg.Infra.Pipelines.Dir != ""},
		StartedAt: time.Now().UTC(),
		Log:       a.log,
	})
	apiServer, err := oas.NewServer(handler, api.NewSecurity(verifier),
		oas.WithPathPrefix(""),
		oas.WithErrorHandler(api.ErrorHandler(handler)),
		oas.WithMiddleware(api.UsersMiddleware(handler)),
	)
	if err != nil {
		return nil, fmt.Errorf("api server: %w", err)
	}

	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return nil, fmt.Errorf("web dist: %w", err)
	}

	alive := xprobe.NewBool()
	alive.Set(true)
	a.shutdown.RegisterFnErr(func(context.Context) error { alive.Set(false); return nil })

	socket := ws.New(verifier, api.NewStreams(handler), a.log, a.shutdown.Context)
	socket.Origins = a.cfg.HTTP.CORSOrigins
	if a.cfg.HTTP.WSPoll > 0 {
		socket.Poll = a.cfg.HTTP.WSPoll
	}
	// The proxy follows the auth mode: mounted whenever Kratos is the
	// sign-in, development tokens beside it or not.
	return transport.New(transport.Deps{
		API:            api.RetryAfter(api.AcceptMiddleware(apiServer)),
		WS:             socket,
		LSP:            a.lspDoor(verifier, handler),
		KratosUpstream: mode.KratosUpstream,
		PublicConfig:   a.publicConfig(),
		SPA:            dist,
		Liveness:       alive,
		Readiness:      xprobe.All(a.infra.Probe(), a.ready),
		CORSOrigins:    a.cfg.HTTP.CORSOrigins,
		PublicOrigins:  a.cfg.HTTP.PublicCORSOrigins,
		Log:            a.log,
	})
}

// publicConfig is what the SPA needs before login: the auth mode and where
// the browser reaches Kratos. The mode is the one the proxy and the
// verifier were built with.
func (a *Application) publicConfig() http.Handler {
	mode := a.authMode
	if mode.Mode == "" {
		mode = resolveAuthMode(a.cfg.Auth, a.cfg.Dev)
	}
	body, _ := json.Marshal(map[string]any{ //nolint:errcheck // static map
		"auth_mode": mode.Mode,
		"kratos":    map[string]string{"public_url": mode.publicKratosURL(a.cfg.Auth.KratosPublicURL)},
		"version":   map[string]string{"version": buildVersion(), "commit": buildCommit()},
	})
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(body) //nolint:errcheck // client went away
	})
}

// serve starts a listener under the shutdown manager.
func (a *Application) serve(ctx context.Context, name, addr string, handler http.Handler) error {
	srv := transport.Server(addr, handler)
	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	a.shutdown.Go(func(ctx context.Context) {
		go func() {
			<-ctx.Done()
			shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), drainTimeout)
			defer cancel()
			if err := srv.Shutdown(shutCtx); err != nil {
				a.log.Error(name+": server shutdown", xlog.ErrorCause(err))
			}
		}()
		a.log.Info(name+" listening", xlog.String("addr", addr))
		if err := srv.Serve(listener); err != nil && !stderrors.Is(err, http.ErrServerClosed) {
			a.fail(name+" server", err)
		}
	})
	return nil
}

func (a *Application) fail(component string, err error) {
	a.ready.Set(false)
	select {
	case a.fatal <- fmt.Errorf("%s: %w", component, err):
	default:
	}
}

func buildVersion() string { return build.Version }
func buildCommit() string  { return build.Commit }

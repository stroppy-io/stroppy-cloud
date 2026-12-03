package application

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/gopherex/xlog"
	"github.com/gopherex/xshutdown"

	"github.com/stroppy-io/stroppy-cloud/internal/api"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/admin"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compare"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/dbkind"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/examples"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/profile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/rating"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/schedule"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/settings"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/share"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/shell"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/suite"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/token"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/webhook"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/blobs"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/executor"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/graphene"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/mail"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/pipelines"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/schemas"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/victorialogs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/logsql"
)

/*
COMPOSITION: repositories over the ctx-aware executor, services over
repositories. Everything below this line is a value the transport receives
ready-made.
*/

// Services is the assembled application core.
type Services struct {
	Profiles  *profile.Service
	Tenants   *tenant.Service
	Tokens    *token.Service
	Audit     *audit.Service
	Settings  *settings.Service
	Providers *provider.Service
	Webhooks  *webhook.Service
	Schemas   *schemas.Registry
	Catalog   *catalog.Catalog
	Library   *library.Service
	Runs      *run.Service
	Projector *run.Projector
	Suites    *suite.Service
	SuiteProj *suite.Projector
	Schedules *schedule.Service
	Shares    *share.Service
	Compare   *compare.Service
	Rating    *rating.Service
	Admin     *admin.Service
	Pipelines *pipelines.Pusher
	Examples  *examples.Service
	Observe   *observe.Service
	Shell     *shell.Service
	// Packs is the package registry; the executor pool is closed on stop.
	Packs *packages.Service
	// LogsQL validates LogsQL expressions through the installation's
	// VictoriaLogs (the editor's live checks use it in this process).
	LogsQL check.LogsQL
	// Dispatcher delivers webhooks; started by the worker loop.
	Dispatcher *webhook.Dispatcher
}

func buildServices(ctx context.Context, cfg *Config, infra *Infra, manager *xshutdown.Manager, log *xlog.Logger) (*Services, error) {
	db := infra.Postgres.TxDB
	tx := postgres.NewTransactor(infra.Postgres.Tx)
	auditSvc := audit.NewService(repositories.NewAuditRepo(db), middleware.GetReqID)
	tokenRepo := repositories.NewTokenRepo(db)
	tenants := tenant.NewService(repositories.NewTenantRepo(db), namespaces{infra.Graphene}, tokenRepo, tx, auditSvc, nil).
		WithMailer(inviteMailer{sender: mail.New(&cfg.Mail, log), publicURL: cfg.HTTP.PublicURL, log: log})
	registry := schemas.New()
	cat, err := catalog.New(ctx, registry, registry, dbkind.Databases())
	if err != nil {
		return nil, err
	}
	webhookRepo := repositories.NewWebhookRepo(db)
	// background: detached work under the shutdown manager's context, so a
	// stop waits for verifications in flight (bounded by its timeout).
	background := func(fn func(ctx context.Context)) { manager.Go(fn) }
	providerRepo := repositories.NewProviderRepo(db, tx)
	providers := provider.NewService(
		providerRepo, infra.Graphene, probePipelines{infra.Graphene}, registry,
		tenants, graphene.WithNamespace, auditSvc, background,
	)
	tenants.WithProviderCleanup(providers)
	settingsSvc := settings.NewService(repositories.NewSettingsRepo(db), tenants)
	lib := library.NewService(repositories.NewLibraryRepo(db), registry, cat, tenants, providerRepo, auditSvc)
	webhooks := webhook.NewService(webhookRepo, tenants, auditSvc)
	compiler := compile.NewService(registry, cat, lib)
	compiler.RegistryMirror = cfg.Infra.RegistryMirror
	runRepo := repositories.NewRunRepo(db, tx)
	runs := run.NewService(runRepo, infra.Graphene, tenants, lib, providers, compiler, webhooks, auditSvc, graphene.WithNamespace)
	projector := run.NewProjector(runRepo, infra.Graphene, webhooks, graphene.WithNamespace, log)
	suiteRepo := repositories.NewSuiteRepo(db)
	suites := suite.NewService(suiteRepo, runs, runRepo, infra.Graphene, tenants, lib, webhooks, auditSvc, graphene.WithNamespace)
	suiteProj := suite.NewProjector(suiteRepo, runRepo, webhooks, log)
	schedules := schedule.NewService(repositories.NewScheduleRepo(db), tenants, scheduleLauncher{runs: runs, suites: suites, lib: lib}, auditSvc, log)
	lib.WithTestUsers(testUsers{suites: suites, schedules: suiteRepo})
	cmp := compare.NewService(runRepo, tenants, cat)
	shares := share.NewService(repositories.NewShareRepo(db), runRepo, suites, cmp, tenants, registry, auditSvc, cfg.HTTP.PublicURL)
	ratings := rating.NewService(runRepo, tenants, cat, shares)
	tenantRepo := repositories.NewTenantRepo(db)
	adminSvc := admin.NewService(repositories.NewAdminRepo(db), tenantRepo, repositories.NewProfileRepo(db), runRepo, runs, namespaces{infra.Graphene}, probeComponents{infra}, auditSvc, cfg.AdminEmails, infra.Graphene, graphene.WithNamespace)
	var runner pipelines.Runner = pipelines.ExecRunner{
		Dir: cfg.Infra.Pipelines.Dir, Cfg: &cfg.Infra.Graphene, Timeout: cfg.Infra.Pipelines.PushTimeout,
		BaseImage: cfg.Infra.Pipelines.BaseImage,
	}
	if cfg.Infra.Pipelines.Runner != nil {
		runner = cfg.Infra.Pipelines.Runner
	}
	pusher := pipelines.New(runner, repositories.NewPipelineRepo(db), tenantNamespaces{tenantRepo}, log)
	tenants.WithPipelines(pusher)
	pusher.OnSynced(func(string) { runs.Nudge() })
	readiness := pipelineReadiness{p: pusher, enabled: cfg.Infra.Pipelines.Dir != ""}
	runs.WithQueue(readiness, suiteConcurrency{suiteRepo}, log)
	providers.WithPipelineReadiness(func(ctx context.Context, ns string) bool {
		ready, _ := readiness.PipelinesReady(ctx, ns)
		return ready
	})
	projector.OnFinish(runs.Nudge)
	adminSvc.WithPipelines(pusherStates{pusher})
	tokens := token.NewService(tokenRepo, tenants, auditSvc, adminSvc)
	observeSvc := observe.NewService(runs, graphene.NewLogs(infra.Graphene), graphene.NewMetrics(infra.Graphene), cat)
	projector.WithTelemetry(observeSvc)

	// One VictoriaLogs for every LogsQL question: the workers' publication
	// checks and the editor's live checks.
	logsTarget := logsql.Target{URL: cfg.Infra.Packs.VictoriaLogsURL, Timeout: cfg.Infra.Packs.LogsQLTimeout}

	packs, err := buildPacks(ctx, cfg, infra, tenants, adminSvc, auditSvc, manager, logsTarget)
	if err != nil {
		return nil, err
	}

	return &Services{
		Profiles:   profile.NewService(repositories.NewProfileRepo(db)),
		Tenants:    tenants,
		Tokens:     tokens,
		Audit:      auditSvc,
		Settings:   settingsSvc,
		Library:    lib,
		Providers:  providers,
		Webhooks:   webhooks,
		Runs:       runs,
		Projector:  projector,
		Suites:     suites,
		SuiteProj:  suiteProj,
		Schedules:  schedules,
		Shares:     shares,
		Compare:    cmp,
		Rating:     ratings,
		Admin:      adminSvc,
		Pipelines:  pusher,
		Examples:   examples.NewService(lib, suites),
		Observe:    observeSvc,
		Shell:      shell.NewService(graphene.NewPty(infra.Graphene)),
		Packs:      packs,
		LogsQL:     victorialogs.New(logsTarget),
		Schemas:    registry,
		Catalog:    cat,
		Dispatcher: webhook.NewDispatcher(webhookRepo),
	}, nil
}

// buildPacks assembles the package registry: the executor pool over this
// binary, the blob store, the repositories and the service.
func buildPacks(
	ctx context.Context, cfg *Config, infra *Infra, tenants *tenant.Service, admins *admin.Service,
	auditSvc *audit.Service, manager *xshutdown.Manager, logs logsql.Target,
) (*packages.Service, error) {
	database := infra.Postgres.TxDB

	pool, err := executor.New(executor.Config{
		Worker: cfg.Infra.Packs.WorkerCommand,
		Pool:   cfg.Infra.Packs.ExecutorPool, MemoryMB: cfg.Infra.Packs.ExecutorMemoryMB,
		Timeout: cfg.Infra.Packs.ExecutorTimeout + time.Minute,
		Limits: host.Limits{
			MaxSteps: cfg.Infra.Packs.MaxSteps, Timeout: cfg.Infra.Packs.ExecutorTimeout,
			MaxOutputBytes: outputBytes(cfg.Infra.Packs.MaxOutputBytes),
		},
		Logs: logs,
	})
	if err != nil {
		return nil, err
	}

	manager.RegisterFnErr(func(context.Context) error {
		pool.Close()

		return nil
	})

	store, err := blobs.NewS3(cfg.Infra.Packs.S3)
	if err != nil {
		pool.Close()

		return nil, err
	}

	if err := ensureBucket(ctx, store); err != nil {
		pool.Close()

		return nil, err
	}

	repo := repositories.NewPackRepo(database)
	access := registryAccess{tenants: tenants, admins: admins}

	return packages.NewService(repo, store, pool, access, auditSvc), nil
}

// The bucket wait: the local stand's S3 may still be starting when the
// server comes up.
const (
	bucketWaitMax     = time.Minute
	bucketWaitStep    = time.Second
	bucketWaitCeiling = 8 * time.Second
	bucketWaitFactor  = 2
)

// ensureBucket creates the blob store's bucket when missing, waiting for
// the store to answer for up to a minute.
func ensureBucket(ctx context.Context, store *blobs.S3) error {
	ctx, cancel := context.WithTimeout(ctx, bucketWaitMax)
	defer cancel()

	for wait := bucketWaitStep; ; wait = min(bucketWaitFactor*wait, bucketWaitCeiling) {
		err := store.EnsureBucket(ctx)
		if err == nil {
			return nil
		}

		if ctx.Err() != nil {
			return err
		}

		if !sleep(ctx, wait) {
			return err
		}
	}
}

// sleep waits for d or the context's end; false when the context ended.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// registryAccess adapts the tenant and admin services to the registry's
// Access port.
type registryAccess struct {
	tenants *tenant.Service
	admins  *admin.Service
}

func (r registryAccess) RoleIn(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID,
) (string, string, error) {
	return r.tenants.RoleIn(ctx, actor, tenantID)
}

// outputBytes is the output cap as an int (saturating at the platform's
// maximum; a cap above that is a cap anyway).
func outputBytes(v uint64) int {
	if v > uint64(math.MaxInt32) {
		return math.MaxInt32
	}

	return int(v)
}

func (r registryAccess) IsPlatformAdmin(ctx context.Context, actor auth.Actor) (bool, error) {
	return r.admins != nil && r.admins.IsAdmin(ctx, actor), nil
}

func (r registryAccess) IsCIToken(_ context.Context, actor auth.Actor) (bool, error) {
	return token.IsCI(actor), nil
}

// probePipelines runs the two probe pipelines through Graphene.
type probePipelines struct{ c *graphene.Client }

func (p probePipelines) Verify(ctx context.Context, runID string, params provider.VerifyParams) (provider.VerifyResult, error) {
	var out provider.VerifyResult
	err := p.c.RunOnce(ctx, runID, graphene.PipelineProviderVerify, params, &out, map[string]string{"stroppy.io/kind": "provider-verify"})
	return out, err
}

func (p probePipelines) Quotas(ctx context.Context, runID string, params provider.QuotasParams) (provider.QuotasResult, error) {
	var out provider.QuotasResult
	err := p.c.RunOnce(ctx, runID, graphene.PipelineQuotas, params, &out, map[string]string{"stroppy.io/kind": "quotas"})
	return out, err
}

// probeComponents adapts the dependency probes to the admin status page.
type probeComponents struct{ infra *Infra }

func (p probeComponents) Check(ctx context.Context) map[string]admin.Component {
	out := map[string]admin.Component{}
	for name, probe := range p.infra.Probes() {
		st := probe.Check(ctx)
		c := admin.Component{Status: "ok"}
		if !st.OK() {
			c.Status, c.Detail = "down", st.String()
		}
		out[name] = c
	}
	return out
}

// tenantNamespaces lists every live tenant's namespace for the push worker.
type tenantNamespaces struct{ repo *repositories.TenantRepo }

func (t tenantNamespaces) Namespaces(ctx context.Context) ([]string, error) {
	return t.repo.Namespaces(ctx)
}

// pipelineReadiness tells the run queue whether a namespace has this
// server's pipelines; without a pipeline directory nothing is pushed and
// the namespaces are taken as they are (local stand, tests).
type pipelineReadiness struct {
	p       *pipelines.Pusher
	enabled bool
}

func (r pipelineReadiness) PipelinesReady(ctx context.Context, ns string) (ready bool, status string) {
	if !r.enabled {
		return true, ""
	}
	st := r.p.Ready(ctx, ns)
	return st.Status == "synced", st.Status
}

// TenantPipelines is the push state for the tenant's dashboard.
func (r pipelineReadiness) TenantPipelines(ctx context.Context, ns string) api.PipelinePush {
	if !r.enabled {
		return api.PipelinePush{Status: "synced", Pushed: len(pipelines.Pipelines), Total: len(pipelines.Pipelines)}
	}
	st := r.p.Ready(ctx, ns)
	return api.PipelinePush{Status: st.Status, Pushed: st.Pushed, Total: st.Total, Error: st.Error}
}

// suiteConcurrency reads a suite run's cell concurrency for the run queue.
type suiteConcurrency struct{ repo *repositories.SuiteRepo }

func (s suiteConcurrency) SuiteConcurrency(ctx context.Context, id uuid.UUID) (int, error) {
	r, err := s.repo.RunByID(ctx, id)
	if err != nil {
		return 0, err
	}
	return r.Concurrency, nil
}

// pusherStates adapts the push worker to the admin status page.
type pusherStates struct{ p *pipelines.Pusher }

func (a pusherStates) Revision() string                            { return a.p.Revision() }
func (a pusherStates) Sync(ctx context.Context, ns string) bool    { return a.p.Sync(ctx, ns) }
func (a pusherStates) SyncAll(ctx context.Context, force bool) int { return a.p.SyncAll(ctx, force) }

func (a pusherStates) States(ctx context.Context) ([]admin.Namespace, error) {
	states, err := a.p.States(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]admin.Namespace, 0, len(states))
	for _, st := range states {
		out = append(out, admin.Namespace{Namespace: st.Namespace, Status: st.Status, Revision: st.Revision, Error: st.Error, PushedAt: st.PushedAt})
	}
	return out, nil
}

func (p probePipelines) Configure(ctx context.Context, runID string, params provider.ConfigureParams) (provider.VerifyResult, error) {
	err := p.c.StartRun(ctx, runID, graphene.PipelineProviderConfig, params, map[string]string{"stroppy.io/kind": "provider-config"})
	if err != nil && connect.CodeOf(err) != connect.CodeAlreadyExists {
		return provider.VerifyResult{}, err
	}
	raw, failure, err := p.c.RunClose(ctx, runID)
	if err != nil {
		return provider.VerifyResult{}, err
	}
	if failure != "" {
		return provider.VerifyResult{OK: false, Error: failure}, nil
	}
	var out provider.VerifyResult
	err = json.Unmarshal(raw, &out)
	return out, err
}

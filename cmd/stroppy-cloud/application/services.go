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
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packlibrary"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packpages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrating"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/presets"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/profile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/queries"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/rating"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/schedule"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/settings"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/share"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/shell"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/stands"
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
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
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
	Observe   *observe.Service
	Shell     *shell.Service
	// Packs is the package registry; the executor pool is closed on stop.
	Packs *packages.Service
	// Stands is the stand entity (design §9); StandRuns launches its runs.
	Stands    *stands.Service
	StandRuns *stands.Operations
	// PackRuns prepares the input of a stroppy-pack-run run.
	PackRuns    *packrun.Service
	PackPages   *packpages.Service
	PackLibrary *packlibrary.Service
	// Queries are the tenants' saved queries over recorded results.
	Queries *queries.Service
	// PackRating ranks package versions over recorded results.
	PackRating *packrating.Service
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
	lib.WithTestUsers(testUsers{suites: suites, schedules: suiteRepo})
	cmp := compare.NewService(runRepo, tenants, cat)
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
	logs, metrics := graphene.NewLogs(infra.Graphene), graphene.NewMetrics(infra.Graphene)
	observeSvc := observe.NewService(runs, logs, metrics, cat).WithTraces(graphene.NewTraces(infra.Graphene))
	projector.WithTelemetry(observeSvc)

	// One VictoriaLogs for every LogsQL question: the workers' publication
	// checks and the editor's live checks.
	logsTarget := logsql.Target{URL: cfg.Infra.Packs.VictoriaLogsURL, Timeout: cfg.Infra.Packs.LogsQLTimeout}

	packs, packExecutor, err := buildPacks(ctx, cfg, infra, tenants, adminSvc, auditSvc, manager, logsTarget)
	if err != nil {
		return nil, err
	}

	packRatings := packrating.NewService(repositories.NewResultRepo(db), packs, time.Now)

	packPages, err := packpages.New(runs, packs, packs, graphene.NewPackSources(infra.Graphene, metrics, logs), time.Now)
	if err != nil {
		return nil, err
	}

	// A publication of a package run reads its report page, so the shares
	// are assembled once the package pages are.
	adminSvc.WithPackPages(packPages)
	shares := share.NewService(repositories.NewShareRepo(db), runRepo, suites, cmp, tenants, registry, packPages,
		auditSvc, cfg.HTTP.PublicURL)
	ratings := rating.NewService(runRepo, tenants, cat, shares)

	packruns := packrun.NewService(packRunConfigOf(cfg), packs, providers, infra.Graphene, tokens, graphene.WithNamespace)

	standRepo := repositories.NewStandRepo(db)
	standSvc := stands.NewService(standRepo, standRepo, infra.Graphene, tenants, auditSvc)
	standSvc.WithPackLeases(standRepo)

	resultRecorder := packPages.Recorder(repositories.NewResultRepo(db))
	admission := run.NewPackAdmission(packruns, packs, packExecutor, infra.Graphene, standSvc, resultRecorder)
	runs.WithPackAdmission(admission)
	projector.WithPackAdmission(admission)

	standRuns := stands.NewOperations(
		standRepo, tenants,
		standLauncher{g: infra.Graphene, tenants: tenants, runs: packruns, cfg: cfg},
		standRunsSource{runs: packruns, tenants: tenants, cfg: cfg},
	)

	packLibrary := packlibrary.New(repositories.NewPackLibraryRepo(db), tenants, presets.NewResolver(packs), runs)
	packLibrary.WithProfiles(repositories.NewProviderRepo(db, tx))
	tenantQueries := queries.NewService(
		repositories.NewTenantQueryRepo(db), repositories.NewTenantQueryRepo(db), tenants, time.Now,
	)
	scheduleTargets := scheduleLauncher{runs: runs, suites: suites, lib: lib, packs: packLibrary}
	schedules := schedule.NewService(repositories.NewScheduleRepo(db), tenants, scheduleTargets, auditSvc, log)
	return &Services{
		Profiles:    profile.NewService(repositories.NewProfileRepo(db)),
		Tenants:     tenants,
		Tokens:      tokens,
		Audit:       auditSvc,
		Settings:    settingsSvc,
		Library:     lib,
		Providers:   providers,
		Webhooks:    webhooks,
		Runs:        runs,
		Projector:   projector,
		Suites:      suites,
		SuiteProj:   suiteProj,
		Schedules:   schedules,
		Shares:      shares,
		Compare:     cmp,
		Rating:      ratings,
		PackRating:  packRatings,
		Admin:       adminSvc,
		Pipelines:   pusher,
		Observe:     observeSvc,
		Shell:       shell.NewService(graphene.NewPty(infra.Graphene)),
		Packs:       packs,
		PackRuns:    packruns,
		PackPages:   packPages,
		PackLibrary: packLibrary,
		Queries:     tenantQueries,
		Stands:      standSvc,
		StandRuns:   standRuns,
		LogsQL:      victorialogs.New(logsTarget),
		Schemas:     registry,
		Catalog:     cat,
		Dispatcher:  webhook.NewDispatcher(webhookRepo),
	}, nil
}

// standRunInput is the run input of an enrollment — no test, no closure —
// from the settings: the machines, the ladder and the limits. The
// registry's secret is named by the stands service per run.
func standRunInput(cfg *Config) func(string) spec.PackRun {
	runSettings := cfg.Infra.Packs.Run

	return func(tenant string) spec.PackRun {
		return spec.PackRun{
			Tenant: tenant, Registry: spec.Registry{URL: cfg.HTTP.PublicURL},
			Machines: spec.MachineDefaults{
				Image: runSettings.Machines.Image, DiskType: runSettings.Machines.DiskType, Zone: runSettings.Machines.Zone,
			},
			Lineup: runSettings.Lineup,
			Limits: spec.PackLimits{
				RunTimeoutMS: runSettings.RunTimeout.Milliseconds(), StepTimeoutFactor: runSettings.StepTimeoutFactor,
				StepTimeoutSlackMS: runSettings.StepTimeoutSlack.Milliseconds(),
				PauseTimeoutMS:     runSettings.PauseTimeout.Milliseconds(),
				MaxSteps:           cfg.Infra.Packs.MaxSteps, MaxRecords: runSettings.MaxRecords,
				MaxMachines: runSettings.MaxMachines,
			},
		}
	}
}

// standRunsSource is how the run of a stand operation is born on the
// server: an enrollment from the settings, a deployment from the pack-run
// preparation (a tenant id becomes the preparation's scope).
type standRunsSource struct {
	runs    *packrun.Service
	tenants *tenant.Service
	cfg     *Config
}

// Enrollment is the settings' input of an enrollment.
func (p standRunsSource) Enrollment(slug string) spec.PackRun { return standRunInput(p.cfg)(slug) }

func (p standRunsSource) Prepare(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, test string, inputs map[string]any,
) (spec.PackRun, error) {
	slug, _, err := p.tenants.RoleIn(ctx, actor, tenantID)
	if err != nil {
		return spec.PackRun{}, err
	}

	namespace, err := p.tenants.NamespaceOf(ctx, tenantID)
	if err != nil {
		return spec.PackRun{}, err
	}

	prepared, err := p.runs.Prepare(ctx, actor,
		packrun.Scope{ID: tenantID, Slug: slug, Namespace: namespace}, packrun.Request{Test: test, Inputs: inputs})
	if err != nil {
		return spec.PackRun{}, err
	}

	return prepared.Run, nil
}

// standLauncher starts a stand operation's run: the registry token is
// minted for it, and Graphene starts the interpreter in the tenant's
// namespace.
type standLauncher struct {
	g       *graphene.Client
	tenants *tenant.Service
	runs    *packrun.Service
	cfg     *Config
}

func (l standLauncher) Launch(
	ctx context.Context, namespace string, tenantID uuid.UUID, input *spec.PackRun, labels map[string]string,
) error {
	scope := packrun.Scope{ID: tenantID, Slug: input.Tenant, Namespace: namespace}
	if _, err := l.runs.MintRegistryToken(ctx, scope, input.RunID, input.Registry.TokenSecret); err != nil {
		return err
	}

	return l.g.StartRun(graphene.WithNamespace(ctx, namespace), input.RunID, graphene.PipelinePackRun, input, labels)
}

// packRunConfigOf is what every pack run is prepared with, from the settings.
func packRunConfigOf(cfg *Config) *packrun.Config {
	runSettings := cfg.Infra.Packs.Run

	classes := make(map[string]string, len(runSettings.Machines.DiskClasses))
	for _, class := range runSettings.Machines.DiskClasses {
		classes[class.Class] = class.Type
	}

	return &packrun.Config{
		PublicURL: cfg.HTTP.PublicURL, MetricsURL: runSettings.MetricsURL, TokenGrace: runSettings.TokenGrace,
		Limits: spec.PackLimits{
			RunTimeoutMS: runSettings.RunTimeout.Milliseconds(), StepTimeoutFactor: runSettings.StepTimeoutFactor,
			StepTimeoutSlackMS: runSettings.StepTimeoutSlack.Milliseconds(),
			ProgressIntervalMS: runSettings.ProgressInterval.Milliseconds(),
			PauseTimeoutMS:     runSettings.PauseTimeout.Milliseconds(), MaxSteps: cfg.Infra.Packs.MaxSteps,
			MaxRecords: runSettings.MaxRecords, MaxMachines: runSettings.MaxMachines,
		},
		Machines: spec.MachineDefaults{
			Image: runSettings.Machines.Image, DiskType: runSettings.Machines.DiskType, Zone: runSettings.Machines.Zone,
			DiskClasses: classes,
		},
		Lineup: runSettings.Lineup,
		Calibration: spec.Calibration{
			Image: runSettings.Calibration.Image, Version: runSettings.Calibration.Version,
			ReferenceST: runSettings.Calibration.ReferenceST, StealThreshold: runSettings.Calibration.StealThreshold,
			IntervalMS: runSettings.Calibration.IntervalMS, Seconds: runSettings.Calibration.Seconds,
		},
	}
}

// buildPacks assembles the package registry: the executor pool over this
// binary, the blob store, the repositories and the service.
func buildPacks(
	ctx context.Context, cfg *Config, infra *Infra, tenants *tenant.Service, admins *admin.Service,
	auditSvc *audit.Service, manager *xshutdown.Manager, logs logsql.Target,
) (*packages.Service, *executor.Executor, error) {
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
		return nil, nil, err
	}

	manager.RegisterFnErr(func(context.Context) error {
		pool.Close()

		return nil
	})

	store, err := blobs.NewS3(cfg.Infra.Packs.S3)
	if err != nil {
		pool.Close()

		return nil, nil, err
	}

	if err := ensureBucket(ctx, store); err != nil {
		pool.Close()

		return nil, nil, err
	}

	repo := repositories.NewPackRepo(database)
	access := registryAccess{tenants: tenants, admins: admins}

	return packages.NewService(repo, store, pool, access, auditSvc), pool, nil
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
		return api.PipelinePush{Status: "synced", Pushed: len(pipelines.PipelineIDs()), Total: len(pipelines.PipelineIDs())}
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

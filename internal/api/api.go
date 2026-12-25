// Package api implements the ogen Handler: one file per area (me.go,
// tenants.go, ...). Handlers translate wire types to domain calls and back;
// no business rules live here. Unimplemented operations fall through to
// ogen's UnimplementedHandler (501) until their area lands.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/admin"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compare"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/leaks"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packlibrary"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packpages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrating"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/profile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/queries"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/schedule"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/settings"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/share"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/shell"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/stands"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/token"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/webhook"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/schemas"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
)

// Deps are the services the handlers call.
type Deps struct {
	Profiles  *profile.Service
	Tenants   *tenant.Service
	Tokens    *token.Service
	Audit     *audit.Service
	Settings  *settings.Service
	Providers *provider.Service
	// Leaks finds the cloud machines no run holds any more.
	Leaks     *leaks.Finder
	Webhooks  *webhook.Service
	Runs      *run.Service
	Schedules *schedule.Service
	Shares    *share.Service
	Compare   *compare.Service
	Admin     *admin.Service
	Observe   *observe.Service
	Shell     *shell.Service
	// Packages is the registry; nil disables the package doors.
	Packages    *packages.Service
	PackPages   *packpages.Service
	PackLibrary *packlibrary.Service
	// Queries are the tenants' saved queries over recorded results.
	Queries *queries.Service
	// PackRating ranks package versions over recorded results; nil disables the rating.
	PackRating *packrating.Service
	// Stands is the stand entity (design §9); StandRuns launches the runs of
	// a stand: machines over ssh, a deploy.
	Stands    *stands.Service
	StandRuns *stands.Operations
	// LogsQL validates LogsQL expressions for the editor's live checks;
	// nil leaves every logs query unchecked (reported, never silent).
	LogsQL check.LogsQL
	Live   LiveProjection
	// Progress is the live progress of a run's open package step, read from
	// the metrics store; nil shows none.
	Progress  StepProgress
	Grafana   GrafanaConfig
	Schemas   *schemas.Registry
	Public    PublicConfig
	Probes    Probes
	Pipelines PipelineStatus
	// StartedAt is when this server started, for the status page.
	StartedAt time.Time
	Log       *xlog.Logger
}

// PipelineStatus is a tenant namespace's pipeline push state; nil reports
// every namespace as synced.
type PipelineStatus interface {
	TenantPipelines(ctx context.Context, namespace string) PipelinePush
}

// PipelinePush is the push state of one namespace.
type PipelinePush struct {
	Status        string // synced | pending | behind | failed
	Pushed, Total int
	Error         string
}

// LiveProjection tells whether a run's projection is fed from Graphene
// right now (run.Projector); nil reports every run as persisted.
type LiveProjection interface {
	Live(id uuid.UUID) bool
}

// StepProgress is the live progress of a run's open package step.
type StepProgress interface {
	Of(ctx context.Context, r *run.Run) run.StepLive
}

// Handler is the ogen Handler.
type Handler struct {
	oas.UnimplementedHandler
	deps Deps
}

var _ oas.Handler = (*Handler)(nil)

// New builds the handler.
func New(deps Deps) *Handler { return &Handler{deps: deps} }

func (h *Handler) live(id uuid.UUID) bool {
	return h.deps.Live != nil && h.deps.Live.Live(id)
}

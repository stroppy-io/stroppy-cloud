// Package run is a launched benchmark: the frozen snapshot of what was
// asked, the baked RunSpec handed to Graphene, and the projection of what
// Graphene reports back (status, phases, machines, containers, segments,
// result). The server never executes anything itself — it compiles,
// starts, watches and remembers.
package run

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/workflows"
)

// Remote errors retain their meaning across the infrastructure boundary.
var (
	ErrRemoteNotFound = errors.New("remote run does not exist")
	ErrStartRejected  = errors.New("run submission rejected")
	// ErrStartConflict is a start whose run id already names an execution
	// Graphene does not take for this request. The id is the run's own, so
	// that execution is the run: it is followed, never failed.
	ErrStartConflict = errors.New("run id already names an execution")
)

// Status of a run (the server's vocabulary, §16.6).
type Status string

// Statuses.
const (
	StatusPending    Status = "pending"
	StatusRunning    Status = "running"
	StatusCancelling Status = "cancelling"
	StatusCompleted  Status = "completed"
	StatusFailed     Status = "failed"
	StatusCancelled  Status = "cancelled"
)

// Terminal reports a finished run.
func (s Status) Terminal() bool {
	return s == StatusCompleted || s == StatusFailed || s == StatusCancelled
}

// Phase of a run, for progress.
type Phase string

// Phases in order.
const (
	PhaseQueued       Phase = "queued"
	PhaseProvisioning Phase = "provisioning"
	PhaseDeploying    Phase = "deploying"
	PhaseWorkload     Phase = "workload"
	PhaseCollecting   Phase = "collecting"
	PhaseTeardown     Phase = "teardown"
	PhaseDone         Phase = "done"
)

// PhaseOrder is the progress scale.
var PhaseOrder = []Phase{PhaseQueued, PhaseProvisioning, PhaseDeploying, PhaseWorkload, PhaseCollecting, PhaseTeardown, PhaseDone}

// Trigger of a run.
type Trigger string

// Triggers.
const (
	TriggerManual   Trigger = "manual"
	TriggerMatrix   Trigger = "matrix"
	TriggerAPI      Trigger = "api"
	TriggerSchedule Trigger = "schedule"
)

// Snapshot is what the run was launched from — self-contained, so a
// deleted library entry or profile does not change history.
type Snapshot struct {
	Pack            *PackSnapshot `json:"pack,omitempty"`
	ProviderProfile Ref           `json:"provider_profile"`
	ProviderKind    string        `json:"provider_kind"`
	Keep            string        `json:"keep,omitempty"`
}

// Ref is an id with a name.
type Ref struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name,omitempty"`
}

// PackMeasureResult is the latest unlabeled value and its pinned definition.
type PackMeasureResult struct {
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
	Better string  `json:"better"`
}

// Summary is the denormalized header for lists and sorting.
type Summary struct {
	ProviderKind    string                       `json:"provider_kind,omitempty"`
	ProviderProfile *Ref                         `json:"provider_profile,omitempty"`
	ProgressPct     float64                      `json:"progress_pct"`
	PackageMeasures map[string]PackMeasureResult `json:"package_measures,omitempty"`
}

// Run is the record.
type Run struct {
	ID                uuid.UUID
	TenantID          uuid.UUID
	Status            Status
	Phase             Phase
	StatusReason      string
	Trigger           Trigger
	ScheduleID        *uuid.UUID
	ParentRunID       *uuid.UUID
	AuthorID          *uuid.UUID
	Snapshot          Snapshot
	RunSpec           json.RawMessage
	Summary           Summary
	Result            json.RawMessage
	State             State
	LastEventID       int64
	RatingTenant      bool
	RatingGlobal      bool
	Keep              time.Duration
	KeepUntil         *time.Time
	StandKept         bool
	Notes             string
	Labels            map[string]string
	GrapheneNamespace string
	// GrapheneRunID is the run id on the Graphene side when it differs
	// from ID.
	GrapheneRunID    string
	PipelineRevision string
	TPS              *float64
	DurationSeconds  *float64
	CreatedAt        time.Time
	StartedAt        *time.Time
	FinishedAt       *time.Time
	UpdatedAt        time.Time
	DeletedAt        *time.Time
	// AdmittedAt is when the queue let the run start; nil while queued.
	AdmittedAt *time.Time
	// Queue is what a queued run waits for.
	Queue Queue
	// QuotaRefusals is how many times the cloud refused the run's machines
	// for a quota without room and the queue took the run back.
	QuotaRefusals int
}

// A run the cloud refused for an exhausted quota goes back to the queue:
// the room comes back. It waits QuotaRequeuePause before the queue looks
// at it again, and this happens at most MaxQuotaRequeues times: a run the
// cloud refuses once more fails with that cause, because what the cloud
// counts and what the queue read then disagree for good.
const (
	QuotaRequeuePause = provider.QuotaFreshness + time.Minute

	// MaxQuotaRequeues is how many times a run may return to the queue
	// after the cloud refused its machines for a quota.
	MaxQuotaRequeues = 2
)

// TestName is the test the run runs, owner/name; empty for a stand operation
// that runs none.
func (r *Run) TestName() string {
	if r.Snapshot.Pack == nil {
		return ""
	}

	return packages.TestName(r.Snapshot.Pack.Test)
}

// Label is what the server's own texts call the run (the audit trail, a
// webhook, a share): the test's English title, or the stand a stand
// operation acts on. The console words a run by its titles.
func (r *Run) Label() string {
	pack := r.Snapshot.Pack
	if pack == nil {
		return r.ID.String()
	}

	if title := pack.Title["en"]; title != "" {
		return title
	}

	if pack.StandOp != nil {
		return pack.StandOp.Stand
	}

	return cmp.Or(pack.Test, r.ID.String())
}

// Queued reports a run the queue has not let start yet.
func (r Run) Queued() bool { return r.Status == StatusPending && r.AdmittedAt == nil }

// WaitReason is why a queued run has not started.
type WaitReason string

// Wait reasons.
const (
	// WaitPipelines: the tenant's pipelines are not pushed at this server's
	// revision yet.
	WaitPipelines WaitReason = "pipelines"
	// WaitQuota: a provider quota has no room for the run's machines.
	WaitQuota WaitReason = "quota"
	// WaitQuotaUnknown: the provider quotas could not be read.
	WaitQuotaUnknown WaitReason = "quota_unknown"
	// WaitProvider: the run's provider profile is not ready.
	WaitProvider WaitReason = "provider"
	// WaitSuspended: a platform admin suspended the tenant.
	WaitSuspended WaitReason = "suspended"
	// WaitSubnets: the provider profile's address pool has no free block
	// for the run's subnets; Detail is the pool.
	WaitSubnets     WaitReason = "subnets"
	WaitStandLeased WaitReason = "stand_leased"
	// WaitPaused: somebody paused the tenant's queue.
	WaitPaused WaitReason = "paused"
	// WaitFailures: the queue paused itself, runs had failed in a row.
	WaitFailures WaitReason = "failures"
	// WaitSpareMachines: the quota has room, but only among the machines the
	// queue is told to leave free.
	WaitSpareMachines WaitReason = "spare_machines"
	// WaitAtOnce: as many runs of the system (Detail) go as the queue lets
	// at the same time.
	WaitAtOnce WaitReason = "at_once"
	// WaitCreating: as many machines are being created as the queue lets at
	// the same time.
	WaitCreating WaitReason = "creating_at_once"
)

// WaitReasons lists every reason (the contract's enum mirrors it).
func WaitReasons() []WaitReason {
	return []WaitReason{
		WaitPipelines, WaitQuota, WaitQuotaUnknown, WaitProvider, WaitSuspended, WaitSubnets, WaitStandLeased,
		WaitPaused, WaitFailures, WaitSpareMachines, WaitAtOnce, WaitCreating,
	}
}

// Queue is the place of a queued run and what holds it.
type Queue struct {
	WaitingFor WaitReason `json:"waiting_for,omitempty"`
	// Position is 1-based among the tenant's queued runs.
	Position int `json:"position,omitempty"`
	// Quota names the quota without room (quota): what the run needs and
	// what is free, in Unit; Zone for a zonal quota.
	Quota string  `json:"quota,omitempty"`
	Zone  string  `json:"zone,omitempty"`
	Need  float64 `json:"need,omitempty"`
	Free  float64 `json:"free,omitempty"`
	Unit  string  `json:"unit,omitempty"`
	// Detail is the state behind pipelines / provider / quota_unknown, the
	// pool of subnets.
	Detail string `json:"detail,omitempty"`
	// NotBefore is when the queue may admit the run again. A run it took
	// back after the cloud refused it waits at least that long: the cloud's
	// count of the quota settles, and the cached quotas are read anew.
	NotBefore time.Time `json:"not_before,omitzero"`
}

// Starting is an admitted run whose machines may not exist yet.
type Starting struct {
	ID        uuid.UUID
	ProfileID uuid.UUID
	Spec      json.RawMessage
}

// NetworkRun is an admitted run of a provider profile as the subnet
// allocator sees it.
type NetworkRun struct {
	Spec json.RawMessage
	// Holds is set while the run's subnets may exist: unfinished, kept, or
	// finished within the cleanup window. A run that does not hold is
	// listed only as the latest allocation (the cursor).
	Holds bool
}

// PipelineReadiness says whether a namespace carries this server's pipelines.
type PipelineReadiness interface {
	PipelinesReady(ctx context.Context, namespace string) (ready bool, status string)
}

// GrapheneRef is the run's ref in Graphene.
func (r Run) GrapheneRef() string { return "run/" + r.GrapheneID() }

// GrapheneStandRef is the pipeline's default stand, where a run hands off kept resources.
func (s *Snapshot) GrapheneStandRef() string {
	return "stand/" + workflows.PackRunPipelineID
}

// GrapheneID is the run id Graphene knows the run by.
func (r Run) GrapheneID() string {
	if r.GrapheneRunID != "" {
		return r.GrapheneRunID
	}
	return r.ID.String()
}

// Event is one timeline entry.
type Event struct {
	ID         int64
	RunID      uuid.UUID
	GrapheneID int64
	At         time.Time
	Kind       string
	Title      string
	Subject    string
	Status     string
	Error      string
	Attempt    int
	Payload    map[string]any
}

// ListQuery is the run list filter.
type ListQuery struct {
	Search   string
	AuthorID string
	Statuses []string
	Kinds    []string
	Profiles []string
	Triggers []string
	// Test narrows the list to a test: owner/name is every version of it,
	// owner/name@X.Y.Z that one.
	Test           string
	CreatedBefore  time.Time
	PresetID       string
	MatrixRunID    string
	Labels         map[string]string
	StartedAfter   time.Time
	StartedBefore  time.Time
	FinishedAfter  time.Time
	FinishedBefore time.Time
	DurationMin    time.Duration
	DurationMax    time.Duration
	StandKeptOnly  bool
	FavoritesOf    string
	// ViewerID orders the viewer's favorites first under Sort "default".
	ViewerID string
	Sort     string
	Desc     bool
	// Measure is the measure key of a package run under Sort "measure".
	Measure string
	Limit   int
	Offset  int
}

// Facet is one filter field with its value counts.
type Facet struct {
	Field  string
	Values []FacetValue
}

// FacetValue is one value with its count.
type FacetValue struct {
	Value string
	Count int
}

// Live is a run the projection follows.
type Live struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	Namespace   string
	LastEventID int64
	Status      Status
}

// MetaPatch is the editable header; nil = keep.
type MetaPatch struct {
	Notes        *string
	Labels       map[string]string
	RatingTenant *bool
	RatingGlobal *bool
}

// TestUsage is how a tenant used a test: how many runs it has and the newest
// one.
type TestUsage struct {
	Runs   int
	LastID uuid.UUID
	Status Status
	At     time.Time
}

// Repository is the storage port.
type Repository interface {
	// Admit serializes preparation and persistence against other launches and
	// tenant retirement; fn uses the same database transaction.
	Admit(ctx context.Context, tenantID uuid.UUID, fn func(context.Context) error) error
	Insert(ctx context.Context, r Run, idempotencyKey string) error
	ByID(ctx context.Context, id uuid.UUID) (Run, error)
	ByIdempotencyKey(ctx context.Context, tenantID uuid.UUID, key string) (uuid.UUID, bool, error)
	List(ctx context.Context, tenantID uuid.UUID, q ListQuery) ([]Run, error)
	Facets(ctx context.Context, tenantID uuid.UUID) ([]Facet, error)
	// TestUsage is how the tenant used each test it ran, by the test's name.
	TestUsage(ctx context.Context, tenantID uuid.UUID) (map[string]TestUsage, error)
	LiveRuns(ctx context.Context) ([]Live, error)
	HasLive(ctx context.Context, tenantID uuid.UUID) (bool, error)
	UpdateMeta(ctx context.Context, id uuid.UUID, p MetaPatch) error
	SetStatus(ctx context.Context, id uuid.UUID, status Status, phase Phase, reason string, startedAt, finishedAt *time.Time) error
	SetProjection(ctx context.Context, id uuid.UUID, state State, lastEventID int64) error
	SetResult(ctx context.Context, id uuid.UUID, result json.RawMessage, summary Summary, tps *float64) error
	SetKeep(ctx context.Context, id uuid.UUID, kept bool, until *time.Time) error
	// SoftDelete hides a run from the console at once; its cloud resources
	// are Graphene's to take down until it confirms (CleanupPending).
	SoftDelete(ctx context.Context, id uuid.UUID) error
	// CleanupPending lists deleted runs whose cloud resources Graphene has
	// not confirmed gone; CleanupDone marks one confirmed.
	CleanupPending(ctx context.Context) ([]Cleanup, error)
	CleanupDone(ctx context.Context, id uuid.UUID) error

	// Queued lists every queued run, oldest first per tenant.
	Queued(ctx context.Context) ([]Run, error)
	// QueuedOf lists the tenant's queued runs, oldest first.
	QueuedOf(ctx context.Context, tenantID uuid.UUID) ([]Run, error)
	// AdmitQueued marks a queued run admitted; false when it is not queued
	// any more (cancelled, admitted by another server).
	AdmitQueued(ctx context.Context, id uuid.UUID) (bool, error)
	SetQueue(ctx context.Context, id uuid.UUID, q Queue) error
	// Requeue takes a run the cloud refused back as one that never
	// started: queued, under the Graphene id of its next attempt, its
	// events gone. False when the run is not live any more.
	Requeue(ctx context.Context, id uuid.UUID, grapheneRunID, reason string, q Queue) (bool, error)
	// CancelQueued finishes a queued run as cancelled; false when it is not
	// queued any more.
	CancelQueued(ctx context.Context, id uuid.UUID, reason string) (bool, error)
	// Starting lists the tenant's admitted runs still before their machines.
	Starting(ctx context.Context, tenantID uuid.UUID) ([]Starting, error)
	// GoingSystems is what every admitted and unfinished run of the tenant
	// has under test, a list of names per run.
	GoingSystems(ctx context.Context, tenantID uuid.UUID) ([][]string, error)
	// FailedAmongLast counts the failed among the tenant's last runs that
	// ended after since.
	FailedAmongLast(ctx context.Context, tenantID uuid.UUID, since time.Time, last int) (int, error)
	// NetworkRuns lists, in admission order, the profile's admitted runs
	// whose subnets may still exist (finished after since, kept, live) and
	// the latest admitted run with subnets.
	NetworkRuns(ctx context.Context, tenantID, profileID uuid.UUID, since time.Time) ([]NetworkRun, error)
	// SetQueuedSpec stores the spec of a run the queue admits (its
	// allocated subnets) before the run is handed to Graphene.
	SetQueuedSpec(ctx context.Context, id uuid.UUID, spec json.RawMessage, revision string) error

	InsertEvent(ctx context.Context, e Event) (bool, error)
	EventsAfter(ctx context.Context, runID uuid.UUID, after int64, limit int) ([]Event, error)

	ByIDs(ctx context.Context, ids []uuid.UUID) ([]Run, error)
	Counts(ctx context.Context, tenantID uuid.UUID) (Counts, error)
	SetFavorite(ctx context.Context, userID, tenantID uuid.UUID, kind string, targetID uuid.UUID, on bool) error
	FavoritesOf(ctx context.Context, userID, tenantID uuid.UUID, kind string) (map[uuid.UUID]bool, error)
}

// Cleanup is a deleted run whose cloud resources Graphene has not confirmed
// gone: its id and the Graphene record of its own.
type Cleanup struct {
	Run
}

// Graphene is the control-plane port of a run (namespace-scoped ctx).
type Graphene interface {
	StartRun(ctx context.Context, runID, pipeline string, params any, labels map[string]string) error
	CancelRun(ctx context.Context, runID string) error
	DeleteRef(ctx context.Context, ref string) error
	// Holdings are what the run handed to the pipeline's stand (keep).
	Holdings(ctx context.Context, standRef, runRef string) ([]Holding, error)
	// KeepExtend/KeepRelease address one holding of the stand.
	KeepExtend(ctx context.Context, standRef, held string, keep time.Duration) error
	KeepRelease(ctx context.Context, standRef, held string) error
	// RunClose is the run's own account of its end: the result (partial
	// when it failed) and the failure message.
	RunClose(ctx context.Context, runID string) (json.RawMessage, string, error)
	RunStatus(ctx context.Context, runID string) (string, error)
	// Refused is the machine or another resource the run waits for because
	// the cloud refuses it for now; false when nothing is refused.
	Refused(ctx context.Context, runID string) (PendingActivity, bool, error)
	// Events streams the run's Graphene events after an id; follow keeps
	// the stream open until the run finishes or ctx ends.
	Events(ctx context.Context, runID string, afterID int64, follow bool, fn func(RawEvent) error) error
	Tree(ctx context.Context, owner string) (TreeNode, error)
	// Node describes one live record with its subtree (false = gone).
	Node(ctx context.Context, ref string) (TreeNode, bool, error)
	// Artifacts describes artifact records by ref.
	Artifacts(ctx context.Context, refs []string) ([]Artifact, error)
	Download(ctx context.Context, ref string) (io.ReadCloser, error)
}

// Holding is one record the pipeline's stand keeps for a run.
type Holding struct {
	Ref string
	// KeepUntil is the deadline; nil = until an explicit release.
	KeepUntil *time.Time
}

// TreeNode is a record of the run with what it owns and what it talks
// to: the ownership tree is the topology's nodes, the flows its edges.
type TreeNode struct {
	Ref       string            `json:"ref"`
	Kind      string            `json:"kind"`
	Phase     string            `json:"phase,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	Flows     []Flow            `json:"flows,omitempty"`
	KeepUntil *time.Time        `json:"keep_until,omitempty"`
	Children  []TreeNode        `json:"children"`
}

// Flow is one declared outgoing edge of a record — who it talks to and
// how. Declared intent, not observed traffic.
type Flow struct {
	// To is a record ref or an external endpoint.
	To       string `json:"to"`
	Protocol string `json:"protocol,omitempty"`
	Port     int    `json:"port,omitempty"`
	Label    string `json:"label,omitempty"`
	// Virtual marks a system edge (agent↔server), not one the run declared.
	Virtual bool `json:"virtual,omitempty"`
}

// Artifact is one downloadable record of a run.
type Artifact struct {
	Ref         string
	Name        string
	Kind        string
	ContentType string
	SizeBytes   int64
	Digest      string
	CreatedAt   *time.Time
}

// Access resolves the caller's role.
// ID is the ref without its kind prefix — what the API exposes, since a
// path segment cannot carry the slash.
func (a Artifact) ID() string {
	if i := strings.IndexByte(a.Ref, '/'); i >= 0 {
		return a.Ref[i+1:]
	}
	return a.Ref
}

type Access interface {
	RoleIn(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (slug, role string, err error)
	NamespaceOf(ctx context.Context, tenantID uuid.UUID) (string, error)
	// Suspended reports a tenant suspended by a platform admin.
	Suspended(ctx context.Context, tenantID uuid.UUID) (bool, error)
}

// Publisher emits tenant events (webhooks).
type Publisher interface {
	Publish(ctx context.Context, tenantID uuid.UUID, event string, payload any) error
}

// Profiles resolves provider profiles and their quotas.
type Profiles interface {
	ByID(ctx context.Context, tenantID, id uuid.UUID) (provider.Profile, error)
	FreshQuotas(ctx context.Context, p provider.Profile) ([]provider.Quota, error)
}

// Counts is the status breakdown of a tenant's runs.
type Counts struct {
	Total, Pending, Running, Completed, Failed, Cancelled, KeptStands int
}

// Package run is a launched benchmark: the frozen snapshot of what was
// asked, the baked RunSpec handed to Graphene, and the projection of what
// Graphene reports back (status, phases, machines, containers, segments,
// result). The server never executes anything itself — it compiles,
// starts, watches and remembers.
package run

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/topology"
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
	TriggerSuite    Trigger = "suite"
	TriggerAPI      Trigger = "api"
	TriggerSchedule Trigger = "schedule"
)

// Snapshot is what the run was launched from — self-contained, so a
// deleted library entry or profile does not change history.
type Snapshot struct {
	Pack            *PackSnapshot               `json:"pack,omitempty"`
	Execution       json.RawMessage             `json:"execution,omitempty"`
	Database        library.DatabaseSpec        `json:"database"`
	DatabaseName    string                      `json:"database_name,omitempty"`
	Workload        library.WorkloadSpec        `json:"workload"`
	WorkloadName    string                      `json:"workload_name,omitempty"`
	Sizes           map[string]library.RoleSize `json:"sizes"`
	ProviderProfile Ref                         `json:"provider_profile"`
	ProviderKind    string                      `json:"provider_kind"`
	Keep            string                      `json:"keep,omitempty"`
	// EffectiveConfigs: role → config schema id → resolved value.
	EffectiveConfigs map[string]map[string]json.RawMessage `json:"effective_configs,omitempty"`
	Machines         []MachineSnapshot                     `json:"machines"`
	// Topology is the plan's shape (empty for runs from before shapes until
	// the backfill fills it).
	Topology topology.Shape `json:"topology,omitzero"`
	// Tuning is how the database was set up (empty for runs from before it).
	Tuning Tuning `json:"tuning,omitzero"`
}

// Tuning is the setup of the run's database the report shows next to its
// numbers: whether the settings were sized for the machines and whether a
// commit waits for the disk. The per-machine sizes are on MachineSnapshot.
type Tuning struct {
	Mode       TuningMode       `json:"mode,omitempty"`
	Durability CommitDurability `json:"durability,omitempty"`
	// Auto is every value auto tuning put on top of the database's configs:
	// role → config schema id → key → value (empty for stock and for runs
	// from before it).
	Auto map[string]map[string]map[string]any `json:"auto,omitempty"`
	// Client is the stroppy driver the workload ran with.
	Client *ClientSetup `json:"client,omitempty"`
}

// ClientSetup is the stroppy driver of a run as the runner got it.
type ClientSetup struct {
	DriverType string `json:"driver_type,omitempty"`
	// Settings are the driver options of stroppy's config (pool, bulkSize…),
	// the connection URL left out.
	Settings map[string]any `json:"settings,omitempty"`
	// Auto are the settings auto tuning chose, as dotted paths (pool.maxConns).
	Auto []string `json:"auto,omitempty"`
}

// IsZero reports a run without a tuning record.
func (t Tuning) IsZero() bool {
	return t.Mode == "" && t.Durability == "" && len(t.Auto) == 0 && t.Client == nil
}

// TuningMode is the database's tuning parameter.
type TuningMode string

// Tuning modes.
const (
	// TuningAuto: settings sized from the machine, role, topology, workload.
	TuningAuto TuningMode = "auto"
	// TuningStock: the engine's own defaults.
	TuningStock TuningMode = "stock"
)

// TuningModes is the vocabulary of TuningMode (the contract's enum).
var TuningModes = []string{string(TuningAuto), string(TuningStock)}

// CommitDurability is what an acknowledged commit survives.
type CommitDurability string

// Commit durabilities.
const (
	// DurabilityFsync: a commit returns after its log reached the disk
	// (fsync, or a quorum of replicas that each did).
	DurabilityFsync CommitDurability = "fsync_each_commit"
	// DurabilityRelaxed: a commit returns before its log is on disk; a
	// machine crash can lose the last acknowledged commits.
	DurabilityRelaxed CommitDurability = "relaxed"
)

// CommitDurabilities is the vocabulary of CommitDurability.
var CommitDurabilities = []string{string(DurabilityFsync), string(DurabilityRelaxed)}

// Ref is an id with a name.
type Ref struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name,omitempty"`
}

// MachineSnapshot is one planned machine.
type MachineSnapshot struct {
	Name         string `json:"name"`
	Role         string `json:"role"`
	Size         string `json:"size"`
	CPU          int    `json:"cpu"`
	MemoryGB     int    `json:"memory_gb"`
	DiskGB       int    `json:"disk_gb"`
	DiskType     string `json:"disk_type,omitempty"`
	InstanceType string `json:"instance_type,omitempty"`
	Location     string `json:"location,omitempty"`
	// CacheMB is the database engine's own cache on this machine (buffer
	// pool, shared buffers, block cache, memtx arena); 0 = none or unknown.
	CacheMB int `json:"cache_mb,omitempty"`
	// The data disk's provider limits (0 = unknown).
	DiskReadIOPS  int `json:"disk_read_iops,omitempty"`
	DiskWriteIOPS int `json:"disk_write_iops,omitempty"`
	DiskReadMBps  int `json:"disk_read_mbps,omitempty"`
	DiskWriteMBps int `json:"disk_write_mbps,omitempty"`
}

// PackMeasureResult is the latest unlabeled value and its pinned definition.
type PackMeasureResult struct {
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
	Better string  `json:"better"`
}

// Summary is the denormalized header for lists and sorting.
type Summary struct {
	DBKind          string            `json:"db_kind,omitempty"`
	DBVersion       string            `json:"db_version,omitempty"`
	WorkloadName    string            `json:"workload_name,omitempty"`
	Protocol        string            `json:"protocol,omitempty"`
	StroppyVersion  string            `json:"stroppy_version,omitempty"`
	Topology        topology.Shape    `json:"topology,omitzero"`
	NodeCount       int               `json:"node_count,omitempty"`
	ProviderKind    string            `json:"provider_kind,omitempty"`
	ProviderProfile *Ref              `json:"provider_profile,omitempty"`
	Sizes           map[string]string `json:"sizes,omitempty"`
	ProgressPct     float64           `json:"progress_pct"`
	// NativeProgress is stroppy's own workload progress sampled from the
	// metric store while the run is live; nil until the store has it.
	NativeProgress  *NativeProgress              `json:"native_progress,omitempty"`
	Segment         string                       `json:"segment,omitempty"`
	Headline        map[string]float64           `json:"headline,omitempty"`
	PackageMeasures map[string]PackMeasureResult `json:"package_measures,omitempty"`
	// HeadlineRev is the derivation revision the headline was computed with.
	HeadlineRev int `json:"headline_rev,omitempty"`
	// QPSSeries is the workload throughput sampled for the list sparkline,
	// stored when the run finishes. Empty (not nil) means the metric store
	// was asked and had nothing: the backfill does not ask again.
	QPSSeries []Point `json:"qps_series,omitzero"`
}

// Run is the record.
type Run struct {
	ID                uuid.UUID
	TenantID          uuid.UUID
	Name              string
	Status            Status
	Phase             Phase
	StatusReason      string
	Trigger           Trigger
	SuiteRunID        *uuid.UUID
	CellID            string
	ScheduleID        *uuid.UUID
	ParentRunID       *uuid.UUID
	TestID            *uuid.UUID
	TestName          string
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
	// from ID (suite cells: "<suite_run_id>-<cell_id>").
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
	// Stage is where the running segment's stroppy is, read from its log at
	// request time (never stored); zero when unknown.
	Stage Stage
}

// StageKind is what a running segment does: stroppy prepares the data
// (schema, load, indexes, checks) before the planned load starts.
type StageKind string

const (
	StagePreparing StageKind = "preparing"
	StageLoad      StageKind = "load"
)

// StageKinds is every stage the server sends.
var StageKinds = []string{string(StagePreparing), string(StageLoad)}

// Stage is the running segment's stage: the stroppy step it is in (the last
// one it finished, under load) and since when.
type Stage struct {
	Kind  StageKind
	Step  string
	Since time.Time
}

// IsZero reports an unknown stage.
func (s Stage) IsZero() bool { return s.Kind == "" }

// Queued reports a run the queue has not let start yet.
func (r Run) Queued() bool { return r.Status == StatusPending && r.AdmittedAt == nil }

// WaitReason is why a queued run has not started.
type WaitReason string

// Wait reasons.
const (
	// WaitPipelines: the tenant's pipelines are not pushed at this server's
	// revision yet.
	WaitPipelines WaitReason = "pipelines"
	// WaitSuiteSlot: the suite runs as many cells as its concurrency.
	WaitSuiteSlot WaitReason = "suite_slot"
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
)

// WaitReasons lists every reason (the contract's enum mirrors it).
func WaitReasons() []WaitReason {
	return []WaitReason{
		WaitPipelines, WaitSuiteSlot, WaitQuota, WaitQuotaUnknown, WaitProvider, WaitSuspended, WaitSubnets, WaitStandLeased,
	}
}

// Queue is the place of a queued run and what holds it.
type Queue struct {
	WaitingFor WaitReason `json:"waiting_for,omitempty"`
	// Position is 1-based among the tenant's queued runs.
	Position int `json:"position,omitempty"`
	// Live and Limit are the occupied and allowed slots (slot, suite_slot).
	Live  int `json:"live,omitempty"`
	Limit int `json:"limit,omitempty"`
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

// SuiteConcurrency is the cell concurrency of a suite run.
type SuiteConcurrency interface {
	SuiteConcurrency(ctx context.Context, suiteRunID uuid.UUID) (int, error)
}

// GrapheneRef is the run's ref in Graphene.
func (r Run) GrapheneRef() string { return "run/" + r.GrapheneID() }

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
	Search         string
	AuthorID       string
	Statuses       []string
	Kinds          []string
	Profiles       []string
	Triggers       []string
	TestID         string
	SuiteRunID     string
	PresetID       string
	MatrixRunID    string
	Standalone     bool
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
	Name         *string
	Notes        *string
	Labels       map[string]string
	RatingTenant *bool
	RatingGlobal *bool
}

// TestRunStat is the latest run of a test plus how many runs it has.
type TestRunStat struct {
	Last      Ref
	Status    Status
	StartedAt *time.Time
	Count     int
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
	// TestRunStats returns the latest run and the run count per test id.
	TestRunStats(ctx context.Context, testIDs []uuid.UUID) (map[uuid.UUID]TestRunStat, error)
	OfSuiteRun(ctx context.Context, suiteRunID uuid.UUID) ([]Run, error)
	LiveRuns(ctx context.Context) ([]Live, error)
	HasLive(ctx context.Context, tenantID uuid.UUID) (bool, error)
	UpdateMeta(ctx context.Context, id uuid.UUID, p MetaPatch) error
	SetStatus(ctx context.Context, id uuid.UUID, status Status, phase Phase, reason string, startedAt, finishedAt *time.Time) error
	SetProjection(ctx context.Context, id uuid.UUID, state State, lastEventID int64) error
	SetResult(ctx context.Context, id uuid.UUID, result json.RawMessage, summary Summary, tps *float64) error
	// WithoutQPSSeries lists finished runs with a result but no stored
	// throughput series (backfill).
	WithoutQPSSeries(ctx context.Context, limit int) ([]Run, error)
	SetQPSSeries(ctx context.Context, id uuid.UUID, series []Point) error
	// StaleHeadline lists finished runs with a result whose headline was
	// derived by a revision older than rev (backfill).
	StaleHeadline(ctx context.Context, rev, limit int) ([]Run, error)
	// SetHeadline replaces the headline and its revision; the run's
	// updated_at stays, the run did not change.
	SetHeadline(ctx context.Context, id uuid.UUID, headline map[string]float64, rev int) error
	// SetNativeProgress stores stroppy's own workload progress sampled live.
	SetNativeProgress(ctx context.Context, id uuid.UUID, np *NativeProgress) error
	SetKeep(ctx context.Context, id uuid.UUID, kept bool, until *time.Time) error
	SoftDelete(ctx context.Context, id uuid.UUID) error

	// WithoutTopology lists runs stored before the topology shape.
	WithoutTopology(ctx context.Context, limit int) ([]Run, error)
	SetTopology(ctx context.Context, id uuid.UUID, s topology.Shape) error
	// Queued lists every queued run, oldest first per tenant.
	Queued(ctx context.Context) ([]Run, error)
	// QueuedOf lists the tenant's queued runs, oldest first.
	QueuedOf(ctx context.Context, tenantID uuid.UUID) ([]Run, error)
	// AdmitQueued marks a queued run admitted; false when it is not queued
	// any more (cancelled, admitted by another server).
	AdmitQueued(ctx context.Context, id uuid.UUID) (bool, error)
	SetQueue(ctx context.Context, id uuid.UUID, q Queue) error
	// CancelQueued finishes a queued run as cancelled; false when it is not
	// queued any more.
	CancelQueued(ctx context.Context, id uuid.UUID, reason string) (bool, error)
	// Starting lists the tenant's admitted runs still before their machines.
	Starting(ctx context.Context, tenantID uuid.UUID) ([]Starting, error)
	// LiveCells counts admitted unfinished cells per suite run of a tenant.
	LiveCells(ctx context.Context, tenantID uuid.UUID) (map[uuid.UUID]int, error)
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
	Rating(ctx context.Context, q RatingQuery) ([]RatingRow, error)
	RatingFacets(ctx context.Context, tenantID string) ([]RatingFacet, error)
	SetFavorite(ctx context.Context, userID, tenantID uuid.UUID, kind string, targetID uuid.UUID, on bool) error
	FavoritesOf(ctx context.Context, userID, tenantID uuid.UUID, kind string) (map[uuid.UUID]bool, error)
}

// Graphene is the control-plane port of a run (namespace-scoped ctx).
type Graphene interface {
	StartRun(ctx context.Context, runID, pipeline string, params any, labels map[string]string) error
	CancelRun(ctx context.Context, runID string) error
	DeleteRef(ctx context.Context, ref string) error
	// Holdings are what the run handed to the pipeline's stand (keep).
	Holdings(ctx context.Context, runRef string) ([]Holding, error)
	// KeepExtend/KeepRelease address one holding of the stand.
	KeepExtend(ctx context.Context, held string, keep time.Duration) error
	KeepRelease(ctx context.Context, held string) error
	// RunClose is the run's own account of its end: the result (partial
	// when it failed) and the failure message.
	RunClose(ctx context.Context, runID string) (json.RawMessage, string, error)
	RunStatus(ctx context.Context, runID string) (string, error)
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

// CompileRequest is what the compiler needs to turn a resolved test into a
// RunSpec.
type CompileRequest struct {
	Execution json.RawMessage
	RunID     uuid.UUID
	Tenant    string
	Namespace string
	Database  library.DatabaseSpec
	Derived   library.DatabaseDerived
	Workload  library.WorkloadSpec
	Sizes     map[string]library.RoleSize
	Profile   provider.Profile
	Keep      time.Duration
	Labels    map[string]string
}

// Compiled is the baked RunSpec with what the snapshot keeps of it.
type Compiled struct {
	Spec     json.RawMessage
	Machines []MachineSnapshot
	// EffectiveConfigs is the database's resolved configs with the values
	// auto tuning computed for this run's machines (nil = unchanged).
	EffectiveConfigs map[string]map[string]json.RawMessage
	// Tuning is the database's setup summary for the snapshot.
	Tuning Tuning
}

// Compiler builds and bakes the RunSpec.
type Compiler interface {
	Compile(ctx context.Context, req CompileRequest) (Compiled, error)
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

// RatingQuery selects opted-in completed runs ranked by a headline
// metric; TenantID empty = the global (public) rating.
type RatingQuery struct {
	// Metrics is the metric each scenario ranks by; a scenario not listed
	// is not rated.
	Metrics         []ScenarioMetric
	TenantID        string
	Kinds           []string
	Versions        []string
	Providers       []string
	StroppyVersions []string
	Hardware        []string
	Since           time.Time
	Limit           int
	Offset          int
}

// ScenarioMetric is the headline metric one scenario ranks by.
type ScenarioMetric struct {
	Scenario       string
	Metric         string
	HigherIsBetter bool
}

// RatingRow is one ranked run with what makes its number comparable: the
// scenario (the workload's script family, "tpcc") and the hardware key of
// the stand without its runner (see Hardware).
type RatingRow struct {
	Run              Run
	TenantName       string
	TenantPublicName string
	Scenario         string
	// ScaleFactor is the one scale the workload's segments agree on; 0 when
	// none sets one or they differ.
	ScaleFactor float64
	Hardware    string
	Metric      string
	// Value is the best of the configuration's runs in the window, and Run
	// is that run; Median and Runs say how typical it is.
	Value  float64
	Median float64
	Runs   int
	// LastRunAt is when the configuration's latest run in the window finished.
	LastRunAt time.Time
}

// RatingFacet is one scenario × hardware pair that has rated runs.
type RatingFacet struct {
	Scenario string
	Hardware string
}

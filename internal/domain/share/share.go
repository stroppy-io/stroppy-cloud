// Package share publishes snapshots of runs, suite runs and comparisons
// under a token (§16.8). The snapshot is an allowlisted projection taken
// at share time — secret fields masked, no credentials, no run spec —
// and can be rebuilt on demand.
package share

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compare"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packpages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/suite"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
)

// Kind of the shared target.
type Kind string

// Target kinds.
const (
	KindRun        Kind = "run"
	KindSuiteRun   Kind = "suite_run"
	KindComparison Kind = "comparison"
)

// Scope is how much of the run the page shows.
type Scope string

// Scopes, each including the previous.
const (
	ScopeOverview Scope = "overview"
	ScopeMetrics  Scope = "metrics"
	ScopeConfigs  Scope = "configs"
)

// Share is the stored record.
type Share struct {
	ID         uuid.UUID
	TenantID   uuid.UUID
	Token      string
	Kind       Kind
	TargetID   *uuid.UUID
	TargetName string
	RunIDs     []uuid.UUID
	Scope      Scope
	Title      string
	Snapshot   Snapshot
	CapturedAt time.Time
	ExpiresAt  *time.Time
	RevokedAt  *time.Time
	ViewCount  int
	CreatedBy  *uuid.UUID
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Active reports whether the link works now.
func (s Share) Active() bool {
	return s.RevokedAt == nil && (s.ExpiresAt == nil || s.ExpiresAt.After(time.Now()))
}

// Snapshot is what the public page shows.
type Snapshot struct {
	Kind       Kind                 `json:"kind"`
	Scope      Scope                `json:"scope"`
	Title      string               `json:"title,omitempty"`
	CapturedAt time.Time            `json:"captured_at"`
	TenantName string               `json:"tenant_name,omitempty"`
	Run        *SharedRun           `json:"run,omitempty"`
	SuiteRun   *SharedSuiteRun      `json:"suite_run,omitempty"`
	Comparison *SharedComparison    `json:"comparison,omitempty"`
	Runs       map[string]SharedRun `json:"runs,omitempty"`
}

// SharedRun is the allowlisted projection of a run.
type SharedRun struct {
	ID uuid.UUID `json:"id"`
	// Pack is the run's publication as a package run: none for a run of the
	// old path.
	Pack        *packpages.Report            `json:"pack,omitempty"`
	Name        string                       `json:"name"`
	Status      run.Status                   `json:"status"`
	StartedAt   *time.Time                   `json:"started_at,omitempty"`
	FinishedAt  *time.Time                   `json:"finished_at,omitempty"`
	Duration    *float64                     `json:"duration_seconds,omitempty"`
	Summary     run.Summary                  `json:"summary"`
	Result      json.RawMessage              `json:"result,omitempty"`
	Timeline    []run.Event                  `json:"timeline"`
	Database    SharedDatabase               `json:"database"`
	Workload    SharedWorkload               `json:"workload"`
	Machines    []run.MachineSnapshot        `json:"machines"`
	Tuning      run.Tuning                   `json:"tuning,omitzero"`
	Configs     map[string]map[string]string `json:"configs,omitempty"`
	Segments    []run.SegmentState           `json:"segments,omitempty"`
	RunSpecView map[string]any               `json:"-"`
}

// SharedDatabase is the database part without external DSNs.
type SharedDatabase struct {
	Kind    string          `json:"kind"`
	Version string          `json:"version"`
	Image   string          `json:"image,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// SharedWorkload is the workload part.
type SharedWorkload struct {
	StroppyVersion string            `json:"stroppy_version"`
	Protocol       string            `json:"protocol"`
	Segments       []json.RawMessage `json:"segments"`
}

// SharedSuiteRun is the suite run projection.
type SharedSuiteRun struct {
	Name    string           `json:"name"`
	Status  run.Status       `json:"status"`
	Cells   []SharedRun      `json:"cells"`
	Summary suite.RunSummary `json:"summary"`
}

// SharedComparison is the comparison projection.
type SharedComparison struct {
	Request    compare.Request    `json:"request"`
	Comparison compare.Comparison `json:"comparison"`
}

// Create is the share input.
type Create struct {
	Kind       Kind
	TargetID   *uuid.UUID
	RunIDs     []uuid.UUID
	Comparison *compare.Request
	TTL        *time.Duration
	Scope      Scope
	Title      string
}

// Patch changes the ttl, scope or title.
type Patch struct {
	TTL      *time.Duration
	ClearTTL bool
	Scope    *Scope
	Title    *string
}

// ListQuery filters shares.
type ListQuery struct {
	Kind     string
	TargetID string
	Active   *bool
	Sort     string
	Desc     bool
	Limit    int
	Offset   int
}

// Repository is the storage port.
type Repository interface {
	Insert(ctx context.Context, s Share) error
	ByID(ctx context.Context, id uuid.UUID) (Share, error)
	ByToken(ctx context.Context, token string) (Share, error)
	List(ctx context.Context, tenantID uuid.UUID, q ListQuery) ([]Share, error)
	OfTarget(ctx context.Context, kind string, id uuid.UUID) ([]run.Ref, error)
	Update(ctx context.Context, id uuid.UUID, p Patch, expiresAt *time.Time) error
	SetSnapshot(ctx context.Context, id uuid.UUID, snap Snapshot, capturedAt time.Time, title string) error
	Revoke(ctx context.Context, id uuid.UUID) error
	BumpViews(ctx context.Context, id uuid.UUID) error
	// All lists every share with its snapshot (backfills).
	All(ctx context.Context) ([]Share, error)
}

// Masker masks secret fields of a config value.
type Masker interface {
	MaskSecrets(schemaID string, value json.RawMessage) json.RawMessage
	Render(ctx context.Context, schemaID, template string, value json.RawMessage) (string, error)
}

// PackReports reads a package run's publication: what it pinned and what
// its launch was given, its steps, and the report page when asked.
type PackReports interface {
	Report(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, withData bool) (packpages.Report, error)
}

// Access resolves the caller and the tenant.
type Access interface {
	RoleIn(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (slug, role string, err error)
	ByID(ctx context.Context, id uuid.UUID) (tenant.Tenant, error)
}

// Service is the share use cases.
type Service struct {
	repo      Repository
	runs      run.Repository
	suites    *suite.Service
	compare   *compare.Service
	access    Access
	masker    Masker
	audit     *audit.Service
	packs     PackReports
	publicURL string

	ratingMu sync.Mutex // one auto-created rating share per run
}

// NewService wires the use cases; publicURL is the SPA origin the links
// point at (/s/<token>).
func NewService(
	repo Repository, runs run.Repository, suites *suite.Service, cmp *compare.Service, access Access, masker Masker,
	packs PackReports, auditSvc *audit.Service, publicURL string,
) *Service {
	return &Service{
		repo: repo, runs: runs, suites: suites, compare: cmp, access: access, masker: masker, packs: packs,
		audit: auditSvc, publicURL: publicURL,
	}
}

// URL of a share.
func (s *Service) URL(sh Share) string { return s.publicURL + "/s/" + sh.Token }

func (s *Service) writer(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) error {
	_, role, err := s.access.RoleIn(ctx, actor, tenantID)
	if err != nil {
		return err
	}
	if role == string(tenant.RoleViewer) {
		return errs.Forbidden("viewers cannot share").Because("viewers_cannot_share")
	}
	return nil
}

func (s *Service) owned(ctx context.Context, tenantID, id uuid.UUID) (Share, error) {
	sh, err := s.repo.ByID(ctx, id)
	if err != nil {
		return Share{}, err
	}
	if sh.TenantID != tenantID {
		return Share{}, errs.NotFound("share")
	}
	return sh, nil
}

// Create captures a snapshot and stores the share.
func (s *Service) Create(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, in Create) (Share, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Share{}, err
	}
	if in.Scope == "" {
		in.Scope = ScopeOverview
	}
	if in.Scope != ScopeOverview && in.Scope != ScopeMetrics && in.Scope != ScopeConfigs {
		return Share{}, errs.Invalid("scope must be overview, metrics or configs").Because("scope_must_be_overview_metrics_or_configs")
	}
	sh := Share{
		ID: uuid.New(), TenantID: tenantID, Token: newToken(), Kind: in.Kind, TargetID: in.TargetID, RunIDs: in.RunIDs, Scope: in.Scope, Title: in.Title,
		CreatedBy: authorOf(actor), CreatedAt: time.Now().UTC(),
	}
	if in.TTL != nil && *in.TTL > 0 {
		t := time.Now().UTC().Add(*in.TTL)
		sh.ExpiresAt = &t
	}
	if in.Comparison != nil {
		sh.RunIDs = in.Comparison.RunIDs
		sh.Snapshot.Comparison = &SharedComparison{Request: *in.Comparison}
	}
	snap, name, err := s.capture(ctx, actor, sh)
	if err != nil {
		return Share{}, err
	}
	sh.Snapshot, sh.TargetName, sh.CapturedAt = snap, name, snap.CapturedAt
	if sh.Title == "" {
		sh.Title = name
	}
	sh.Snapshot.Title = sh.Title
	if err := s.repo.Insert(ctx, sh); err != nil {
		return Share{}, err
	}
	_ = s.audit.Record(ctx, audit.Entry{TenantID: &tenantID, Action: "share.create", Target: audit.Target{Kind: "share", ID: sh.ID.String(), Name: sh.Title}, Details: map[string]any{"kind": sh.Kind, "scope": sh.Scope}}) //nolint:errcheck // audit never blocks
	return sh, nil
}

// capture builds the snapshot of the share's target.
func (s *Service) capture(ctx context.Context, actor auth.Actor, sh Share) (Snapshot, string, error) {
	t, err := s.access.ByID(ctx, sh.TenantID)
	if err != nil {
		return Snapshot{}, "", err
	}
	snap := Snapshot{Kind: sh.Kind, Scope: sh.Scope, Title: sh.Title, CapturedAt: time.Now().UTC()}
	if t.PublicName != nil {
		snap.TenantName = *t.PublicName
	}
	switch sh.Kind {
	case KindRun:
		if sh.TargetID == nil {
			return Snapshot{}, "", errs.Invalid("run id is required").Because("run_id_is_required")
		}
		r, err := s.run(ctx, sh.TenantID, *sh.TargetID)
		if err != nil {
			return Snapshot{}, "", err
		}

		sr, err := s.project(ctx, actor, &r, sh.Scope)
		if err != nil {
			return Snapshot{}, "", err
		}
		snap.Run = &sr
		return snap, r.Name, nil
	case KindSuiteRun:
		if sh.TargetID == nil {
			return Snapshot{}, "", errs.Invalid("suite run id is required").Because("suite_run_id_is_required")
		}
		sr, err := s.suites.GetRun(ctx, actor, sh.TenantID, *sh.TargetID)
		if err != nil {
			return Snapshot{}, "", err
		}
		summary, err := s.suites.Summary(ctx, actor, sh.TenantID, sr.ID, nil)
		if err != nil {
			return Snapshot{}, "", err
		}
		out := &SharedSuiteRun{Name: sr.Name, Status: sr.Status, Summary: summary, Cells: make([]SharedRun, 0, len(sr.Runs))}
		for _, child := range sr.Runs {
			p, err := s.project(ctx, actor, &child, sh.Scope)
			if err != nil {
				return Snapshot{}, "", err
			}
			out.Cells = append(out.Cells, p)
		}
		snap.SuiteRun = out
		return snap, sr.Name, nil
	case KindComparison:
		if sh.Snapshot.Comparison == nil {
			return Snapshot{}, "", errs.Invalid("comparison request is required").Because("comparison_request_is_required")
		}
		req := sh.Snapshot.Comparison.Request
		cmp, err := s.compare.Compare(ctx, actor, sh.TenantID, req)
		if err != nil {
			return Snapshot{}, "", err
		}

		req.BaselineID = &cmp.BaselineID
		snap.Comparison = &SharedComparison{Request: req, Comparison: publicComparison(cmp)}
		return snap, "comparison of " + itoa(len(cmp.Columns)) + " runs", nil
	default:
		return Snapshot{}, "", errs.Invalid("unknown share kind").Because("unknown_share_kind")
	}
}

func (s *Service) run(ctx context.Context, tenantID, id uuid.UUID) (run.Run, error) {
	r, err := s.runs.ByID(ctx, id)
	if err != nil {
		return run.Run{}, err
	}
	if r.TenantID != tenantID || r.DeletedAt != nil {
		return run.Run{}, errs.NotFound("run")
	}
	return r, nil
}

// projectedEvents bounds the timeline a publication keeps of a run.
const projectedEvents = 1000

// project is the allowlist: nothing from the run spec, no external DSN,
// configs rendered with secrets masked (scope configs only). A package run
// brings its publication instead: its inputs without their secrets, and
// its report page once the scope shows data.
func (s *Service) project(ctx context.Context, actor auth.Actor, target *run.Run, scope Scope) (SharedRun, error) {
	events, err := s.runs.EventsAfter(ctx, target.ID, 0, projectedEvents)
	if err != nil {
		return SharedRun{}, err
	}

	if events == nil {
		events = []run.Event{}
	}

	out := SharedRun{
		ID: target.ID, Name: target.Name, Status: target.Status,
		StartedAt: target.StartedAt, FinishedAt: target.FinishedAt, Duration: target.DurationSeconds,
		Summary: target.Summary, Result: target.Result, Timeline: events,
		Database: SharedDatabase{
			Kind: string(target.Snapshot.Database.Kind), Version: target.Snapshot.Database.Version,
			Image: target.Snapshot.Database.Image, Params: target.Snapshot.Database.Params,
		},
		Workload: SharedWorkload{
			StroppyVersion: target.Snapshot.Workload.StroppyVersion,
			Protocol:       string(target.Snapshot.Workload.Protocol),
			Segments:       target.Snapshot.Workload.Segments,
		},
		Machines: target.Snapshot.Machines, Tuning: target.Snapshot.Tuning, Segments: target.State.Segments,
	}
	if out.Machines == nil {
		out.Machines = []run.MachineSnapshot{}
	}
	if out.Workload.Segments == nil {
		out.Workload.Segments = []json.RawMessage{}
	}
	if scope == ScopeConfigs && s.masker != nil {
		out.Configs = map[string]map[string]string{}

		for role, byID := range target.Snapshot.EffectiveConfigs {
			for id, raw := range byID {
				masked := s.masker.MaskSecrets(id, raw)
				rendered, err := s.masker.Render(ctx, id, "", masked)
				if err != nil {
					// Masked values may not fit the schema (patterns); keep the JSON.
					rendered = string(masked)
				}
				if out.Configs[role] == nil {
					out.Configs[role] = map[string]string{}
				}
				out.Configs[role][id] = rendered
			}
		}
	}

	if target.Snapshot.Pack != nil {
		report, err := s.packs.Report(ctx, actor, target.TenantID, target.ID, scope != ScopeOverview)
		if err != nil {
			return SharedRun{}, err
		}

		out.Pack = &report
	}

	return out, nil
}

// Get reads one share.
func (s *Service) Get(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (Share, error) {
	if _, _, err := s.access.RoleIn(ctx, actor, tenantID); err != nil {
		return Share{}, err
	}
	return s.owned(ctx, tenantID, id)
}

// List reads the tenant's shares.
func (s *Service) List(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, q ListQuery) ([]Share, error) {
	if _, _, err := s.access.RoleIn(ctx, actor, tenantID); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, tenantID, q)
}

// OfTarget lists active shares of a run or suite run (the run's `shares`).
func (s *Service) OfTarget(ctx context.Context, kind Kind, id uuid.UUID) []run.Ref {
	refs, err := s.repo.OfTarget(ctx, string(kind), id)
	if err != nil {
		return nil
	}
	return refs
}

// RatingTokenOf is the public link a global-rating row opens: the run's
// newest share when it is active, else — when the run was never shared — a
// metrics share created now on the author's behalf (publishing to the rating
// is consent to show the run's numbers and how it was set up, so a reader
// can see why it ranks where it does). A share the author revoked or let
// expire is not replaced: no link then.
func (s *Service) RatingTokenOf(ctx context.Context, r run.Run) (string, bool) {
	refs, err := s.repo.OfTarget(ctx, string(KindRun), r.ID)
	if err != nil {
		return "", false
	}
	if len(refs) > 0 {
		sh, err := s.repo.ByID(ctx, refs[0].ID)
		if err != nil || !sh.Active() {
			return "", false
		}
		return sh.Token, true
	}
	s.ratingMu.Lock()
	defer s.ratingMu.Unlock()
	// Another request may have created it while this one waited.
	if refs, err := s.repo.OfTarget(ctx, string(KindRun), r.ID); err == nil && len(refs) > 0 {
		sh, err := s.repo.ByID(ctx, refs[0].ID)
		if err != nil || !sh.Active() {
			return "", false
		}
		return sh.Token, true
	}
	id := r.ID
	sh := Share{
		ID: uuid.New(), TenantID: r.TenantID, Token: newToken(), Kind: KindRun, TargetID: &id, Scope: ScopeMetrics,
		CreatedBy: r.AuthorID, CreatedAt: time.Now().UTC(),
	}
	snap, name, err := s.capture(ctx, auth.Actor{}, sh)
	if err != nil {
		return "", false
	}
	sh.Snapshot, sh.TargetName, sh.CapturedAt, sh.Title = snap, name, snap.CapturedAt, name
	sh.Snapshot.Title = name
	if err := s.repo.Insert(ctx, sh); err != nil {
		return "", false
	}
	tenantID := r.TenantID
	_ = s.audit.Record(ctx, audit.Entry{TenantID: &tenantID, Action: "share.create", Target: audit.Target{Kind: "share", ID: sh.ID.String(), Name: sh.Title}, Details: map[string]any{"kind": sh.Kind, "scope": sh.Scope, "reason": "global_rating"}}) //nolint:errcheck // audit never blocks
	return sh.Token, true
}

// Update changes ttl / scope; a scope change re-captures the snapshot.
func (s *Service) Update(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID, p Patch) (Share, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Share{}, err
	}
	sh, err := s.owned(ctx, tenantID, id)
	if err != nil {
		return Share{}, err
	}
	var expires *time.Time
	if p.TTL != nil && *p.TTL > 0 {
		t := time.Now().UTC().Add(*p.TTL)
		expires = &t
	}
	if err := s.repo.Update(ctx, id, p, expires); err != nil {
		return Share{}, err
	}
	rebuild := false
	if p.Scope != nil && *p.Scope != sh.Scope {
		sh.Scope = *p.Scope
		rebuild = true
	}
	if p.Title != nil && *p.Title != sh.Title {
		sh.Title = *p.Title
		rebuild = true
	}
	if rebuild {
		if _, err := s.rebuild(ctx, actor, sh); err != nil {
			return Share{}, err
		}
	}
	return s.repo.ByID(ctx, id)
}

// Rebuild re-captures the snapshot.
func (s *Service) Rebuild(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (Share, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Share{}, err
	}
	sh, err := s.owned(ctx, tenantID, id)
	if err != nil {
		return Share{}, err
	}
	return s.rebuild(ctx, actor, sh)
}

func (s *Service) rebuild(ctx context.Context, actor auth.Actor, sh Share) (Share, error) {
	snap, name, err := s.capture(ctx, actor, sh)
	if err != nil {
		return Share{}, err
	}
	title := sh.Title
	if title == "" {
		title = name
	}
	snap.Title = title
	if err := s.repo.SetSnapshot(ctx, sh.ID, snap, snap.CapturedAt, title); err != nil {
		return Share{}, err
	}
	_ = s.audit.Record(ctx, audit.Entry{TenantID: &sh.TenantID, Action: "share.rebuild", Target: audit.Target{Kind: "share", ID: sh.ID.String()}}) //nolint:errcheck // audit never blocks
	return s.repo.ByID(ctx, sh.ID)
}

// Revoke stops the link.
func (s *Service) Revoke(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) error {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return err
	}
	if _, err := s.owned(ctx, tenantID, id); err != nil {
		return err
	}
	if err := s.repo.Revoke(ctx, id); err != nil {
		return err
	}
	_ = s.audit.Record(ctx, audit.Entry{TenantID: &tenantID, Action: "share.revoke", Target: audit.Target{Kind: "share", ID: id.String()}}) //nolint:errcheck // audit never blocks
	return nil
}

// Public resolves a token for the public page and counts the view.
func (s *Service) Public(ctx context.Context, token string) (Share, error) {
	sh, err := s.repo.ByToken(ctx, token)
	if err != nil {
		return Share{}, errs.NotFound("share")
	}
	if !sh.Active() {
		return Share{}, errs.NotFound("share")
	}
	_ = s.repo.BumpViews(ctx, sh.ID) //nolint:errcheck // best-effort
	if sh.Snapshot.Comparison != nil {
		comparison := *sh.Snapshot.Comparison
		comparison.Comparison = publicComparison(comparison.Comparison)
		sh.Snapshot.Comparison = &comparison
		sh.Snapshot.Runs = nil
	}
	return sh, nil
}

func newToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // crypto/rand never fails on supported platforms
	return base64.RawURLEncoding.EncodeToString(b)
}

func itoa(i int) string {
	b, _ := json.Marshal(i) //nolint:errcheck // int
	return string(b)
}

func authorOf(a auth.Actor) *uuid.UUID {
	if a.UserID == uuid.Nil {
		return nil
	}
	id := a.UserID
	return &id
}

// MetricsRun resolves the sole run authorized by an active metrics/configs link.
// Its time bounds come from the published snapshot, not later run changes.
func (s *Service) MetricsRun(ctx context.Context, token string) (run.Run, error) {
	sh, err := s.Public(ctx, token)
	if err != nil {
		return run.Run{}, err
	}
	if sh.Scope == ScopeOverview {
		return run.Run{}, errs.Forbidden("this share does not include metrics").Because("this_share_does_not_include_metrics")
	}
	if sh.Kind != KindRun || sh.TargetID == nil || sh.Snapshot.Run == nil {
		return run.Run{}, errs.Invalid("metrics endpoint requires a single-run share").Because("share_metrics_single_run_only")
	}
	r, err := s.run(ctx, sh.TenantID, *sh.TargetID)
	if err != nil {
		return run.Run{}, err
	}
	r.StartedAt = sh.Snapshot.Run.StartedAt
	r.FinishedAt = sh.Snapshot.Run.FinishedAt
	if r.FinishedAt == nil {
		r.FinishedAt = &sh.CapturedAt
	}
	return r, nil
}

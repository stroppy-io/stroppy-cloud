package run

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
	pipelinespec "github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Service owns package launches, run lifecycle actions, reads and favorites. The
// projection of Graphene events into the stored state lives in Projector.
type Service struct {
	pack      *PackAdmission
	repo      Repository
	graphene  Graphene
	access    Access
	profiles  Profiles
	publisher Publisher
	audit     *audit.Service
	// scope binds a Graphene call to a tenant namespace.
	scope func(ctx context.Context, namespace string) context.Context
	// The queue (queue.go).
	pipelines PipelineReadiness
	log       *xlog.Logger
	rules     QueueRules
	nudge     chan struct{}
	// trees are the live trees the pages watch, read once an interval.
	trees *sampled[TreeNode]
}

// NewService wires the use cases.
func NewService(repo Repository, g Graphene, access Access, profiles Profiles, publisher Publisher,
	auditSvc *audit.Service, scope func(context.Context, string) context.Context,
) *Service {
	return &Service{
		repo: repo, graphene: g, access: access, profiles: profiles, publisher: publisher,
		audit: auditSvc, scope: scope, nudge: make(chan struct{}, 1),
		trees: newSampled[TreeNode](treeEvery, time.Now),
	}
}

// How often Graphene is asked for the tree of a run somebody watches, and how
// long one answer may take.
const (
	treeEvery   = 2 * time.Second
	treeTimeout = 10 * time.Second
)

const auditRun = "run"

// Webhook event names.
const (
	EventRunStarted   = "run.started"
	EventRunFinished  = "run.finished"
	EventRunFailed    = "run.failed"
	EventRunCancelled = "run.cancelled"
)

// --- access -----------------------------------------------------------------

func (s *Service) member(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) error {
	_, _, err := s.access.RoleIn(ctx, actor, tenantID)
	return err
}

func (s *Service) writer(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) error {
	_, role, err := s.access.RoleIn(ctx, actor, tenantID)
	if err != nil {
		return err
	}

	if !tenant.Role(role).AtLeast(tenant.RoleMember) {
		return errs.Forbidden("viewers cannot launch or change runs").Because("viewers_cannot_launch_or_change_runs")
	}

	return nil
}

// owned reads a run of the tenant.
func (s *Service) owned(ctx context.Context, tenantID, id uuid.UUID) (Run, error) {
	r, err := s.repo.ByID(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if r.TenantID != tenantID || r.DeletedAt != nil {
		return Run{}, errs.NotFound("run")
	}
	return r, nil
}

// --- launch -----------------------------------------------------------------

func (s *Service) replay(ctx context.Context, tenantID uuid.UUID, key string) (Run, bool, error) {
	if key == "" {
		return Run{}, false, nil
	}
	id, ok, err := s.repo.ByIdempotencyKey(ctx, tenantID, key)
	if err != nil || !ok {
		return Run{}, false, err
	}
	r, err := s.repo.ByID(ctx, id)
	return r, err == nil, err
}

// start hands a stored run to Graphene and records the outcome.
func (s *Service) start(ctx context.Context, row *Run) (Run, error) {
	_ = s.audit.Record(ctx, audit.Entry{
		TenantID: &row.TenantID, Action: "run.launch",
		Target:  audit.Target{Kind: auditRun, ID: row.ID.String(), Name: row.Label()},
		Details: map[string]any{"trigger": row.Trigger},
	}) // audit never blocks
	scoped := s.scope(ctx, row.GrapheneNamespace)

	err := s.pack.submit(scoped, s.graphene, row)
	if errors.Is(err, ErrStartRejected) {
		if row.Snapshot.Pack != nil {
			if cleanupErr := s.pack.finish(ctx, scoped, row, &pipelinespec.PackResult{}); cleanupErr != nil {
				return Run{}, cleanupErr
			}
		}

		// The rejection is returned to the caller below, even if the status write fails.
		_ = s.repo.SetStatus(
			ctx, row.ID, StatusFailed, PhaseDone, "start: "+err.Error(), nil, ptr(time.Now().UTC()),
		)

		return Run{}, errs.Wrap(errs.CodeUnavailable, "graphene rejected the run", err).Because("run_submit_unavailable")
	}

	// A conflict names the run's own execution: the projector follows it.
	if err != nil && !errors.Is(err, ErrStartConflict) {
		// The durable row is the accepted command. A lost answer does not
		// mean rejection; the projector submits it after connection recovery.
		return *row, nil
	}

	s.publish(ctx, row.TenantID, EventRunStarted, *row)

	return s.repo.ByID(ctx, row.ID)
}

func (s *Service) tenantScope(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (slug, ns string, err error) {
	slug, _, err = s.access.RoleIn(ctx, actor, tenantID)
	if err != nil {
		return "", "", err
	}
	ns, err = s.access.NamespaceOf(ctx, tenantID)
	return slug, ns, err
}

// quotaSnapshot refuses a run that is more than a quota's whole limit. The
// recorded limits answer that: they change by hand, and what is used now is
// the queue's to read. A refusal is checked against the cloud first, the limit
// may have been raised since.
func (s *Service) quotaSnapshot(ctx context.Context, profile *provider.Profile, res *pipelinespec.Run) (
	[]provider.Quota, error,
) {
	if profile.QuotasObservedAt != nil {
		if _, never := quotaShortfall(profile.Quotas, nil, *res); !never {
			return profile.Quotas, nil
		}
	}

	quotas, err := s.profiles.FreshQuotas(ctx, *profile)
	if err != nil {
		return nil, errs.Wrap(errs.CodeUnavailable, "provider quotas", err).Because("provider_quota_check_unavailable")
	}

	short, never := quotaShortfall(quotas, nil, *res)
	if !never {
		return quotas, nil
	}

	quota := short.quota
	name := quota.Name

	if quota.Zone != "" {
		name += " (" + quota.Zone + ")"
	}

	return nil, errs.Newf(errs.CodeLimit, "provider quota %s: %.0f needed > %.0f %s limit", name, short.need,
		quota.Limit, quota.Unit).Because("provider_quota_exceeded", "quota", quota.Name, "zone", quota.Zone, "used",
		strconv.FormatFloat(quota.Used, 'f', 0, 64), "need", strconv.FormatFloat(short.need, 'f', 0, 64), "limit",
		strconv.FormatFloat(quota.Limit, 'f', 0, 64), "unit", quota.Unit)
}

// shortfall is the first quota a run does not fit into.
type shortfall struct {
	quota      provider.Quota
	need, free float64
}

// quotaShortfall finds the first quota without room for res once the held
// runs (admitted, machines not created yet, so not in the cloud's usage)
// take their share; never is set when res exceeds the whole limit. Unknown
// quota names are ignored; a zonal quota counts the machines of its zone.
func quotaShortfall(quotas []provider.Quota, held []pipelinespec.Run, res pipelinespec.Run) (sf *shortfall, never bool) {
	total, byZone := runDemand(res)
	type demands struct {
		total  demand
		byZone map[string]demand
	}
	heldDemand := make([]demands, len(held))
	for i, h := range held {
		heldDemand[i].total, heldDemand[i].byZone = runDemand(h)
	}

	var waiting *shortfall

	for _, q := range quotas {
		d := total
		if q.Zone != "" {
			d = byZone[q.Zone]
		}
		need, ok := d.need(q, res)
		if !ok || q.Limit < 0 || need <= 0 {
			continue
		}
		if need > q.Limit {
			return &shortfall{quota: q, need: need, free: max(0, q.Limit-q.Used)}, true
		}
		taken := 0.0
		for i, h := range held {
			hd := heldDemand[i].total
			if q.Zone != "" {
				hd = heldDemand[i].byZone[q.Zone]
			}
			n, _ := hd.need(q, h)
			taken += n
		}

		if waiting == nil && q.Used+taken+need > q.Limit {
			waiting = &shortfall{quota: q, need: need, free: max(0, q.Limit-q.Used-taken)}
		}
	}

	return waiting, false
}

// demand is what a set of machines takes from the provider.
type demand struct {
	machines, cpu, mem, highFreqCPU, disks int
	storage                                map[string]float64
}

// runDemand sums the run's machines, in total and per zone (a machine
// without a location lands in the provider's default zone).
func runDemand(res pipelinespec.Run) (total demand, byZone map[string]demand) {
	var settings struct {
		Zone string `json:"zone"`
	}
	_ = json.Unmarshal(res.Provider.Settings, &settings) //nolint:errcheck // no zone: only cloud-wide quotas apply
	total = demand{storage: map[string]float64{}}
	byZone = map[string]demand{}
	for _, m := range res.Machines {
		zone := m.Location
		if zone == "" {
			zone = settings.Zone
		}
		z, ok := byZone[zone]
		if !ok {
			z = demand{storage: map[string]float64{}}
		}
		total.add(m, res.Provider.Kind)
		z.add(m, res.Provider.Kind)
		byZone[zone] = z
	}
	return total, byZone
}

func (d *demand) add(m pipelinespec.Machine, kind pipelinespec.ProviderKind) {
	d.machines++
	d.mem += m.MemoryGB
	// Yandex counts Compute Optimized vCPUs in their own quota only, not in
	// instanceCores; memory is one quota for every platform.
	if strings.HasPrefix(m.InstanceType, "highfreq-") {
		d.highFreqCPU += m.CPU
	} else {
		d.cpu += m.CPU
	}
	boot := pipelinespec.BootDisk{GB: 40, Type: "network-ssd"}
	if kind == pipelinespec.ProviderAWS {
		boot.Type = "gp3"
	}
	if m.BootDisk != nil {
		boot = *m.BootDisk
	}
	d.storage[boot.Type] += float64(boot.GB)
	d.disks++
	for _, disk := range m.Disks {
		d.storage[disk.Type] += float64(disk.GB)
		d.disks++
	}
}

// need is how much of the quota the machines take; false for a quota the
// check does not know.
func (d demand) need(q provider.Quota, res pipelinespec.Run) (float64, bool) {
	name := strings.ToLower(q.Name)
	switch {
	// A Yandex run joins its profile's network (stroppy-provider-config
	// made it, with the shared NAT when machines are private): it declares
	// one security group and one subnet per zone, and its own NAT gateway
	// and route table only when the profile network has no route out. An
	// AWS run declares its own VPC, group and internet gateway
	// (pipelines/internal/provision).
	case name == "vpc.gateways.count" || name == "vpc.routetables.count":
		if pipelinespec.NeedsPrivateEgress(res) && !sharedEgress(res) {
			return 1, true
		}
		return 0, true
	case name == "vpc.networks.count":
		if res.Provider.Kind == pipelinespec.ProviderYandex {
			return 0, true
		}
		return 1, true
	case name == "vpc.vpcs" || name == "vpc.securitygroups.count" || name == "vpc.security_groups" ||
		name == "vpc.internet_gateways":
		return 1, true
	case name == "vpc.subnets.count":
		return float64(subnetCount(res)), true
	case name == "compute.disks.count":
		return float64(d.disks), true
	case name == instanceQuota:
		return float64(d.machines), true
	// Every machine with a public address takes a dynamic external one.
	case name == "vpc.externaladdresses.count":
		return float64(pipelinespec.PublicAddresses(res)), true
	case name == "compute.hdddisks.size":
		return quotaStorageUnit(d.storage["network-hdd"], q.Unit), true
	case name == "compute.ssddisks.size":
		return quotaStorageUnit(d.storage["network-ssd"], q.Unit), true
	case name == "compute.ssdnonreplicateddisks.size":
		return quotaStorageUnit(d.storage["network-ssd-nonreplicated"], q.Unit), true
	case name == "compute.ssdiom3disks.size":
		return quotaStorageUnit(d.storage["network-ssd-io-m3"], q.Unit), true
	case name == "compute.instancehighfreqcores.count":
		return float64(d.highFreqCPU), true
	case strings.Contains(name, "cpu") || strings.Contains(name, "cores"):
		return float64(d.cpu), true
	case strings.Contains(name, "memory") || strings.Contains(name, "ram"):
		unit := strings.ToLower(q.Unit)
		if strings.Contains(unit, "b") && !strings.Contains(unit, "gb") && !strings.Contains(unit, "gib") {
			return float64(d.mem) * 1024 * 1024 * 1024, true
		}
		return float64(d.mem), true
	}
	return 0, false
}

// sharedEgress reports a Yandex run whose profile network has its own
// route out for private machines.
func sharedEgress(res pipelinespec.Run) bool {
	if res.Provider.Kind != pipelinespec.ProviderYandex {
		return false
	}
	network, err := pipelinespec.YandexNetworkOf(res.Provider.Settings)
	return err == nil && network.SharedEgress()
}

// subnetCount is the zones the run places machines (and a dedicated
// managed YDB) in: one subnet each.
func subnetCount(res pipelinespec.Run) int {
	if res.Provider.Kind == pipelinespec.ProviderYandex {
		if zones, err := pipelinespec.YandexZones(res); err == nil {
			return len(zones)
		}
	}
	var settings struct {
		Zone string `json:"zone"`
	}
	_ = json.Unmarshal(res.Provider.Settings, &settings) //nolint:errcheck // no zone: the default one
	zones := map[string]bool{}
	for _, m := range res.Machines {
		zone := m.Location
		if zone == "" {
			zone = settings.Zone
		}
		zones[zone] = true
	}
	if res.ManagedYDB != nil && res.ManagedYDB.Type == "dedicated" {
		for _, zone := range res.ManagedYDB.Zones {
			zones[zone] = true
		}
	}
	return max(len(zones), 1)
}

func (s *Service) publish(ctx context.Context, tenantID uuid.UUID, event string, r Run) {
	if s.publisher == nil {
		return
	}

	payload := map[string]any{
		"id": r.ID, "name": r.Label(), "test": r.TestName(), "status": r.Status, "phase": r.Phase,
		"status_reason": r.StatusReason, "summary": r.Summary,
	}
	_ = s.publisher.Publish(ctx, tenantID, event, payload) //nolint:errcheck // delivery is best-effort
}

// --- reads ------------------------------------------------------------------

// Peek reads a run without an access check (the caller resolves access
// from the run's tenant).
func (s *Service) Peek(ctx context.Context, id uuid.UUID) (Run, error) {
	r, err := s.repo.ByID(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if r.DeletedAt != nil {
		return Run{}, errs.NotFound("run")
	}
	return r, nil
}

// Get reads one run (any member).
func (s *Service) Get(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (Run, error) {
	if err := s.member(ctx, actor, tenantID); err != nil {
		return Run{}, err
	}
	return s.owned(ctx, tenantID, id)
}

// List filters the tenant's runs; favorites resolve against the actor.
func (s *Service) List(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, q ListQuery) ([]Run, error) {
	if err := s.member(ctx, actor, tenantID); err != nil {
		return nil, err
	}
	if q.FavoritesOf != "" && actor.UserID != uuid.Nil {
		q.FavoritesOf = actor.UserID.String()
	}
	if actor.UserID != uuid.Nil {
		q.ViewerID = actor.UserID.String()
	}
	return s.repo.List(ctx, tenantID, q)
}

// Counts is the status breakdown (dashboard).
func (s *Service) Counts(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (Counts, error) {
	if err := s.member(ctx, actor, tenantID); err != nil {
		return Counts{}, err
	}
	return s.repo.Counts(ctx, tenantID)
}

// Facets are the filter value counts.
func (s *Service) Facets(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) ([]Facet, error) {
	if err := s.member(ctx, actor, tenantID); err != nil {
		return nil, err
	}
	return s.repo.Facets(ctx, tenantID)
}

// TestUsage is how the tenant used each test it ran, by the test's name (any
// member).
func (s *Service) TestUsage(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (map[string]TestUsage, error) {
	if err := s.member(ctx, actor, tenantID); err != nil {
		return nil, err
	}

	return s.repo.TestUsage(ctx, tenantID)
}

// Favorites of the actor by kind.
func (s *Service) Favorites(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, kind string) (map[uuid.UUID]bool, error) {
	if actor.UserID == uuid.Nil {
		return map[uuid.UUID]bool{}, nil
	}
	if err := s.member(ctx, actor, tenantID); err != nil {
		return nil, err
	}
	return s.repo.FavoritesOf(ctx, actor.UserID, tenantID, kind)
}

// SetFavorite marks or unmarks a favorite of the actor.
func (s *Service) SetFavorite(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, kind string, target uuid.UUID, on bool) error {
	if actor.UserID == uuid.Nil {
		return errs.Forbidden("favorites belong to users, not tokens").Because("favorites_belong_to_users_not_tokens")
	}
	if err := s.member(ctx, actor, tenantID); err != nil {
		return err
	}
	return s.repo.SetFavorite(ctx, actor.UserID, tenantID, kind, target, on)
}

// Events pages the timeline after an event id.
func (s *Service) Events(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID, after int64, limit int) ([]Event, error) {
	if _, err := s.Get(ctx, actor, tenantID, id); err != nil {
		return nil, err
	}
	return s.repo.EventsAfter(ctx, id, after, limit)
}

// Tree is the raw Graphene resource tree under the run. Graphene shows
// live records only: once the run hands its infrastructure to the stand
// (keep), the kept root is no longer under the run — it is added back
// here while it lives.
func (s *Service) Tree(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (TreeNode, error) {
	r, err := s.Get(ctx, actor, tenantID, id)
	if err != nil {
		return TreeNode{}, err
	}

	return s.treeOf(ctx, &r)
}

// LiveTree is the tree of a run the caller already may read, at most
// treeEvery old: every page watching the run shares one reading. The reading
// belongs to all of them, so the first one leaving does not cancel it.
func (s *Service) LiveTree(ctx context.Context, r *Run) (TreeNode, error) {
	kept, err := s.trees.of(r.ID, func() (TreeNode, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), treeTimeout)
		defer cancel()

		return s.treeOf(ctx, r)
	})

	return kept.value, err
}

func (s *Service) treeOf(ctx context.Context, run *Run) (TreeNode, error) {
	sctx := s.scope(ctx, run.GrapheneNamespace)

	tree, err := s.graphene.Tree(sctx, run.GrapheneRef())
	if err != nil {
		return TreeNode{}, err
	}
	// What the run kept moved to the pipeline's stand and left the run's
	// tree; the stand names this run as the holder, so it comes back
	// here — the kept infrastructure and the artifacts alike, because
	// the tree is what the run still has.
	if run.StandKept {
		held, err := s.graphene.Holdings(sctx, run.Snapshot.GrapheneStandRef(), run.GrapheneRef())
		if err != nil {
			return TreeNode{}, err
		}
		for _, h := range held {
			node, ok, err := s.graphene.Node(sctx, h.Ref)
			if err != nil {
				return TreeNode{}, err
			}
			if ok {
				node.KeepUntil = h.KeepUntil
				tree.Children = append(tree.Children, node)
			}
		}
	}
	return tree, nil
}

// standHoldings are the infrastructure holdings of a run: what keep
// extends and what release tears down. The run's artifacts sit on the
// same stand so they outlive the run, but they are downloads, not a
// stand — releasing the stand must not destroy what the run produced.
func standHoldings(held []Holding) []Holding {
	out := make([]Holding, 0, len(held))
	for _, h := range held {
		if strings.HasPrefix(h.Ref, "artifact/") {
			continue
		}
		out = append(out, h)
	}
	return out
}

// artifactRefs are the artifact records the run published: the legacy
// pipeline names them in its result (they live under the stand, not the
// run); a package run names the files its test saved, under the artifact
// kind.
func artifactRefs(run *Run) []string {
	var res struct {
		Artifacts []string `json:"artifacts"`
		Files     []struct {
			Name string `json:"name"`
		} `json:"files"`
	}
	if len(run.Result) > 0 {
		_ = json.Unmarshal(run.Result, &res)
	}

	refs := res.Artifacts
	for _, f := range res.Files {
		if f.Name != "" && !slices.Contains(refs, "artifact/"+f.Name) {
			refs = append(refs, "artifact/"+f.Name)
		}
	}
	// A run that failed its connectivity check may have no result; its
	// network snapshots are its own all the same.
	if c := run.State.Connectivity; c != nil {
		for _, s := range c.Snapshots {
			if s.Artifact != "" && !slices.Contains(refs, s.Artifact) {
				refs = append(refs, s.Artifact)
			}
		}
	}

	return refs
}

// Artifacts lists the run's downloadable outputs.
func (s *Service) Artifacts(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) ([]Artifact, error) {
	r, err := s.Get(ctx, actor, tenantID, id)
	if err != nil {
		return nil, err
	}

	refs := artifactRefs(&r)
	if len(refs) == 0 {
		return []Artifact{}, nil
	}
	return s.graphene.Artifacts(s.scope(ctx, r.GrapheneNamespace), refs)
}

// Download streams one artifact; the ref must belong to the run.
func (s *Service) Download(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID, ref string) (Artifact, io.ReadCloser, error) {
	r, err := s.Get(ctx, actor, tenantID, id)
	if err != nil {
		return Artifact{}, nil, err
	}

	arts, err := s.graphene.Artifacts(s.scope(ctx, r.GrapheneNamespace), artifactRefs(&r))
	if err != nil {
		return Artifact{}, nil, err
	}
	for _, a := range arts {
		if a.Ref == ref || a.ID() == ref || a.Name == ref {
			rc, err := s.graphene.Download(s.scope(ctx, r.GrapheneNamespace), a.Ref)
			return a, rc, err
		}
	}
	return Artifact{}, nil, errs.NotFound("artifact")
}

// --- actions ----------------------------------------------------------------

// Patch changes the run's own metadata.
func (s *Service) Patch(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID, p MetaPatch) (Run, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Run{}, err
	}
	if _, err := s.owned(ctx, tenantID, id); err != nil {
		return Run{}, err
	}
	if err := s.repo.UpdateMeta(ctx, id, p); err != nil {
		return Run{}, err
	}

	_ = s.audit.Record(ctx, audit.Entry{
		TenantID: &tenantID, Action: "run.update",
		Target:  audit.Target{Kind: auditRun, ID: id.String()},
		Details: nil,
	}) // audit never blocks
	return s.repo.ByID(ctx, id)
}

// Cancel asks Graphene to stop the run; the projector records the end.
func (s *Service) Cancel(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (Run, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Run{}, err
	}
	r, err := s.owned(ctx, tenantID, id)
	if err != nil {
		return Run{}, err
	}
	if r.Status.Terminal() {
		return Run{}, errs.Conflict("run already finished").Because("run_already_finished")
	}
	if err := s.CancelRun(ctx, r, "cancel requested"); err != nil {
		return Run{}, err
	}

	_ = s.audit.Record(ctx, audit.Entry{
		TenantID: &tenantID, Action: "run.cancel",
		Target:  audit.Target{Kind: auditRun, ID: id.String()},
		Details: nil,
	}) // audit never blocks
	return s.repo.ByID(ctx, id)
}

// CancelRun stops a run without an access check (the caller checked it): a queued run ends at once, a
// started one is asked to stop in Graphene.
func (s *Service) CancelRun(ctx context.Context, r Run, reason string) error {
	if r.Queued() {
		ok, err := s.repo.CancelQueued(ctx, r.ID, reason)
		if err != nil {
			return err
		}
		if ok {
			cur, err := s.repo.ByID(ctx, r.ID)
			if err == nil {
				s.publish(ctx, r.TenantID, EventRunCancelled, cur)
			}
			s.Nudge()
			return nil
		}
		// Admitted meanwhile: cancel it as a started run.
		if r, err = s.repo.ByID(ctx, r.ID); err != nil {
			return err
		}
		if r.Status.Terminal() {
			return nil
		}
	}
	// Mark first: the projector may record the terminal status the
	// moment Graphene acknowledges, and a terminal status never moves back.
	if err := s.repo.SetStatus(ctx, r.ID, StatusCancelling, r.Phase, reason, nil, nil); err != nil {
		return err
	}
	if err := s.graphene.CancelRun(s.scope(ctx, r.GrapheneNamespace), r.GrapheneID()); err != nil {
		return errs.Wrap(errs.CodeUnavailable, "cancel", err).Because("cancel_unavailable")
	}
	return nil
}

// Delete soft-deletes the run and removes its Graphene resources.
func (s *Service) Delete(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) error {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return err
	}
	r, err := s.owned(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if !r.Status.Terminal() {
		return errs.Conflict("cancel the run before deleting it").Because("cancel_run_before_delete")
	}
	// The run leaves the console now; Graphene takes its cloud resources down
	// in the sweeper's time (the cascade is minutes, and is asked again until
	// Graphene confirms it).
	if err := s.repo.SoftDelete(ctx, id); err != nil {
		return err
	}

	_ = s.audit.Record(ctx, audit.Entry{
		TenantID: &tenantID, Action: "run.delete",
		Target:  audit.Target{Kind: auditRun, ID: id.String()},
		Details: nil,
	}) // audit never blocks
	return nil
}

// KeepExtend prolongs a kept stand.
func (s *Service) KeepExtend(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID, d time.Duration) (Run, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Run{}, err
	}
	r, err := s.owned(ctx, tenantID, id)
	if err != nil {
		return Run{}, err
	}
	if !r.StandKept {
		return Run{}, errs.Conflict("the stand is not kept").Because("the_stand_is_not_kept")
	}
	sctx := s.scope(ctx, r.GrapheneNamespace)

	held, err := s.graphene.Holdings(sctx, r.Snapshot.GrapheneStandRef(), r.GrapheneRef())
	if err != nil {
		return Run{}, errs.Wrap(errs.CodeUnavailable, "stand", err).Because("stand_unavailable")
	}
	held = standHoldings(held)
	if len(held) == 0 {
		return Run{}, errs.Conflict("the stand holds nothing of this run any more").Because("stand_lost_run")
	}
	for _, h := range held {
		if err := s.graphene.KeepExtend(sctx, r.Snapshot.GrapheneStandRef(), h.Ref, d); err != nil {
			return Run{}, errs.Wrap(errs.CodeUnavailable, "extend", err).Because("stand_unavailable")
		}
	}
	until := time.Now().UTC().Add(d)
	if err := s.repo.SetKeep(ctx, id, true, &until); err != nil {
		return Run{}, err
	}

	_ = s.audit.Record(ctx, audit.Entry{
		TenantID: &tenantID, Action: "run.keep.extend",
		Target:  audit.Target{Kind: auditRun, ID: id.String()},
		Details: map[string]any{"duration": d.String()},
	}) // audit never blocks
	return s.repo.ByID(ctx, id)
}

// KeepRelease tears a kept stand down now.
func (s *Service) KeepRelease(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (Run, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Run{}, err
	}
	r, err := s.owned(ctx, tenantID, id)
	if err != nil {
		return Run{}, err
	}
	if !r.StandKept {
		return Run{}, errs.Conflict("the stand is not kept").Because("the_stand_is_not_kept")
	}
	sctx := s.scope(ctx, r.GrapheneNamespace)

	held, err := s.graphene.Holdings(sctx, r.Snapshot.GrapheneStandRef(), r.GrapheneRef())
	if err != nil {
		return Run{}, errs.Wrap(errs.CodeUnavailable, "stand", err).Because("stand_unavailable")
	}
	for _, h := range standHoldings(held) {
		if err := s.graphene.KeepRelease(sctx, r.Snapshot.GrapheneStandRef(), h.Ref); err != nil {
			return Run{}, errs.Wrap(errs.CodeUnavailable, "release", err).Because("stand_unavailable")
		}
	}
	if err := s.repo.SetKeep(ctx, id, false, nil); err != nil {
		return Run{}, err
	}

	_ = s.audit.Record(ctx, audit.Entry{
		TenantID: &tenantID, Action: "run.keep.release",
		Target:  audit.Target{Kind: auditRun, ID: id.String()},
		Details: nil,
	}) // audit never blocks

	return s.repo.ByID(ctx, id)
}

// --- helpers ----------------------------------------------------------------

// SortedPhases returns the phases in canonical order.
func (st *State) SortedPhases() []PhaseState {
	out := append([]PhaseState(nil), st.Phases...)
	idx := map[Phase]int{}
	for i, p := range PhaseOrder {
		idx[p] = i
	}
	sort.SliceStable(out, func(i, j int) bool { return idx[out[i].ID] < idx[out[j].ID] })
	return out
}

func authorOf(a auth.Actor) *uuid.UUID {
	if a.UserID == uuid.Nil {
		return nil
	}
	id := a.UserID
	return &id
}

func quotaStorageUnit(gb float64, unit string) float64 {
	u := strings.ToLower(unit)
	if u == "bytes" || u == "byte" || u == "b" {
		return gb * (1 << 30)
	}
	return gb
}

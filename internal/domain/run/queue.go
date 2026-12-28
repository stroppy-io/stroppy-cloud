package run

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/settings"
	pipelinespec "github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The queue: a launch stores the run queued (pending, never handed to
// Graphene) and the queue starts it once the tenant has room for it — its
// pipelines pushed at this server's revision, a free max_concurrent_runs
// slot, provider quota for its machines and,
// on Yandex, free blocks of the profile's address pool for its subnets (the
// queue allocates them at admission and stores them in the run's spec).
// A run that does not fit waits; the ones behind it that fit go first.
// The tenant may hold its queue with rules of its own (queue_rules.go): a
// pause, machines left free, runs of a system at the same time.
// Runs a schedule launched come before the rest (prioritize), and while one
// waits its machines stay reserved in its profile, so a manual run behind
// it starts only in the room left (scheduledReservation).
// Nothing waits forever by mistake: a run that can never fit (more than a
// quota's whole limit) is refused at launch.

// WithQueue gives the queue what it checks besides quotas.
func (s *Service) WithQueue(pipelines PipelineReadiness, rules QueueRules, log *xlog.Logger) {
	s.pipelines, s.rules, s.log = pipelines, rules, log
}

// Nudge asks the queue loop for a pass now (a run finished, a tenant got
// its pipelines). Never blocks.
func (s *Service) Nudge() {
	select {
	case s.nudge <- struct{}{}:
	default:
	}
}

// RunQueue admits queued runs on every tick and nudge until ctx ends.
func (s *Service) RunQueue(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		s.AdmitQueued(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.nudge:
		}
	}
}

// AdmitQueued makes one pass over every tenant with queued runs and starts
// the admitted ones; returns how many started.
func (s *Service) AdmitQueued(ctx context.Context) int {
	queued, err := s.repo.Queued(ctx)
	if err != nil {
		s.warn("queue: list", err)
		return 0
	}
	byTenant := map[uuid.UUID][]Run{}
	var order []uuid.UUID
	for _, r := range queued {
		if _, ok := byTenant[r.TenantID]; !ok {
			order = append(order, r.TenantID)
		}
		byTenant[r.TenantID] = append(byTenant[r.TenantID], r)
	}
	started := 0
	for _, tenantID := range order {
		started += s.admitTenant(ctx, tenantID, byTenant[tenantID])
	}
	return started
}

// admitTenantNow is the launch path: one pass over the tenant right after
// its run was stored, so a run with room starts without waiting a tick.
func (s *Service) admitTenantNow(ctx context.Context, tenantID uuid.UUID) {
	queued, err := s.repo.QueuedOf(ctx, tenantID)
	if err != nil {
		s.warn("queue: list", err)
		return
	}
	s.admitTenant(ctx, tenantID, queued)
}

// admitTenant decides the tenant's queued runs in order under the tenant
// lock (one decision at a time across servers), then starts the admitted.
func (s *Service) admitTenant(ctx context.Context, tenantID uuid.UUID, queued []Run) int {
	if len(queued) == 0 {
		return 0
	}
	// Quotas are read before the lock: a refresh runs a pipeline.
	quotas := map[uuid.UUID]quotaRead{}
	for _, r := range queued {
		id := r.Snapshot.ProviderProfile.ID
		if _, ok := quotas[id]; ok || id == uuid.Nil {
			continue
		}
		quotas[id] = s.readQuotas(ctx, tenantID, id)
	}

	image := s.packImage(ctx, queued)

	var admitted []Run
	err := s.repo.Admit(ctx, tenantID, func(ctx context.Context) error {
		admitted = admitted[:0]
		// The list read before the lock may be stale (another pass admitted
		// some, a launch added some): decide on the one under the lock.
		var err error
		if queued, err = s.repo.QueuedOf(ctx, tenantID); err != nil {
			return err
		}

		prioritize(queued)

		rules, err := s.readRules(ctx, tenantID)
		if err != nil {
			return err
		}

		choice, err := s.decideWithImage(ctx, tenantID, queued, quotas, image, &rules)
		if err != nil {
			return err
		}

		for i := range queued {
			row := &queued[i]
			if !choice.admit[i] {
				if choice.waits[i] != row.Queue {
					if err := s.repo.SetQueue(ctx, row.ID, choice.waits[i]); err != nil {
						return err
					}
				}

				continue
			}

			ok, err := s.repo.AdmitQueued(ctx, row.ID)
			if err != nil {
				return err
			}

			if !ok {
				continue
			}

			if choice.specs[i] != nil {
				row.RunSpec = choice.specs[i]
			}

			if row.Snapshot.Pack != nil {
				row.PipelineRevision = image
			}

			if choice.specs[i] != nil || row.Snapshot.Pack != nil {
				if err := s.repo.SetQueuedSpec(ctx, row.ID, row.RunSpec, row.PipelineRevision); err != nil {
					return err
				}
			}

			admitted = append(admitted, *row)
		}

		return nil
	})
	if err != nil {
		s.warn("queue: admit", err)
		return 0
	}
	for _, r := range admitted {
		now := time.Now().UTC()
		r.AdmittedAt = &now
		if _, err := s.start(ctx, &r); err != nil {
			s.warn("queue: start", err)
		}
	}
	return len(admitted)
}

type quotaRead struct {
	profile provider.Profile
	quotas  []provider.Quota
	err     error
}

func (s *Service) readQuotas(ctx context.Context, tenantID, profileID uuid.UUID) quotaRead {
	p, err := s.profiles.ByID(ctx, tenantID, profileID)
	if err != nil {
		return quotaRead{err: err}
	}
	if p.Status != provider.StatusReady {
		return quotaRead{profile: p}
	}
	q, err := s.profiles.FreshQuotas(ctx, p)
	return quotaRead{profile: p, quotas: q, err: err}
}

// decision is the verdict per queued run, by index.
type decision struct {
	admit []bool
	waits []Queue
	// specs are the rewritten specs of admitted runs (their subnets).
	specs []json.RawMessage
}

// decide walks the queue in order: each run either takes its room (a
// slot, quota) or records what it waits for and lets the next try.
//
//nolint:funlen,gocognit // one ordered checklist
func (s *Service) decide(ctx context.Context, tenantID uuid.UUID, queued []Run, quotas map[uuid.UUID]quotaRead) (decision, error) {
	return s.decideWithImage(ctx, tenantID, queued, quotas, "", &settings.Queue{})
}

func (s *Service) decideWithImage(
	ctx context.Context, tenantID uuid.UUID, queued []Run, quotas map[uuid.UUID]quotaRead, image string,
	rules *settings.Queue,
) (decision, error) {
	decisionOut := decision{
		admit: make([]bool, len(queued)), waits: make([]Queue, len(queued)), specs: make([]json.RawMessage, len(queued)),
	}
	// Another pass may have admitted everything between the read and the lock.
	if len(queued) == 0 {
		return decisionOut, nil
	}

	wait, err := s.queueWait(ctx, tenantID, queued[0].GrapheneNamespace)
	if err != nil {
		return decisionOut, err
	}

	if wait.WaitingFor == "" {
		wait = pauseWait(rules.Pause)
	}

	if wait.WaitingFor != "" {
		for i := range queued {
			wait.Position = i + 1
			decisionOut.waits[i] = wait
		}

		return decisionOut, nil
	}

	held, created, err := s.startingRoom(ctx, tenantID, rules.CreatingAtOnce)
	if err != nil {
		return decisionOut, err
	}

	systems, err := s.repo.GoingSystems(ctx, tenantID)
	if err != nil {
		return decisionOut, err
	}

	room := queueRoom{
		pools: map[uuid.UUID]*subnetPool{},
		held:  held, quotas: quotas,
		going: newGoing(rules.AtOnce, systems), spare: rules.SpareMachines, creating: created,
	}

	for i := range queued {
		row := &queued[i]

		choice, rewritten, err := s.decideOne(ctx, tenantID, row, &room, image != "")
		if err != nil {
			return decisionOut, err
		}

		decisionOut.admit[i] = choice.WaitingFor == ""
		if decisionOut.admit[i] {
			decisionOut.specs[i] = rewritten
		} else {
			choice.Position = i + 1
			decisionOut.waits[i] = choice
		}
		// A scheduled run that waits keeps its machines reserved in its
		// profile: the runs behind it start only in the room left after it,
		// so a long manual run cannot take the quota while the scheduled one waits.
		room.reserveSchedule(row, decisionOut.admit[i], decisionOut.waits[i].WaitingFor)
	}

	return decisionOut, nil
}

// startingRoom is what the admitted runs whose machines may not exist yet
// take: their demands by profile and the machines being created.
func (s *Service) startingRoom(
	ctx context.Context, tenantID uuid.UUID, limit int,
) (map[uuid.UUID][]pipelinespec.Run, creating, error) {
	created := creating{limit: limit}

	starting, err := s.repo.Starting(ctx, tenantID)
	if err != nil {
		return nil, created, err
	}

	held := map[uuid.UUID][]pipelinespec.Run{}

	for _, st := range starting {
		demand, err := s.startingDemand(ctx, st)
		if err != nil {
			return nil, created, err
		}

		created.add(&demand)

		if demand.Resume == nil {
			held[st.ProfileID] = append(held[st.ProfileID], demand)
		}
	}

	return held, created, nil
}

// queueWait checks the tenant again because admission can follow launch much later.
func (s *Service) queueWait(ctx context.Context, tenantID uuid.UUID, namespace string) (Queue, error) {
	suspended, err := s.access.Suspended(ctx, tenantID)
	if err != nil {
		return Queue{}, err
	}

	if suspended {
		return Queue{WaitingFor: WaitSuspended}, nil
	}

	if s.pipelines != nil {
		if ready, status := s.pipelines.PipelinesReady(ctx, namespace); !ready {
			return Queue{WaitingFor: WaitPipelines, Detail: status}, nil
		}
	}

	return Queue{}, nil
}

type queueRoom struct {
	pools  map[uuid.UUID]*subnetPool
	held   map[uuid.UUID][]pipelinespec.Run
	quotas map[uuid.UUID]quotaRead
	going  *going
	// spare is how many machines of the quota stay free.
	spare    int
	creating creating
}

func (room *queueRoom) reserveSchedule(row *Run, admitted bool, waiting WaitReason) {
	reserved, ok := scheduledReservation(*row, admitted, waiting)
	if !ok {
		return
	}

	profileID := row.Snapshot.ProviderProfile.ID
	room.held[profileID] = append(room.held[profileID], reserved)
}

func (s *Service) decideOne(
	ctx context.Context, tenantID uuid.UUID, row *Run, room *queueRoom, packReady bool,
) (Queue, json.RawMessage, error) {
	// A run the cloud refused is not looked at before its pause ends.
	if after := row.Queue.NotBefore; after.After(time.Now()) {
		return Queue{
			WaitingFor: WaitQuota, Quota: row.Queue.Quota, Zone: row.Queue.Zone, Detail: row.Queue.Detail, NotBefore: after,
		}, nil, nil
	}

	isPack := row.Snapshot.Pack != nil
	if isPack && !packReady {
		return Queue{WaitingFor: WaitPipelines}, nil, nil
	}

	systems := systemsOf(row)
	if wait := room.going.wait(systems); wait.WaitingFor != "" {
		return wait, nil, nil
	}

	demand, err := admissionSpec(row)
	if err != nil {
		return Queue{}, nil, err
	}

	profileID := row.Snapshot.ProviderProfile.ID
	if quota := room.quotaWait(profileID, &demand); quota.WaitingFor != "" {
		return quota, nil, nil
	}

	if wait := room.creating.wait(&demand); wait.WaitingFor != "" {
		return wait, nil, nil
	}

	rewritten, trial, wait, err := s.trialSubnet(ctx, tenantID, row, room, &demand)
	if err != nil || wait.WaitingFor != "" {
		return wait, nil, err
	}

	if isPack {
		leased, err := s.pack.lease(ctx, row)
		if err != nil {
			return Queue{}, nil, err
		}

		if !leased {
			return Queue{WaitingFor: WaitStandLeased}, nil, nil
		}
	}

	if trial != nil {
		room.pools[profileID] = trial
	}

	if demand.Resume == nil {
		room.held[profileID] = append(room.held[profileID], demand)
	}

	room.going.add(systems)
	room.creating.add(&demand)

	return Queue{}, rewritten, nil
}

func (room *queueRoom) quotaWait(profileID uuid.UUID, demand *pipelinespec.Run) Queue {
	// A run that orders nothing from a provider (a stand operation on
	// brought machines) takes no quota.
	if demand.Resume != nil || (len(demand.Machines) == 0 && demand.ManagedYDB == nil) {
		return Queue{}
	}

	read, sampled := room.quotas[profileID]
	if !sampled {
		return Queue{WaitingFor: WaitQuotaUnknown}
	}

	if reason, detail, waits := profileWait(read); waits {
		return Queue{WaitingFor: reason, Detail: detail}
	}

	if short, _ := quotaShortfall(read.quotas, room.held[profileID], *demand); short != nil {
		return Queue{
			WaitingFor: WaitQuota, Quota: short.quota.Name, Zone: short.quota.Zone,
			Need: short.need, Free: short.free, Unit: short.quota.Unit,
		}
	}

	return spareWait(read.quotas, room.held[profileID], demand, room.spare)
}

func (s *Service) trialSubnet(
	ctx context.Context, tenantID uuid.UUID, row *Run, room *queueRoom, demand *pipelinespec.Run,
) (json.RawMessage, *subnetPool, Queue, error) {
	// A run of brought machines only still declares its security group and
	// the profile zone's subnet: spec.YandexZones decides for both sides.
	// Enrolling machines over ssh provisions nothing.
	if demand.Resume != nil || demand.Provider.Kind != pipelinespec.ProviderYandex || row.enrolls() {
		return nil, nil, Queue{}, nil
	}

	profileID := row.Snapshot.ProviderProfile.ID

	pool, found := room.pools[profileID]
	if !found {
		runs, err := s.repo.NetworkRuns(ctx, tenantID, profileID, time.Now().Add(-subnetCleanup))
		if err != nil {
			return nil, nil, Queue{}, err
		}

		pool = newSubnetPool(runs)
		room.pools[profileID] = pool
	}

	trial := *pool

	rewritten, wait, err := allocateRun(&trial, *demand, row.RunSpec)
	if err != nil {
		return nil, nil, Queue{}, err
	}

	if wait != "" {
		return nil, nil, Queue{WaitingFor: WaitSubnets, Detail: wait}, nil
	}

	return rewritten, &trial, Queue{}, nil
}

// profileWait is what holds every run of a profile before its quotas are
// looked at: quotas that could not be read, a profile not ready, or one
// from before the profile network (UpgradeStale gives it one; no run starts
// on a network of its own).
func profileWait(qr quotaRead) (reason WaitReason, detail string, waits bool) {
	switch {
	case qr.err != nil:
		return WaitQuotaUnknown, qr.err.Error(), true
	case qr.profile.Status != provider.StatusReady:
		return WaitProvider, string(qr.profile.Status), true
	case !qr.profile.Configured():
		return WaitProvider, string(provider.StatusVerifying), true
	default:
		return "", "", false
	}
}

// scheduledReservation is the spec a run keeps reserved while it waits: a
// scheduled run that did
// not start for a quota or the subnets. A resumed run holds
// nothing new.
func scheduledReservation(r Run, admitted bool, waiting WaitReason) (pipelinespec.Run, bool) {
	if r.ScheduleID == nil || admitted {
		return pipelinespec.Run{}, false
	}
	switch waiting {
	case WaitQuota, WaitSubnets, WaitSpareMachines:
	case WaitPipelines, WaitQuotaUnknown, WaitProvider, WaitSuspended, WaitStandLeased,
		WaitPaused, WaitFailures, WaitAtOnce, WaitCreating:
		// Nothing of the tenant starts on these, so there is nothing to keep.
		return pipelinespec.Run{}, false
	default:
		return pipelinespec.Run{}, false
	}

	spec, err := admissionSpec(&r)
	if err != nil || spec.Resume != nil {
		return pipelinespec.Run{}, false
	}
	return spec, true
}

// prioritize orders the queue: runs a schedule launched first, then the
// rest, each in the order they were queued. A schedule is a promise of a
// time; a manual run waits behind it instead of delaying it.
func prioritize(queued []Run) {
	slices.SortStableFunc(queued, func(a, b Run) int {
		switch {
		case a.ScheduleID != nil && b.ScheduleID == nil:
			return -1
		case a.ScheduleID == nil && b.ScheduleID != nil:
			return 1
		default:
			return 0
		}
	})
}

// allocateRun gives a Yandex run its subnets from the pool and returns the
// spec carrying them; waitPool names the pool when it has no room. A spec
// the zones cannot be read from passes unchanged: the pipeline refuses it
// with the reason instead of the run waiting forever.
func allocateRun(pool *subnetPool, spec pipelinespec.Run, raw json.RawMessage) (rewritten json.RawMessage, waitPool string, err error) {
	network, err := pipelinespec.YandexNetworkOf(spec.Provider.Settings)
	if err != nil {
		return nil, "", nil //nolint:nilerr // the pipeline reports it
	}
	zones, err := pipelinespec.YandexZones(spec)
	if err != nil {
		return nil, "", nil //nolint:nilerr // the pipeline reports it
	}
	subnets, err := pool.allocate(network.Pool(), zones)
	switch {
	case errors.Is(err, errPoolFull):
		return nil, network.Pool(), nil
	case err != nil:
		return nil, "", nil //nolint:nilerr // the pipeline reports it
	}
	// Only network.subnets changes: the stored spec is otherwise kept
	// byte for byte (it was baked at launch).
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, "", err
	}
	var net map[string]json.RawMessage
	if len(doc["network"]) > 0 {
		if err := json.Unmarshal(doc["network"], &net); err != nil {
			return nil, "", err
		}
	}
	if net == nil {
		net = map[string]json.RawMessage{}
	}
	if net["subnets"], err = json.Marshal(subnets); err != nil {
		return nil, "", err
	}
	if doc["network"], err = json.Marshal(net); err != nil {
		return nil, "", err
	}
	rewritten, err = json.Marshal(doc)
	return rewritten, "", err
}

func (s *Service) warn(msg string, err error) {
	if s.log != nil {
		s.log.Warn(msg, xlog.Error("error", err))
	}
}

// enrolls is a stand operation taking machines over ssh: it provisions nothing.
func (r *Run) enrolls() bool {
	return r.Snapshot.Pack != nil && r.Snapshot.Pack.StandOp != nil && r.Snapshot.Pack.StandOp.Kind == StandOpEnroll
}

package api

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packpages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/paging"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/share"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// --- wire mapping -----------------------------------------------------------

func optTime(t *time.Time) oas.OptNilDateTime {
	if t == nil {
		return oas.OptNilDateTime{Null: true, Set: true}
	}
	return oas.NewOptNilDateTime(*t)
}

// optString is a text that may be missing: an empty one is.
func optString(s string) oas.OptString {
	return oas.OptString{Value: s, Set: s != ""}
}

// optTrue is a flag named only when it is raised.
func optTrue(raised bool) oas.OptBool {
	return oas.OptBool{Value: raised, Set: raised}
}

func optUUID(id *uuid.UUID) oas.OptUUID {
	if id == nil {
		return oas.OptUUID{}
	}
	return oas.NewOptUUID(*id)
}

func snapshotOf(s run.Snapshot) oas.RunSnapshot {
	out := oas.RunSnapshot{
		ProviderProfile: oas.Ref{ID: s.ProviderProfile.ID, Name: oas.NewOptString(s.ProviderProfile.Name)},
	}
	if s.Keep != "" {
		out.Keep = oas.NewOptString(s.Keep)
	}
	return out
}

func summaryOf(summary run.Summary) oas.RunSummary {
	out := oas.RunSummary{ProgressPct: oas.NewOptFloat64(summary.ProgressPct)}

	if summary.ProviderKind != "" {
		out.ProviderKind = oas.NewOptProviderKind(oas.ProviderKind(summary.ProviderKind))
	}

	if summary.ProviderProfile != nil {
		profile := oas.Ref{ID: summary.ProviderProfile.ID, Name: oas.NewOptString(summary.ProviderProfile.Name)}
		out.ProviderProfile = oas.NewOptRef(profile)
	}

	if len(summary.PackageMeasures) > 0 {
		measures := make(oas.RunSummaryPackageMeasures, len(summary.PackageMeasures))

		for key, m := range summary.PackageMeasures {
			measures[key] = oas.RunSummaryPackageMeasuresItem{
				Value: m.Value, Unit: m.Unit, Better: oas.RunSummaryPackageMeasuresItemBetter(m.Better),
			}
		}

		out.PackageMeasures = oas.NewOptRunSummaryPackageMeasures(measures)
	}

	return out
}

// runSummaryOf adds what is derived from the live run to its stored summary;
// sample is the live sample of its open step, read from the metrics store.
func runSummaryOf(live *run.Run, sample run.StepLive) oas.RunSummary {
	out := summaryOf(live.Summary)
	if live.Snapshot.Pack != nil {
		out.PackAlertCount = oas.NewOptInt(len(live.State.PackAlerts))
		out.PackStep = currentPackStep(live, sample)
	}

	finishSummary(&out, live)

	return out
}

// currentPackStep is the step a live package run is in, with how long it
// has run, how far it is and how busy (the last sample read from the metrics
// store); none once the run is over.
func currentPackStep(r *run.Run, sample run.StepLive) oas.OptRunSummaryPackStep {
	step, ok := r.State.CurrentPackStep()
	if !ok || r.Status.Terminal() {
		return oas.OptRunSummaryPackStep{}
	}

	current := oas.RunSummaryPackStep{Key: step.Key, StartedAt: step.StartedAt}
	if step.Name != "" {
		current.Name = oas.NewOptString(step.Name)
	}

	if step.ExpectedMS > 0 {
		current.ExpectedMs = oas.NewOptInt64(step.ExpectedMS)
	}

	if sample.Ratio != nil {
		current.Ratio = oas.NewOptFloat64(*sample.Ratio)
	}

	if sample.Activities != nil {
		current.Activities = oas.NewOptFloat64(*sample.Activities)
	}

	return oas.NewOptRunSummaryPackStep(current)
}

// finishSummary adds what is derived from the clock to a live run's
// summary: progress and the times it is expected to reach.
func finishSummary(out *oas.RunSummary, source *run.Run) {
	now := time.Now()
	out.ProgressPct = oas.NewOptFloat64(math.Round(source.ProgressPct(now)))
	out.PhaseProgressPct = oas.NewOptFloat64(math.Round(source.PhaseProgressPct(now)))
}

func (h *Handler) runOf(ctx context.Context, source *run.Run, favorite *bool) *oas.Run {
	out := &oas.Run{
		ID: source.ID, Status: oas.RunStatus(source.Status), Phase: oas.RunPhase(source.Phase),
		StandKept: source.StandKept, KeepUntil: optTime(source.KeepUntil), Trigger: oas.Trigger(source.Trigger),
		Snapshot: snapshotOf(source.Snapshot),
		Rating:   oas.RatingFlags{Tenant: oas.NewOptBool(source.RatingTenant), Global: oas.NewOptBool(source.RatingGlobal)},
		Labels:   oas.NewOptRunLabels(oas.RunLabels(tagsOf(source.Labels))), CreatedAt: source.CreatedAt,
		StartedAt: optTime(source.StartedAt), FinishedAt: optTime(source.FinishedAt),
		Summary: oas.NewOptRunSummary(runSummaryOf(source, h.stepProgress(ctx, source))),
		Shares:  h.sharesOf(ctx, share.KindRun, source.ID),
		Graphene: oas.NewOptRunGraphene(oas.RunGraphene{
			RunRef: oas.NewOptString(source.GrapheneRef()), Namespace: oas.NewOptString(source.GrapheneNamespace),
		}),
	}

	attachPack(out, source)
	attachRest(out, source, favorite)

	return out
}

// stepProgress is the open step's last sample; a console without a metrics
// store has none.
func (h *Handler) stepProgress(ctx context.Context, r *run.Run) run.StepLive {
	if h.deps.Progress == nil {
		return run.StepLive{}
	}

	return h.deps.Progress.Of(ctx, r)
}

// attachPack sets what a package run or a stand operation adds to a run.
func attachPack(out *oas.Run, r *run.Run) {
	if pack := r.Snapshot.Pack; pack != nil {
		// An enrollment pins no test: it is a stand operation, not a package run.
		if pack.Test != "" {
			out.Pack = oas.NewOptPackRunPin(oas.PackRunPin{
				Test: pack.Test, Title: wordsOf(pack.Title), ClosureSHA256: pack.ClosureSHA256,
			})
		}

		if op := pack.StandOp; op != nil {
			out.StandOp = oas.NewOptRunStandOp(oas.RunStandOp{
				Stand: op.Stand, Kind: oas.StandOpKind(op.Kind), Machines: op.Machines,
			})
		}

		out.PackSpec.SetTo(packSpecOf(pack))
	}
}

// attachRest sets the optional members of a run: its reason, queue, trigger,
// notes, author, favorite mark, duration and pipeline revision.
func attachRest(out *oas.Run, source *run.Run, favorite *bool) {
	if source.StatusReason != "" && source.Snapshot.Pack == nil {
		out.StatusReason = oas.NewOptString(source.StatusReason)
	}

	if source.Queued() && source.Queue.WaitingFor != "" {
		out.Queue = oas.NewOptRunQueue(queueOf(source.Queue))
	}

	if source.ScheduleID != nil || source.ParentRunID != nil {
		ref := oas.RunTriggerRef{
			ScheduleID:  optUUID(source.ScheduleID),
			ParentRunID: optUUID(source.ParentRunID),
		}

		out.TriggerRef = oas.NewOptRunTriggerRef(ref)
	}

	if source.Notes != "" {
		out.Notes = oas.NewOptString(source.Notes)
	}

	if source.AuthorID != nil {
		out.Author.ID = source.AuthorID.String()
	}

	if favorite != nil {
		out.IsFavorite = oas.NewOptBool(*favorite)
	}

	if source.DurationSeconds != nil {
		seconds := time.Duration(*source.DurationSeconds * float64(time.Second)).Round(time.Second)
		out.Duration = oas.NewOptNilString(seconds.String())
	} else {
		out.Duration = oas.OptNilString{Null: true, Set: true}
	}

	if source.PipelineRevision != "" {
		g := out.Graphene.Value
		g.PipelineRevision = oas.NewOptString(source.PipelineRevision)
		out.Graphene = oas.NewOptRunGraphene(g)
	}
}

func queueOf(q run.Queue) oas.RunQueue {
	out := oas.RunQueue{WaitingFor: oas.RunWaitReason(q.WaitingFor), Position: q.Position}
	if q.Quota != "" {
		out.Quota, out.Need, out.Free = oas.NewOptString(q.Quota), oas.NewOptFloat64(q.Need), oas.NewOptFloat64(q.Free)
	}
	if q.Zone != "" {
		out.Zone = oas.NewOptString(q.Zone)
	}
	if q.Unit != "" {
		out.Unit = oas.NewOptString(q.Unit)
	}
	if q.Detail != "" {
		out.Detail = oas.NewOptString(q.Detail)
	}
	return out
}

// favoriteOf resolves the actor's favorite flag for one run.
func (h *Handler) favoritesOf(ctx context.Context, a authActor, tenantID uuid.UUID) map[uuid.UUID]bool {
	favs, err := h.deps.Runs.Favorites(ctx, a, tenantID, "run")
	if err != nil {
		return map[uuid.UUID]bool{}
	}
	return favs
}

// --- launch -----------------------------------------------------------------

// RerunRun — new run from a snapshot.
func (h *Handler) RerunRun(ctx context.Context, req oas.OptRerunRunReq, params oas.RerunRunParams) (*oas.Run, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	body := req.Or(oas.RerunRunReq{})

	keep, err := keepFrom(body.Keep)
	if err != nil {
		return nil, err
	}

	r, err := h.deps.Runs.RerunPack(ctx, a, t.ID, params.ID, keep, params.IdempotencyKey.Or(""))
	if err != nil {
		return nil, err
	}

	return h.runOf(ctx, &r, nil), nil
}

// --- reads ------------------------------------------------------------------

func runListQueryOf(p oas.ListRunsParams) (run.ListQuery, int, error) {
	offset, err := cursorOffset(p.Cursor)
	if err != nil {
		return run.ListQuery{}, 0, err
	}

	lim := paging.Of(p.Limit.Or(paging.Default), paging.Default)
	q := run.ListQuery{
		Search:        p.Search.Or(""),
		AuthorID:      p.Author.Or(""),
		Labels:        tagsFilterOf(p.Labels),
		StandKeptOnly: p.StandKept.Or(false),
		Sort:          string(p.Sort.Or(oas.ListRunsSortDefault)),
		Desc:          p.Order.Or(oas.OrderDesc) == oas.OrderDesc,
		Limit:         lim + 1,
		Offset:        offset,
		Measure:       p.Measure.Or(""),
	}
	for _, s := range p.Status {
		q.Statuses = append(q.Statuses, string(s))
	}
	for _, id := range p.ProviderProfile {
		q.Profiles = append(q.Profiles, id.String())
	}
	for _, tr := range p.Trigger {
		q.Triggers = append(q.Triggers, string(tr))
	}

	q.Test = p.Test.Or("")

	q.CreatedBefore = p.CreatedBefore.Or(time.Time{})
	if v, ok := p.PresetID.Get(); ok {
		q.PresetID = v.String()
	}

	if v, ok := p.MatrixRunID.Get(); ok {
		q.MatrixRunID = v.String()
	}

	if v, ok := p.StartedAfter.Get(); ok {
		q.StartedAfter = v
	}
	if v, ok := p.StartedBefore.Get(); ok {
		q.StartedBefore = v
	}
	if v, ok := p.FinishedAfter.Get(); ok {
		q.FinishedAfter = v
	}
	if v, ok := p.FinishedBefore.Get(); ok {
		q.FinishedBefore = v
	}
	if v, ok := p.DurationMin.Get(); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return q, 0, errs.Invalid("duration_min is not a duration").Because("duration_min_is_not_a_duration")
		}
		q.DurationMin = d
	}
	if v, ok := p.DurationMax.Get(); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return q, 0, errs.Invalid("duration_max is not a duration").Because("duration_max_is_not_a_duration")
		}
		q.DurationMax = d
	}
	if p.Favorites.Or(false) {
		q.FavoritesOf = "me"
	}
	return q, lim, nil
}

// ListRuns — filtered, sorted, paged.
func (h *Handler) ListRuns(ctx context.Context, params oas.ListRunsParams) (*oas.ListRunsOK, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	q, limit, err := runListQueryOf(params)
	if err != nil {
		return nil, err
	}
	list, err := h.deps.Runs.List(ctx, a, t.ID, q)
	if err != nil {
		return nil, err
	}
	list, meta := page(list, q.Offset, limit)
	favs := h.favoritesOf(ctx, a, t.ID)
	out := &oas.ListRunsOK{Data: make([]oas.Run, 0, len(list)), Meta: meta}

	var cards map[uuid.UUID]packpages.Card
	if locale, ok := params.Cards.Get(); ok {
		cards = h.deps.PackPages.ListCards(ctx, t.ID, list, string(locale))
	}

	for _, r := range list {
		f := favs[r.ID]
		item := h.runOf(ctx, &r, &f)

		if card, ok := cards[r.ID]; ok {
			wire := new(oas.PackRunCard)
			if err := packPageWire(wire, card); err != nil {
				return nil, err
			}

			item.Card = oas.NewOptPackRunCard(*wire)
		}

		out.Data = append(out.Data, *item)
	}
	return out, nil
}

// GetRunFacets — filter value counts.
func (h *Handler) GetRunFacets(ctx context.Context, params oas.GetRunFacetsParams) (*oas.GetRunFacetsOK, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	facets, err := h.deps.Runs.Facets(ctx, a, t.ID)
	if err != nil {
		return nil, err
	}
	out := &oas.GetRunFacetsOK{Data: make([]oas.Facet, 0, len(facets))}
	for _, f := range facets {
		item := oas.Facet{Field: f.Field, Values: make([]oas.FacetValuesItem, 0, len(f.Values))}
		for _, v := range f.Values {
			item.Values = append(item.Values, oas.FacetValuesItem{Value: v.Value, Count: v.Count})
		}
		out.Data = append(out.Data, item)
	}
	return out, nil
}

// GetRun — one run.
func (h *Handler) GetRun(ctx context.Context, params oas.GetRunParams) (*oas.Run, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	r, err := h.deps.Runs.Get(ctx, a, t.ID, params.ID)
	if err != nil {
		return nil, err
	}
	f := h.favoritesOf(ctx, a, t.ID)[r.ID]

	return h.runOf(ctx, &r, &f), nil
}

// PatchRun — notes, labels, rating.
func (h *Handler) PatchRun(ctx context.Context, req *oas.RunPatch, params oas.PatchRunParams) (*oas.Run, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	p := run.MetaPatch{}
	if v, ok := req.Notes.Get(); ok {
		p.Notes = &v
	}
	if v, ok := req.Labels.Get(); ok {
		p.Labels = v
	}
	if r, ok := req.Rating.Get(); ok {
		if v, ok := r.Tenant.Get(); ok {
			p.RatingTenant = &v
		}
		if v, ok := r.Global.Get(); ok {
			p.RatingGlobal = &v
		}
	}
	r, err := h.deps.Runs.Patch(ctx, a, t.ID, params.ID, p)
	if err != nil {
		return nil, err
	}

	return h.runOf(ctx, &r, nil), nil
}

// CancelRun — ask Graphene to stop.
func (h *Handler) CancelRun(ctx context.Context, params oas.CancelRunParams) (*oas.Run, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	r, err := h.deps.Runs.Cancel(ctx, a, t.ID, params.ID)
	if err != nil {
		return nil, err
	}

	return h.runOf(ctx, &r, nil), nil
}

// DeleteRun — soft delete + Graphene cascade.
func (h *Handler) DeleteRun(ctx context.Context, params oas.DeleteRunParams) error {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return err
	}
	return h.deps.Runs.Delete(ctx, a, t.ID, params.ID)
}

// ExtendRunKeep — keep the stand longer.
func (h *Handler) ExtendRunKeep(ctx context.Context, req *oas.ExtendRunKeepReq, params oas.ExtendRunKeepParams) (*oas.Run, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	d, err := time.ParseDuration(req.Duration)
	if err != nil || d <= 0 {
		return nil, errs.Invalid("duration is not a positive duration").Because("duration_is_not_a_positive_duration")
	}
	r, err := h.deps.Runs.KeepExtend(ctx, a, t.ID, params.ID, d)
	if err != nil {
		return nil, err
	}

	return h.runOf(ctx, &r, nil), nil
}

// ReleaseRunKeep — tear the stand down now.
func (h *Handler) ReleaseRunKeep(ctx context.Context, params oas.ReleaseRunKeepParams) (*oas.Run, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	r, err := h.deps.Runs.KeepRelease(ctx, a, t.ID, params.ID)
	if err != nil {
		return nil, err
	}

	return h.runOf(ctx, &r, nil), nil
}

// ListRunEvents — the timeline after an event id.
func (h *Handler) ListRunEvents(ctx context.Context, params oas.ListRunEventsParams) (*oas.ListRunEventsOK, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	after := int64(0)
	if v, ok := params.After.Get(); ok && v != "" {
		after, err = strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, errs.Invalid("after is not an event id").Because("after_is_not_an_event_id")
		}
	}
	limit := params.Limit.Or(200)
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	events, err := h.deps.Runs.Events(ctx, a, t.ID, params.ID, after, limit+1)
	if err != nil {
		return nil, err
	}
	meta := oas.PageMeta{HasMore: oas.NewOptBool(false)}
	if len(events) > limit {
		events = events[:limit]
		meta.HasMore = oas.NewOptBool(true)
		meta.NextCursor = oas.NewOptNilString(strconv.FormatInt(events[len(events)-1].ID, 10))
	}
	out := &oas.ListRunEventsOK{Data: make([]oas.RunEvent, 0, len(events)), Meta: meta}
	for _, e := range events {
		if item, ok := runEventOf(e); ok {
			out.Data = append(out.Data, item)
		}
	}
	return out, nil
}

// runEventOf is one timeline entry; false for a kind the contract does not
// name (stored before the vocabulary was fixed).
func runEventOf(e run.Event) (oas.RunEvent, bool) {
	kind, ok := run.EventKind(e.Kind)
	if !ok {
		return oas.RunEvent{}, false
	}
	item := oas.RunEvent{ID: strconv.FormatInt(e.ID, 10), At: e.At, Kind: oas.RunEventKind(kind), Title: e.Title}
	if e.Subject != "" {
		item.Subject = oas.NewOptString(e.Subject)
	}
	if e.Status != "" {
		item.Status = oas.NewOptString(e.Status)
	}
	if e.Error != "" {
		item.Error = oas.NewOptString(e.Error)
	}
	if e.Attempt > 0 {
		item.Attempt = oas.NewOptInt(e.Attempt)
	}
	if len(e.Payload) > 0 {
		p := oas.RunEventPayload{}
		for k, v := range e.Payload {
			if raw, err := json.Marshal(v); err == nil {
				p[k] = jx.Raw(raw)
			}
		}
		item.Payload = oas.NewOptRunEventPayload(p)
	}
	return item, true
}

// GetRunOverview — the projected state (persisted; live comes over WS).
func (h *Handler) GetRunOverview(ctx context.Context, params oas.GetRunOverviewParams) (*oas.RunOverview, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	r, err := h.deps.Runs.Get(ctx, a, t.ID, params.ID)
	if err != nil {
		return nil, err
	}

	return overviewOf(r, h.live(r.ID)), nil
}

// machineSpecs is what a machine of a run is: the vCPU, RAM and platform
// its agent measured (the launch's order until the result is in), its CPU
// model and the class calibration measured.
type machineSpecs struct {
	vcpu            int
	ramGB           float64
	platform, model string
	class           string
}

func (m machineSpecs) fill(item *oas.RunOverviewMachinesItem) {
	if m.vcpu > 0 {
		item.Vcpu.SetTo(m.vcpu)
		item.RAMGB.SetTo(m.ramGB)
	}

	if m.platform != "" {
		item.Platform.SetTo(m.platform)
	}

	if m.model != "" {
		item.CPUModel.SetTo(m.model)
	}

	if m.class != "" {
		item.HwClass.SetTo(m.class)
	}
}

// machineHardware is every machine's specs by name: what the launch ordered,
// then what the result measured over it. A brought machine without facts
// has none. A result that does not decode leaves the order.
func machineHardware(source *run.Run) map[string]machineSpecs {
	out := map[string]machineSpecs{}

	if source.Snapshot.Pack != nil {
		for i := range source.Snapshot.Pack.Machines {
			machine := &source.Snapshot.Pack.Machines[i]
			out[machine.Name] = machineSpecs{
				vcpu: machine.CPU, ramGB: float64(machine.MemoryGB), platform: machine.InstanceType,
			}
		}
	}

	var result spec.PackResult
	if len(source.Result) == 0 || json.Unmarshal(source.Result, &result) != nil {
		return out
	}

	for _, report := range result.Machines {
		specs := out[report.Name]
		if report.VCPU > 0 {
			specs.vcpu, specs.ramGB = report.VCPU, report.RAMGB
		}

		if report.Platform != "" {
			specs.platform = report.Platform
		}

		if report.Facts != nil {
			specs.model = report.Facts.Model
		}

		if report.Calib != nil {
			specs.class = report.Calib.EffectiveClass
		}

		out[report.Name] = specs
	}

	return out
}

func overviewMachine(name, role string, state run.MachineState) oas.RunOverviewMachinesItem {
	item := oas.RunOverviewMachinesItem{
		Name: name, Role: role, Status: oas.RunOverviewMachinesItemStatus(orDefault(state.Status, "pending")),
		Presence:        oas.RunOverviewMachinesItemPresence(orDefault(state.Presence, "offline")),
		LastHeartbeatAt: optTime(state.LastHeartbeatAt),
	}

	if state.AgentID != "" {
		item.AgentID.SetTo(state.AgentID)
	}

	if state.PrivateIP != "" {
		item.Address.SetTo(state.PrivateIP)
	}

	if state.PublicIP != "" {
		item.PublicIP.SetTo(state.PublicIP)
	}

	if state.ProviderResourceID != "" {
		item.ProviderResourceID.SetTo(state.ProviderResourceID)
	}

	return item
}

// Package topology comes from projected machine and container events, not the legacy run spec.
func addPackTopology(out *oas.RunOverview, source *run.Run) {
	hardware := machineHardware(source)
	machines := source.State.Machines

	for _, name := range slices.Sorted(maps.Keys(machines)) {
		state := machines[name]
		if source.Status.Terminal() && !source.StandKept && state.Presence == "online" {
			// A ready event is historical once the run stops observing an unkept stand.
			state.Presence = "stale"
		}

		item := overviewMachine(name, state.Role, state)
		hardware[name].fill(&item)
		out.Machines = append(out.Machines, item)
	}

	containers := source.State.Containers
	for _, name := range slices.Sorted(maps.Keys(containers)) {
		state := containers[name]
		item := oas.RunOverviewComponentsItem{
			ID: strings.TrimPrefix(name, spec.ContainerName(source.GrapheneID(), "")), Role: state.Role,
			Machine: state.Machine, Status: oas.RunOverviewComponentsItemStatus(orDefault(state.Status, "pending")),
		}
		describeComponent(&item, source, name)
		out.Components = append(out.Components, item)
	}
}

// describeComponent adds what the plan knows of a container: its image and
// ports. A kept stand's containers carry the name of the run that made them,
// so the service is found by the end of the name.
func describeComponent(item *oas.RunOverviewComponentsItem, source *run.Run, container string) {
	if source.Snapshot.Pack == nil || source.Snapshot.Pack.Topology == nil {
		return
	}

	components := source.Snapshot.Pack.Topology.Components

	index := slices.IndexFunc(components, func(plan bind.ComponentPlan) bool {
		return slices.Contains(plan.Machines, item.Machine) && strings.HasSuffix(container, "-"+item.Machine+"-"+plan.Key)
	})
	if index < 0 {
		return
	}

	component := components[index]
	item.ID = item.Machine + "-" + component.Key
	item.Image, item.Scrape = optString(component.Image), optString(component.Scrape)

	address := optString(source.State.Machines[item.Machine].PrivateIP)
	for _, port := range component.Ports {
		item.Endpoints = append(item.Endpoints,
			oas.RunOverviewComponentsItemEndpointsItem{Address: address, Port: oas.NewOptInt(port)})
	}
}

func overviewOf(r run.Run, live bool) *oas.RunOverview {
	st := r.State
	source := oas.RunOverviewSourcePersisted
	switch {
	case len(st.Phases) == 0:
		source = oas.RunOverviewSourceSynthetic
	case live && !r.Status.Terminal():
		source = oas.RunOverviewSourceLive
	}
	out := &oas.RunOverview{
		RunID:           r.ID,
		Status:          oas.RunStatus(r.Status),
		Phase:           oas.RunPhase(r.Phase),
		ProgressPct:     oas.NewOptFloat64(math.Round(r.ProgressPct(time.Now()))),
		Source:          source,
		ObservedAt:      st.ObservedAt,
		DegradedReasons: st.Degraded,
		Phases:          []oas.RunOverviewPhasesItem{},
		Components:      []oas.RunOverviewComponentsItem{},
		Machines:        []oas.RunOverviewMachinesItem{},
	}
	if out.DegradedReasons == nil {
		out.DegradedReasons = []string{}
	}
	if out.ObservedAt.IsZero() {
		out.ObservedAt = r.UpdatedAt
	}
	for _, p := range st.SortedPhases() {
		item := oas.RunOverviewPhasesItem{ID: oas.RunPhase(p.ID), Title: string(p.ID), Status: oas.RunOverviewPhasesItemStatus(p.Status), StartedAt: optTime(p.StartedAt), FinishedAt: optTime(p.FinishedAt), Steps: []oas.RunOverviewPhasesItemStepsItem{}}
		for _, s := range p.Steps {
			step := oas.RunOverviewPhasesItemStepsItem{ID: s.ID, Title: s.Title, Status: s.Status, StartedAt: optTime(s.StartedAt), FinishedAt: optTime(s.FinishedAt)}
			if s.Role != "" {
				step.Role = oas.NewOptString(s.Role)
			}
			if s.Machine != "" {
				step.Machine = oas.NewOptString(s.Machine)
			}
			if s.Attempt > 0 {
				step.Attempt = oas.NewOptInt(s.Attempt)
			}
			if s.Error != "" {
				step.Error = oas.NewOptString(s.Error)
			}
			item.Steps = append(item.Steps, step)
		}
		out.Phases = append(out.Phases, item)
	}

	if r.Snapshot.Pack != nil {
		addPackTopology(out, &r)
	}

	if st.Pending != nil {
		pa := oas.RunOverviewPendingActivity{Activity: oas.NewOptString(st.Pending.Activity), Attempt: oas.NewOptInt(st.Pending.Attempt), Since: oas.NewOptDateTime(st.Pending.Since)}
		if st.Pending.LastFailure != "" {
			pa.LastFailure = oas.NewOptString(st.Pending.LastFailure)
		}
		out.PendingActivity = oas.NewOptRunOverviewPendingActivity(pa)
	}
	if st.Connectivity != nil {
		out.Connectivity = oas.NewOptRunConnectivity(connectivityOf(*st.Connectivity))
	}
	return out
}

// connectivityOf is the connectivity check: failed paths first, critical
// ones before them, snapshots by artifact id.
func connectivityOf(c run.ConnectivityState) oas.RunConnectivity {
	out := oas.RunConnectivity{Total: c.Total, Failed: c.Failed, Critical: c.Critical, Pairs: make([]oas.ConnectivityPair, 0, len(c.Pairs)), Snapshots: make([]oas.RunConnectivitySnapshotsItem, 0, len(c.Snapshots))}
	if !c.CheckedAt.IsZero() {
		out.CheckedAt = oas.NewOptDateTime(c.CheckedAt)
	}
	pairs := slices.Clone(c.Pairs)
	rank := func(p run.ConnectivityPair) int {
		switch {
		case !p.OK() && p.Critical:
			return 0
		case !p.OK():
			return 1
		}
		return 2
	}
	slices.SortStableFunc(pairs, func(a, b run.ConnectivityPair) int { return rank(a) - rank(b) })
	for _, p := range pairs {
		item := oas.ConnectivityPair{From: p.From, To: p.To, Port: p.Port, Critical: p.Critical, Outcome: oas.ConnectivityOutcome(p.Outcome), LatencyMs: oas.NewOptFloat64(p.LatencyMs)}
		if p.Address != "" {
			item.Address = oas.NewOptString(p.Address)
		}
		if p.Container != "" {
			item.Container = oas.NewOptString(p.Container)
		}
		if p.Attempts > 0 {
			item.Attempts = oas.NewOptInt(p.Attempts)
		}
		if p.Error != "" {
			item.Error = oas.NewOptString(p.Error)
		}
		out.Pairs = append(out.Pairs, item)
	}
	for _, s := range c.Snapshots {
		out.Snapshots = append(out.Snapshots, oas.RunConnectivitySnapshotsItem{Machine: s.Machine, ArtifactID: run.Artifact{Ref: s.Artifact}.ID()})
	}
	return out
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// GetRunTree — raw Graphene resources under the run.
func (h *Handler) GetRunTree(ctx context.Context, params oas.GetRunTreeParams) (*oas.ResourceTree, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	node, err := h.deps.Runs.Tree(ctx, a, t.ID, params.ID)
	if err != nil {
		return nil, err
	}
	out := treeOf(node)
	return &out, nil
}

func treeOf(n run.TreeNode) oas.ResourceTree {
	out := oas.ResourceTree{Ref: n.Ref, Kind: n.Kind, KeepUntil: optTime(n.KeepUntil), Children: []oas.ResourceTree{}}
	if n.Phase != "" {
		out.Phase = oas.NewOptString(n.Phase)
	}
	if len(n.Labels) > 0 {
		out.Labels = oas.NewOptResourceTreeLabels(oas.ResourceTreeLabels(n.Labels))
	}
	for _, f := range n.Flows {
		edge := oas.ResourceTreeFlowsItem{To: f.To}
		if f.Protocol != "" {
			edge.Protocol = oas.NewOptString(f.Protocol)
		}
		if f.Port > 0 {
			edge.Port = oas.NewOptInt(f.Port)
		}
		if f.Label != "" {
			edge.Label = oas.NewOptString(f.Label)
		}
		if f.Virtual {
			edge.Virtual = oas.NewOptBool(true)
		}
		out.Flows = append(out.Flows, edge)
	}
	for _, c := range n.Children {
		out.Children = append(out.Children, treeOf(c))
	}
	return out
}

// ListRunArtifacts — downloadable outputs.
func (h *Handler) ListRunArtifacts(ctx context.Context, params oas.ListRunArtifactsParams) (*oas.ListRunArtifactsOK, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	arts, err := h.deps.Runs.Artifacts(ctx, a, t.ID, params.ID)
	if err != nil {
		return nil, err
	}
	out := &oas.ListRunArtifactsOK{Data: make([]oas.Artifact, 0, len(arts))}
	for _, x := range arts {
		item := oas.Artifact{ID: x.ID(), Name: x.Name, Kind: artifactKindOf(x.Kind), SizeBytes: int(x.SizeBytes)}
		if x.ContentType != "" {
			item.ContentType = oas.NewOptString(x.ContentType)
		}
		if x.Digest != "" {
			item.Digest = oas.NewOptString(x.Digest)
		}
		if x.CreatedAt != nil {
			item.CreatedAt = oas.NewOptDateTime(*x.CreatedAt)
		}
		out.Data = append(out.Data, item)
	}
	return out, nil
}

func artifactKindOf(kind string) oas.ArtifactKind {
	switch k := oas.ArtifactKind(kind); k {
	case oas.ArtifactKindStroppyRaw, oas.ArtifactKindReport, oas.ArtifactKindConfig, oas.ArtifactKindLogBundle, oas.ArtifactKindOther:
		return k
	default:
		return oas.ArtifactKindOther
	}
}

// DownloadRunArtifact — stream one artifact.
func (h *Handler) DownloadRunArtifact(ctx context.Context, params oas.DownloadRunArtifactParams) (oas.DownloadRunArtifactOK, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return oas.DownloadRunArtifactOK{}, err
	}
	_, rc, err := h.deps.Runs.Download(ctx, a, t.ID, params.ID, params.ArtifactId)
	if err != nil {
		return oas.DownloadRunArtifactOK{}, err
	}
	return oas.DownloadRunArtifactOK{Data: rc}, nil
}

// ExportRun — the run as a document.
func (h *Handler) ExportRun(ctx context.Context, params oas.ExportRunParams) (oas.ExportRunRes, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	r, err := h.deps.Runs.Get(ctx, a, t.ID, params.ID)
	if err != nil {
		return nil, err
	}
	switch params.Format {
	case oas.ExportFormatJSON:
		raw, err := json.Marshal(h.runOf(ctx, &r, nil))
		if err != nil {
			return nil, err
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		out := oas.ExportRunOKApplicationJSON{}
		for k, v := range m {
			out[k] = jx.Raw(v)
		}
		return &out, nil
	case oas.ExportFormatMd:
		return &oas.ExportRunOKTextMarkdown{Data: runMarkdown(r)}, nil
	case oas.ExportFormatCsv:
		return &oas.ExportRunOKTextCsv{Data: runCSV(r)}, nil
	case oas.ExportFormatPdf:
		return nil, errs.Invalid("pdf export is not available yet").Because("pdf_export_is_not_available_yet")
	default:
		return nil, errs.Invalid("format "+string(params.Format)+" is not available yet").Because("export_format_unavailable", "format", string(params.Format))
	}
}

func runMarkdown(r run.Run) io.Reader {
	b := &bytesBuilder{}
	b.printf("# %s\n\n", r.Label())
	b.printf("- status: %s (%s)\n", r.Status, r.Phase)

	if r.Snapshot.Pack != nil && r.Snapshot.Pack.Test != "" {
		b.printf("- test: %s\n", r.Snapshot.Pack.Test)
	}

	if r.Summary.ProviderKind != "" {
		b.printf("- provider: %s\n", r.Summary.ProviderKind)
	}

	if measures := sortedMeasures(r.Summary.PackageMeasures); len(measures) > 0 {
		b.printf("\n## Measures\n\n| measure | value | unit |\n|---|---|---|\n")

		for _, m := range measures {
			b.printf("| %s | %g | %s |\n", m.key, m.Value, m.Unit)
		}
	}
	if r.Notes != "" {
		b.printf("\n## Notes\n\n%s\n", r.Notes)
	}
	return b
}

func runCSV(r run.Run) io.Reader {
	b := &bytesBuilder{}
	b.printf("measure,value,unit\n")

	for _, m := range sortedMeasures(r.Summary.PackageMeasures) {
		b.printf("%s,%g,%s\n", m.key, m.Value, m.Unit)
	}
	return b
}

type keyedMeasure struct {
	key string
	run.PackMeasureResult
}

// sortedMeasures are a run's recorded measures by key: an export reads the
// same every time.
func sortedMeasures(measures map[string]run.PackMeasureResult) []keyedMeasure {
	out := make([]keyedMeasure, 0, len(measures))
	for key, m := range measures {
		out = append(out, keyedMeasure{key: key, PackMeasureResult: m})
	}

	slices.SortFunc(out, func(a, b keyedMeasure) int { return strings.Compare(a.key, b.key) })

	return out
}

// --- favorites --------------------------------------------------------------

// AddFavorite — mark.
func (h *Handler) AddFavorite(ctx context.Context, params oas.AddFavoriteParams) error {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return err
	}
	return h.deps.Runs.SetFavorite(ctx, a, t.ID, string(params.Kind), params.ID, true)
}

// RemoveFavorite — unmark.
func (h *Handler) RemoveFavorite(ctx context.Context, params oas.RemoveFavoriteParams) error {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return err
	}
	return h.deps.Runs.SetFavorite(ctx, a, t.ID, string(params.Kind), params.ID, false)
}

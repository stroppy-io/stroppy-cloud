package api

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-faster/jx"
	"github.com/google/uuid"
	"github.com/prometheus/common/model"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packpages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/share"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// sharesOf lists the active shares of a target (run.shares).
func (h *Handler) sharesOf(kind share.Kind, id uuid.UUID) []oas.Ref {
	out := []oas.Ref{}
	if h.deps.Shares == nil {
		return out
	}
	for _, r := range h.deps.Shares.OfTarget(context.Background(), kind, id) {
		out = append(out, oas.Ref{ID: r.ID, Name: oas.NewOptString(r.Name)})
	}
	return out
}

func (h *Handler) shareOf(s share.Share) *oas.Share {
	u, _ := url.Parse(h.deps.Shares.URL(s)) //nolint:errcheck // built from config + token
	out := &oas.Share{
		ID: s.ID, Token: s.Token, Scope: oas.ShareScope(s.Scope), Active: s.Active(), ExpiresAt: optTime(s.ExpiresAt), RevokedAt: optTime(s.RevokedAt),
		CapturedAt: oas.NewOptDateTime(s.CapturedAt), ViewCount: oas.NewOptInt(s.ViewCount), CreatedAt: s.CreatedAt,
		Target: oas.ShareTarget{Kind: oas.ShareTargetKind(s.Kind), RunIds: s.RunIDs},
	}
	if u != nil {
		out.URL = *u
	}
	if out.Target.RunIds == nil {
		out.Target.RunIds = []uuid.UUID{}
	}
	if s.TargetID != nil {
		out.Target.ID = *s.TargetID
	}
	if s.TargetName != "" {
		out.Target.Name = oas.NewOptString(s.TargetName)
	}
	if s.Title != "" {
		out.Title = oas.NewOptString(s.Title)
	}
	if s.CreatedBy != nil {
		out.CreatedBy = oas.NewOptUserRef(oas.UserRef{ID: s.CreatedBy.String()})
	}
	return out
}

// shareLifetime accepts both Go durations and Grafana-style durations (including days).
func shareLifetime(raw string) (time.Duration, error) {
	if raw == "" {
		return 0, nil
	}

	duration, err := time.ParseDuration(raw)
	if err != nil {
		parsed, parseErr := model.ParseDuration(raw)
		duration, err = time.Duration(parsed), parseErr
	}

	if err != nil || duration < 0 {
		return 0, errs.Invalid("ttl is not a nonnegative duration").Because("ttl_is_not_a_positive_duration")
	}

	return duration, nil
}

func shareCreateFrom(req *oas.ShareCreate) (share.Create, error) {
	in := share.Create{Title: req.Title.Or(""), Scope: share.Scope(req.Scope.Or(oas.ShareScopeOverview))}

	duration, err := shareLifetime(req.TTL.Or(""))
	if err != nil {
		return in, err
	}

	if duration > 0 {
		in.TTL = &duration
	}

	return in, nil
}

// ShareRun — publish a run.
func (h *Handler) ShareRun(ctx context.Context, req *oas.ShareCreate, params oas.ShareRunParams) (*oas.Share, error) {
	return h.shareTarget(ctx, req, params.Slug, params.ID, share.KindRun)
}

// ShareMatrixRun — publish a frozen matrix launch.
func (h *Handler) ShareMatrixRun(
	ctx context.Context, req *oas.ShareCreate, params oas.ShareMatrixRunParams,
) (*oas.Share, error) {
	return h.shareTarget(ctx, req, params.Slug, params.ID, share.KindMatrixRun)
}

func (h *Handler) shareTarget(
	ctx context.Context, req *oas.ShareCreate, slug string, targetID uuid.UUID, kind share.Kind,
) (*oas.Share, error) {
	actor, tenant, err := h.tenantOf(ctx, slug)
	if err != nil {
		return nil, err
	}

	in, err := shareCreateFrom(req)
	if err != nil {
		return nil, err
	}

	in.Kind, in.TargetID = kind, &targetID

	published, err := h.deps.Shares.Create(ctx, actor, tenant.ID, in)
	if err != nil {
		return nil, err
	}

	return h.shareOf(published), nil
}

// ShareComparison — publish a comparison.
func (h *Handler) ShareComparison(ctx context.Context, req *oas.ShareComparisonReq, params oas.ShareComparisonParams) (*oas.Share, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	in, err := shareCreateFrom(&oas.ShareCreate{TTL: req.TTL, Scope: req.Scope, Title: req.Title})
	if err != nil {
		return nil, err
	}
	cr := compareRequestOf(req.RunIds, req.BaselineRunID, req.MetricKeys, req.DeadbandPct)
	in.Kind, in.Comparison = share.KindComparison, &cr
	s, err := h.deps.Shares.Create(ctx, a, t.ID, in)
	if err != nil {
		return nil, err
	}
	return h.shareOf(s), nil
}

// ListShares — of the tenant.
func (h *Handler) ListShares(ctx context.Context, params oas.ListSharesParams) (*oas.ListSharesOK, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	offset, err := cursorOffset(params.Cursor)
	if err != nil {
		return nil, err
	}
	limit := params.Limit.Or(50)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := share.ListQuery{Sort: string(params.Sort.Or(oas.ListSharesSortCreatedAt)), Desc: params.Order.Or(oas.OrderDesc) == oas.OrderDesc, Limit: limit + 1, Offset: offset}
	if v, ok := params.TargetKind.Get(); ok {
		q.Kind = string(v)
	}
	if v, ok := params.TargetID.Get(); ok {
		q.TargetID = v.String()
	}
	if v, ok := params.Active.Get(); ok {
		q.Active = &v
	}
	list, err := h.deps.Shares.List(ctx, a, t.ID, q)
	if err != nil {
		return nil, err
	}
	list, meta := page(list, offset, limit)
	out := &oas.ListSharesOK{Data: make([]oas.Share, 0, len(list)), Meta: meta}
	for _, s := range list {
		out.Data = append(out.Data, *h.shareOf(s))
	}
	return out, nil
}

// GetShare — one.
func (h *Handler) GetShare(ctx context.Context, params oas.GetShareParams) (*oas.Share, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	s, err := h.deps.Shares.Get(ctx, a, t.ID, params.ID)
	if err != nil {
		return nil, err
	}
	return h.shareOf(s), nil
}

// PatchShare — ttl / scope.
func (h *Handler) PatchShare(ctx context.Context, req *oas.PatchShareReq, params oas.PatchShareParams) (*oas.Share, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	p := share.Patch{}

	if value, ok := req.TTL.Get(); ok {
		duration, err := shareLifetime(value)
		if err != nil {
			return nil, err
		}

		if duration == 0 {
			p.ClearTTL = true
		} else {
			p.TTL = &duration
		}
	}
	if v, ok := req.Scope.Get(); ok {
		sc := share.Scope(v)
		p.Scope = &sc
	}
	if v, ok := req.Title.Get(); ok {
		v = strings.TrimSpace(v)
		p.Title = &v
	}
	s, err := h.deps.Shares.Update(ctx, a, t.ID, params.ID, p)
	if err != nil {
		return nil, err
	}
	return h.shareOf(s), nil
}

// RebuildShare — re-capture the snapshot.
func (h *Handler) RebuildShare(ctx context.Context, params oas.RebuildShareParams) (*oas.Share, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	s, err := h.deps.Shares.Rebuild(ctx, a, t.ID, params.ID)
	if err != nil {
		return nil, err
	}
	return h.shareOf(s), nil
}

// RevokeShare — the link stops working.
func (h *Handler) RevokeShare(ctx context.Context, params oas.RevokeShareParams) error {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return err
	}
	return h.deps.Shares.Revoke(ctx, a, t.ID, params.ID)
}

// --- public -----------------------------------------------------------------

// sharedRunOf is one run of a snapshot. A package run has no database and
// no workload of the old path: their fields stay absent, an empty value
// would be refused by the contract.
func sharedRunOf(source *share.SharedRun) (oas.SharedRun, error) {
	out := oas.SharedRun{
		Name: source.Name, Status: oas.RunStatus(source.Status), Summary: summaryOf(source.Summary),
		Result: resultOf(source.Result), Timeline: make([]oas.RunEvent, 0, len(source.Timeline)),
		Machines: make([]oas.RunMachine, 0, len(source.Machines)), WorkloadSegments: []oas.SharedRunWorkloadSegmentsItem{},
		Database: oas.NewOptSharedRunDatabase(sharedDatabaseOf(source.Database)),
		Workload: oas.NewOptSharedRunWorkload(sharedWorkloadOf(source.Workload)),
	}

	if source.StartedAt != nil {
		out.StartedAt = oas.NewOptDateTime(*source.StartedAt)
	}

	if source.FinishedAt != nil {
		out.FinishedAt = oas.NewOptDateTime(*source.FinishedAt)
	}

	if source.Duration != nil {
		out.Duration = oas.NewOptString(time.Duration(*source.Duration * float64(time.Second)).Round(time.Second).String())
	}

	for i := range source.Timeline {
		if item, ok := runEventOf(source.Timeline[i]); ok {
			out.Timeline = append(out.Timeline, item)
		}
	}

	for i := range source.Machines {
		out.Machines = append(out.Machines, machineOf(source.Machines[i]))
	}

	if tuning, ok := tuningOf(source.Tuning); ok {
		out.Tuning = oas.NewOptRunTuning(tuning)
	}

	out.WorkloadSegments = sharedSegmentsOf(source.Segments)

	if len(source.Configs) > 0 {
		out.Configs = oas.NewOptSharedRunConfigs(sharedConfigsOf(source.Configs))
	}

	if source.Pack != nil {
		pack, err := packOf(source.Pack)
		if err != nil {
			return oas.SharedRun{}, err
		}

		out.Pack = oas.NewOptSharedRunPack(pack)
	}

	return out, nil
}

// sharedDatabaseOf carries the database part without its external DSNs.
func sharedDatabaseOf(database share.SharedDatabase) oas.SharedRunDatabase {
	out := oas.SharedRunDatabase{}
	if database.Kind != "" {
		out.Kind = oas.NewOptDatabaseKind(oas.DatabaseKind(database.Kind))
	}

	if database.Version != "" {
		out.Version = oas.NewOptString(database.Version)
	}

	if database.Image != "" {
		out.Image = oas.NewOptString(database.Image)
	}

	if len(database.Params) > 0 {
		out.Params = oas.NewOptSchemaValue(schemaValueOf(database.Params))
	}

	return out
}

// sharedWorkloadOf carries the workload part.
func sharedWorkloadOf(workload share.SharedWorkload) oas.SharedRunWorkload {
	out := oas.SharedRunWorkload{Segments: segmentsTo(workload.Segments)}
	if workload.StroppyVersion != "" {
		out.StroppyVersion = oas.NewOptString(workload.StroppyVersion)
	}

	if workload.Protocol != "" {
		out.Protocol = oas.NewOptProtocol(oas.Protocol(workload.Protocol))
	}

	return out
}

// sharedSegmentsOf are the segments of the workload with their windows.
func sharedSegmentsOf(segments []run.SegmentState) []oas.SharedRunWorkloadSegmentsItem {
	out := make([]oas.SharedRunWorkloadSegmentsItem, 0, len(segments))

	for i := range segments {
		segment := &segments[i]

		item := oas.SharedRunWorkloadSegmentsItem{Name: oas.NewOptString(segment.Name)}
		if segment.StartedAt != nil {
			item.StartedAt = oas.NewOptDateTime(*segment.StartedAt)
		}

		if segment.FinishedAt != nil {
			item.FinishedAt = oas.NewOptDateTime(*segment.FinishedAt)
		}

		out = append(out, item)
	}

	return out
}

// sharedConfigsOf are the rendered configs by role and file.
func sharedConfigsOf(configs map[string]map[string]string) oas.SharedRunConfigs {
	out := oas.SharedRunConfigs{}
	for role, byID := range configs {
		out[role] = oas.SharedRunConfigsItem(byID)
	}

	return out
}

// packOf carries a package run's publication into the contract.
func packOf(report *packpages.Report) (oas.SharedRunPack, error) {
	out := oas.SharedRunPack{
		Test:     report.Test,
		Inputs:   oas.SharedRunPackInputs(report.Inputs),
		Measures: packPublicationMeasures(report.Measures),
		Machines: packPublicationMachines(report.Machines),
	}

	if report.ClosureSHA256 != "" {
		out.ClosureSHA256 = oas.NewOptString(report.ClosureSHA256)
	}

	if err := packPageWire(&out.Timeline, report.Timeline); err != nil {
		return oas.SharedRunPack{}, err
	}

	if report.Page != nil {
		var page oas.PackRenderedPage
		if err := packPageWire(&page, report.Page); err != nil {
			return oas.SharedRunPack{}, err
		}

		out.Page = oas.NewOptPackRenderedPage(page)
	}

	if len(report.Texts) > 0 {
		texts := oas.SharedRunPackTexts{}
		for lang, words := range report.Texts {
			texts[lang] = words
		}

		out.Texts = oas.NewOptSharedRunPackTexts(texts)
	}

	return out, nil
}

// packMeasuresOf carries each measure's unit and better direction.
func packPublicationMeasures(measures map[string]packpages.Measure) oas.SharedRunPackMeasures {
	out := oas.SharedRunPackMeasures{}

	for key, measure := range measures {
		item := oas.SharedRunPackMeasuresItem{}
		if measure.Unit != "" {
			item.Unit = oas.NewOptString(measure.Unit)
		}

		if measure.Better != "" {
			item.Better = oas.NewOptSharedRunPackMeasuresItemBetter(oas.SharedRunPackMeasuresItemBetter(measure.Better))
		}

		out[key] = item
	}

	return out
}

// packMachinesOf names each machine of the stand; a machine of a stand the
// tenant brought has no size of its own here.
func packPublicationMachines(plan []packpages.Machine) []oas.SharedRunPackMachinesItem {
	out := make([]oas.SharedRunPackMachinesItem, 0, len(plan))
	for _, machine := range plan {
		item := oas.SharedRunPackMachinesItem{Name: machine.Name, Role: machine.Role}
		if machine.CPU > 0 {
			item.CPU = oas.NewOptInt(machine.CPU)
		}

		if machine.MemoryGB > 0 {
			item.MemoryGB = oas.NewOptInt(machine.MemoryGB)
		}

		if machine.InstanceType != "" {
			item.InstanceType = oas.NewOptString(machine.InstanceType)
		}

		out = append(out, item)
	}

	return out
}

func (h *Handler) snapshotOf(source *share.Share) (oas.ShareSnapshot, error) {
	snap := source.Snapshot
	out := oas.ShareSnapshot{Kind: oas.ShareTargetKind(snap.Kind), Scope: oas.ShareScope(snap.Scope), CapturedAt: snap.CapturedAt}
	if snap.Title != "" {
		out.Title = oas.NewOptString(snap.Title)
	}
	if snap.TenantName != "" {
		out.TenantName = oas.NewOptString(snap.TenantName)
	}
	if snap.Run != nil {
		shared, err := sharedRunOf(snap.Run)
		if err != nil {
			return out, err
		}

		out.Run = oas.NewOptSharedRun(shared)
	}

	if snap.MatrixRun != nil {
		var matrix oas.SharedMatrixRun
		if err := packPageWire(&matrix, snap.MatrixRun); err != nil {
			return out, err
		}

		out.MatrixRun.SetTo(matrix)
	}

	if snap.Comparison != nil {
		out.Comparison = oas.NewOptComparison(comparisonOf(snap.Comparison.Comparison))
	}

	return out, nil
}

// GetPublicShare — the lab report behind a token.
func (h *Handler) GetPublicShare(ctx context.Context, params oas.GetPublicShareParams) (*oas.ShareSnapshotHeaders, error) {
	s, err := h.deps.Shares.Public(ctx, params.Token)
	if err != nil {
		return nil, err
	}

	snapshot, err := h.snapshotOf(&s)
	if err != nil {
		return nil, err
	}

	return &oas.ShareSnapshotHeaders{XRobotsTag: oas.NewOptString("noindex"), Response: snapshot}, nil
}

// GetPublicShareMetrics exposes catalog series within the published run window.
func (h *Handler) GetPublicShareMetrics(ctx context.Context, params oas.GetPublicShareMetricsParams) (*oas.RunMetrics, error) {
	series, perKey, window, err := h.deps.Observe.SharedMetrics(ctx, h.deps.Shares, params.Token, params.Start.Or(time.Time{}), params.End.Or(time.Time{}))
	if err != nil {
		return nil, err
	}
	out := &oas.RunMetrics{Window: oas.RunMetricsWindow{Start: window.Start, End: window.End}, Series: seriesOf(series), Errors: []oas.RunMetricsErrorsItem{}}
	for _, err := range perKey {
		out.Errors = append(out.Errors, oas.RunMetricsErrorsItem{Error: oas.NewOptString(err.Error())})
	}
	return out, nil
}

// ExportPublicShare — the report as a document.
func (h *Handler) ExportPublicShare(ctx context.Context, params oas.ExportPublicShareParams) (oas.ExportPublicShareRes, error) {
	s, err := h.deps.Shares.Public(ctx, params.Token)
	if err != nil {
		return nil, err
	}

	snapshot, err := h.snapshotOf(&s)
	if err != nil {
		return nil, err
	}

	switch params.Format {
	case oas.ExportFormatJSON:
		raw, err := json.Marshal(snapshot)
		if err != nil {
			return nil, err
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		out := oas.ExportPublicShareOKApplicationJSON{}
		for k, v := range m {
			out[k] = jx.Raw(v)
		}
		return &out, nil
	case oas.ExportFormatMd:
		b := &bytesBuilder{}
		b.printf("# %s\n\n", s.Title)
		if s.Snapshot.Run != nil {
			r := s.Snapshot.Run
			if r.Pack != nil {
				b.printf("- status: %s\n- test: %s\n", r.Status, r.Pack.Test)

				for _, key := range slices.Sorted(maps.Keys(r.Pack.Inputs)) {
					b.printf("- %s: %s\n", key, r.Pack.Inputs[key])
				}
			} else {
				b.printf("- status: %s\n- database: %s %s\n- workload: %s (%s)\n- topology: %s\n",
					r.Status, r.Database.Kind, r.Database.Version, r.Summary.WorkloadName, r.Workload.Protocol, r.Summary.Topology)
			}
			if len(r.Summary.Headline) > 0 {
				b.printf("\n| metric | value |\n|---|---|\n")
				for k, v := range r.Summary.Headline {
					b.printf("| %s | %g |\n", k, v)
				}
			}
		}

		if matrix := s.Snapshot.MatrixRun; matrix != nil {
			matrixShareMarkdown(b, matrix)
		}

		return &oas.ExportPublicShareOKTextMarkdown{Data: b}, nil
	case oas.ExportFormatCsv:
		b := &bytesBuilder{}
		b.printf("metric,value\n")
		if s.Snapshot.Run != nil {
			for k, v := range s.Snapshot.Run.Summary.Headline {
				b.printf("%s,%g\n", k, v)
			}
		}
		return &oas.ExportPublicShareOKTextCsv{Data: b}, nil
	case oas.ExportFormatPdf:
		return nil, errs.Invalid("pdf export is not available yet").Because("pdf_export_is_not_available_yet")
	default:
		return nil, errs.Invalid("format "+string(params.Format)+" is not available yet").Because("export_format_unavailable", "format", string(params.Format))
	}
}

// matrixShareMarkdown writes only the fields that were published.
func matrixShareMarkdown(out *bytesBuilder, matrix *share.SharedMatrixRun) {
	for i := range matrix.Cells {
		cell := &matrix.Cells[i]

		status := string(cell.Status)
		if cell.Refusal != "" {
			status = cell.Refusal
		}

		out.printf("%d. %s — %s — %s\n", cell.Index+1, strings.ReplaceAll(cell.Name, "\n", " "), cell.Test, status)

		for _, measure := range cell.Measures {
			out.printf("   - %s: %g %s\n", measure.Key, measure.Value, measure.Unit)
		}
	}
}

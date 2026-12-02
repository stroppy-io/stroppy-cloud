package api

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The package registry door: tenant scope (the shared area plus the
// tenant's own) and the admin door (the shared area). Handlers translate
// wire types to the packages service and back.

// ListPacks — what the tenant sees.
func (h *Handler) ListPacks(ctx context.Context, params oas.ListPacksParams) (*oas.ListPacksOK, error) {
	_, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	list, err := h.deps.Packages.List(ctx, &t.ID)
	if err != nil {
		return nil, err
	}
	return &oas.ListPacksOK{Data: packPackagesOf(list)}, nil
}

// GetPack — one package.
func (h *Handler) GetPack(ctx context.Context, params oas.GetPackParams) (*oas.PackPackage, error) {
	_, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	p, err := h.deps.Packages.Get(ctx, &t.ID, params.Owner, params.Name)
	if err != nil {
		return nil, err
	}
	out := packPackageOf(p)
	return &out, nil
}

// GetPackRelease — one version.
func (h *Handler) GetPackRelease(ctx context.Context, params oas.GetPackReleaseParams) (*oas.PackRelease, error) {
	_, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	r, err := h.deps.Packages.ReleaseOf(ctx, &t.ID, params.Owner, params.Name, params.Version)
	if err != nil {
		return nil, err
	}
	out := packReleaseOf(r)
	return &out, nil
}

// PublishPack — into the tenant's area.
func (h *Handler) PublishPack(ctx context.Context, req *oas.PackPublishRequest, params oas.PublishPackParams) (*oas.PackPublishResult, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	return h.publish(ctx, a, &t.ID, req)
}

// AdminPublishPack — into the shared area.
func (h *Handler) AdminPublishPack(ctx context.Context, req *oas.PackPublishRequest) (*oas.PackPublishResult, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	// The door mirrors the domain: the shared area is the platform
	// admin's, whoever reaches this handler.
	if h.deps.Admin == nil || !h.deps.Admin.IsAdmin(ctx, a) {
		return nil, errs.Forbidden("publishing stroppy/* requires the platform admin").Because("platform_admin_required")
	}
	return h.publish(ctx, a, nil, req)
}

func (h *Handler) publish(ctx context.Context, a auth.Actor, tenantID *uuid.UUID, req *oas.PackPublishRequest) (*oas.PackPublishResult, error) {
	files := make(map[string]host.File, len(req.Files))
	for name, f := range req.Files {
		hf, err := host.NewFile(name, f.Content)
		if err != nil {
			return nil, errs.Invalid(err.Error())
		}
		if f.SHA256 != "" && f.SHA256 != hf.SHA256 {
			return nil, errs.Invalid(fmt.Sprintf("%s: content does not match its sha256", name)).Because("pack_version_invalid")
		}
		files[name] = hf
	}
	out, err := h.deps.Packages.Publish(ctx, a, tenantID, files)
	if err != nil {
		return nil, err
	}
	res := &oas.PackPublishResult{Ok: out.OK, Diagnostics: packDiagnosticsOf(out.Diagnostics), Tests: packTestCasesOf(out.Tests)}
	if out.Address != "" {
		res.Address = oas.NewOptString(out.Address)
	}
	if out.Error != "" {
		res.Error = oas.NewOptString(out.Error)
	}
	return res, nil
}

// ResolvePack — the pinned closure for a run.
func (h *Handler) ResolvePack(ctx context.Context, req *oas.PackResolveRequest, params oas.ResolvePackParams) (*oas.PackClosure, error) {
	_, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	mod, err := version.ParseModule(req.Package)
	if err != nil {
		return nil, errs.Invalid(err.Error())
	}
	extra := map[string]string{}
	if d, ok := req.Deps.Get(); ok {
		extra = d
	}
	pinned, err := h.deps.Packages.Resolve(ctx, &t.ID, mod, extra)
	if err != nil {
		return nil, err
	}
	closure := oas.PackClosureClosure{}
	for addr, pm := range pinned {
		files := oas.PackPinnedModuleFiles{}
		for name, fi := range pm.Files {
			files[name] = oas.PackFile{SHA256: fi.SHA256, Size: fi.Size}
		}
		closure[addr] = oas.PackPinnedModule{Version: pm.Version, Files: files}
	}
	return &oas.PackClosure{Closure: closure}, nil
}

// YankPack — withdraw a version.
func (h *Handler) YankPack(ctx context.Context, req *oas.PackYankRequest, params oas.YankPackParams) (*oas.PackRelease, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	r, err := h.deps.Packages.Yank(ctx, a, &t.ID, params.Owner, params.Name, params.Version, req.Reason)
	if err != nil {
		return nil, err
	}
	out := packReleaseOf(r)
	return &out, nil
}

// AdminListPacks — everything.
func (h *Handler) AdminListPacks(ctx context.Context) (*oas.AdminListPacksOK, error) {
	a, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	if h.deps.Admin == nil || !h.deps.Admin.IsAdmin(ctx, a) {
		return nil, errs.Forbidden("listing every package requires the platform admin").Because("platform_admin_required")
	}
	list, err := h.deps.Packages.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	return &oas.AdminListPacksOK{Data: packPackagesOf(list)}, nil
}

func packPackagesOf(list []packages.Package) []oas.PackPackage {
	out := make([]oas.PackPackage, 0, len(list))
	for _, p := range list {
		out = append(out, packPackageOf(p))
	}
	return out
}

func packPackageOf(p packages.Package) oas.PackPackage {
	scope := oas.PackScopeShared
	if p.Scope == packages.ScopeTenant {
		scope = oas.PackScopeTenant
	}
	vers := make([]oas.PackVersionSummary, 0, len(p.Versions))
	for _, v := range p.Versions {
		vers = append(vers, oas.PackVersionSummary{Version: v.Version, Prerelease: v.Prerelease, Yanked: v.Yanked, CreatedAt: v.CreatedAt})
	}
	return oas.PackPackage{Owner: p.Owner, Name: p.Name, Scope: scope, Latest: p.Latest, Versions: vers}
}

func packReleaseOf(r packages.Release) oas.PackRelease {
	tests := make([]oas.PackTestManifest, 0, len(r.Tests))
	for _, t := range r.Tests {
		tests = append(tests, packTestManifestOf(t))
	}
	files := oas.PackReleaseFiles{}
	for name, fi := range r.Files {
		files[name] = oas.PackFile{SHA256: fi.SHA256, Size: fi.Size}
	}
	out := oas.PackRelease{
		Owner: r.Owner, Name: r.Name, Version: r.Version, Prerelease: r.Prerelease, Abi: r.ABI,
		Manifest: packManifestOf(r.Manifest), Tests: tests, Files: files, CreatedAt: r.CreatedAt, Yanked: r.Yanked(),
	}
	if r.CreatedBy != nil {
		out.CreatedBy = oas.NewOptUUID(*r.CreatedBy)
	}
	if r.YankedAt != nil {
		out.YankedAt = oas.NewOptDateTime(*r.YankedAt)
	}
	if r.YankReason != "" {
		out.YankReason = oas.NewOptString(r.YankReason)
	}
	out.Closure = schemaValue(r.Closure)
	return out
}

func packManifestOf(m *abi.Manifest) oas.PackManifest {
	if m == nil {
		return oas.PackManifest{}
	}
	out := oas.PackManifest{Name: m.Name, Version: m.Version, Abi: m.ABI, Exports: m.Exports, Deps: oas.PackManifestDeps(m.Deps)}
	if m.Locales != "" {
		out.Locales = oas.NewOptString(m.Locales)
	}
	if m.Description != "" {
		out.Description = oas.NewOptString(m.Description)
	}
	return out
}

func packTestManifestOf(t *abi.TestManifest) oas.PackTestManifest {
	inputs := make([]oas.PackInput, 0, len(t.Inputs))
	for _, in := range t.Inputs {
		pi := oas.PackInput{Key: in.Key, Kind: in.Kind, Default: plainJSON(in.Default)}
		if in.When != "" {
			pi.When = oas.NewOptString(in.When)
		}
		inputs = append(inputs, pi)
	}
	steps := make([]oas.PackStep, 0, len(t.Steps))
	for _, s := range t.Steps {
		ps := oas.PackStep{Key: s.Key, Progress: s.Progress}
		if s.Expected != "" {
			ps.Expected = oas.NewOptString(s.Expected)
		}
		steps = append(steps, ps)
	}
	measures := make([]oas.PackMeasure, 0, len(t.Measures))
	for _, m := range t.Measures {
		pm := oas.PackMeasure{Key: m.Key, Unit: m.Unit, Better: oas.PackMeasureBetter(m.Better), By: m.By}
		if m.Series != nil {
			pm.Series = oas.NewOptPackSource(packSourceOf(m.Series))
		}
		if m.Result != "" {
			pm.Result = oas.NewOptString(m.Result)
		}
		if m.Over != "" {
			pm.Over = oas.NewOptString(m.Over)
		}
		measures = append(measures, pm)
	}
	alerts := make([]oas.PackAlert, 0, len(t.Alerts))
	for _, a := range t.Alerts {
		pa := oas.PackAlert{Key: a.Key, Measure: a.Measure, Level: oas.PackAlertLevel(a.Level), Hold: a.Hold}
		if a.Above != nil {
			pa.Above = oas.NewOptFloat64(*a.Above)
		}
		if a.Below != nil {
			pa.Below = oas.NewOptFloat64(*a.Below)
		}
		alerts = append(alerts, pa)
	}
	files := make([]oas.PackFileDecl, 0, len(t.Files))
	for _, f := range t.Files {
		files = append(files, oas.PackFileDecl{Key: f.Key, Kind: oas.PackFileDeclKind(f.Kind)})
	}
	failures := make([]oas.PackKeyed, 0, len(t.Failures))
	for _, f := range t.Failures {
		failures = append(failures, oas.PackKeyed{Key: f.Key, Params: f.Params})
	}
	refusals := make([]oas.PackRefusal, 0, len(t.Refusals))
	for _, r := range t.Refusals {
		pr := oas.PackRefusal{Key: r.Key, Params: r.Params}
		if r.Field != "" {
			pr.Field = oas.NewOptString(r.Field)
		}
		refusals = append(refusals, pr)
	}
	ranks := make([]oas.PackRank, 0, len(t.Ranks))
	for _, r := range t.Ranks {
		ranks = append(ranks, oas.PackRank{Key: r.Key, Measure: r.Measure, Aggregate: oas.PackRankAggregate(r.Aggregate), CompareBy: r.CompareBy, Partition: r.Partition})
	}
	rules := make([]oas.PackRule, 0, len(t.Rules))
	for _, r := range t.Rules {
		rules = append(rules, oas.PackRule{Expr: r.Expr, Key: r.Key})
	}
	pages := oas.PackTestManifestPages{}
	for surface, w := range t.Pages {
		pw := packWidgetOf(w)
		pages[surface] = pw
	}
	out := oas.PackTestManifest{
		Key: t.Key, Module: t.Module, Pack: packManifestOf(t.Pack), Inputs: inputs, Steps: steps, Measures: measures,
		Alerts: alerts, Files: files, Failures: failures, Refusals: refusals, Ranks: ranks, Rules: rules, Pages: pages, HasRun: t.HasRun,
	}
	if len(t.Schema) > 0 {
		out.Schema = oas.NewOptSchemaValue(schemaValue(t.Schema))
	}
	return out
}

func packSourceOf(s *abi.Source) oas.PackSource {
	out := oas.PackSource{Kind: s.Kind, By: s.By}
	if s.Expr != "" {
		out.Expr = oas.NewOptString(s.Expr)
	}
	if s.Path != "" {
		out.Path = oas.NewOptString(s.Path)
	}
	if s.Measure != "" {
		out.Measure = oas.NewOptString(s.Measure)
	}
	if s.File != "" {
		out.File = oas.NewOptString(s.File)
	}
	if len(s.Labels) > 0 {
		out.Labels = oas.NewOptPackSourceLabels(s.Labels)
	}
	return out
}

func packWidgetOf(w *abi.Widget) oas.PackWidget {
	out := oas.PackWidget{Kind: w.Kind}
	if w.Key != "" {
		out.Key = oas.NewOptString(w.Key)
	}
	if len(w.Params) > 0 {
		out.Params = oas.NewOptSchemaValue(schemaValue(w.Params))
	}
	if len(w.Field) > 0 {
		out.Field = oas.NewOptSchemaValue(schemaValue(w.Field))
	}
	for _, s := range w.Sources {
		out.Sources = append(out.Sources, packSourceOf(s))
	}
	for _, c := range w.Children {
		out.Children = append(out.Children, packWidgetOf(c))
	}
	for _, tab := range w.Tabs {
		out.Tabs = append(out.Tabs, oas.PackTab{Key: tab.Key, Widget: packWidgetOf(tab.Widget)})
	}
	return out
}

func packDiagnosticsOf(diags []check.Diagnostic) []oas.PackDiagnostic {
	out := make([]oas.PackDiagnostic, 0, len(diags))
	for _, d := range diags {
		pd := oas.PackDiagnostic{Severity: oas.PackDiagnosticSeverity(d.Severity), Code: oas.PackCheckCode(d.Code), File: d.File, Line: d.Line, Col: d.Col, Message: d.Message}
		if len(d.Params) > 0 {
			pd.Params = oas.NewOptPackDiagnosticParams(d.Params)
		}
		out = append(out, pd)
	}
	return out
}

func packTestCasesOf(cases []host.TestCase) []oas.PackTestCase {
	out := make([]oas.PackTestCase, 0, len(cases))
	for _, c := range cases {
		tc := oas.PackTestCase{File: c.File, Name: c.Name, Line: c.Line, Ok: c.OK}
		if c.Error != "" {
			tc.Error = oas.NewOptString(c.Error)
		}
		if c.Detail != "" {
			tc.Detail = oas.NewOptString(c.Detail)
		}
		out = append(out, tc)
	}
	return out
}

// plainJSON is a plain value as raw JSON ({} for nil and failures).
func plainJSON(v any) jx.Raw {
	raw, err := json.Marshal(v)
	if err != nil || raw == nil {
		return jx.Raw("{}")
	}
	return jx.Raw(raw)
}

// schemaValue is a free-form object decoded from JSON; an empty map on
// a decode failure (the manifest is the server's own encoding).
func schemaValue(v any) oas.SchemaValue {
	m := oas.SchemaValue{}
	err := jx.DecodeBytes(plainJSON(v)).Obj(func(d *jx.Decoder, key string) error {
		raw, err := d.Raw()
		m[key] = raw
		return err
	})
	if err != nil {
		return oas.SchemaValue{}
	}
	return m
}

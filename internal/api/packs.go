package api

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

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
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The package registry door: tenant scope (the shared area plus the
// tenant's own) and the admin door (the shared area). Handlers translate
// wire types to the packages service and back.

// ListPacks — what the tenant sees.
func (h *Handler) ListPacks(ctx context.Context, params oas.ListPacksParams) (*oas.ListPacksOK, error) {
	_, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	list, err := h.deps.Packages.List(ctx, &tenant.ID)
	if err != nil {
		return nil, err
	}

	if kind, ok := params.Kind.Get(); ok {
		list = slices.DeleteFunc(list, func(p packages.Package) bool { return string(p.Kind) != string(kind) })
	}

	return &oas.ListPacksOK{Data: packPackagesOf(list)}, nil
}

// GetPack — one package.
func (h *Handler) GetPack(ctx context.Context, params oas.GetPackParams) (*oas.PackPackage, error) {
	_, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	pkg, err := h.deps.Packages.Get(ctx, &tenant.ID, params.Owner, params.Name)
	if err != nil {
		return nil, err
	}

	out := packPackageOf(pkg)

	return &out, nil
}

// GetPackRelease — one version.
func (h *Handler) GetPackRelease(ctx context.Context, params oas.GetPackReleaseParams) (*oas.PackRelease, error) {
	_, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	release, err := h.deps.Packages.ReleaseOf(ctx, &tenant.ID, params.Owner, params.Name, params.Version)
	if err != nil {
		return nil, err
	}

	out := packReleaseOf(release)

	return &out, nil
}

// PublishPack — into the tenant's area.
func (h *Handler) PublishPack(
	ctx context.Context, req *oas.PackPublishRequest, params oas.PublishPackParams,
) (*oas.PackPublishResult, error) {
	caller, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	return h.publish(ctx, caller, &tenant.ID, req)
}

// AdminPublishPack — into the shared area.
func (h *Handler) AdminPublishPack(ctx context.Context, req *oas.PackPublishRequest) (*oas.PackPublishResult, error) {
	caller, err := actor(ctx)
	if err != nil {
		return nil, err
	}

	// The door mirrors the domain: the shared area is the platform
	// admin's and the CI token's, whoever reaches this handler.
	if err := h.requireSharedScope(ctx, "publishing stroppy/*"); err != nil {
		return nil, err
	}

	return h.publish(ctx, caller, nil, req)
}

// AdminYankPack — withdraw a version in the shared area.
func (h *Handler) AdminYankPack(
	ctx context.Context, req *oas.PackYankRequest, params oas.AdminYankPackParams,
) (*oas.PackRelease, error) {
	caller, err := actor(ctx)
	if err != nil {
		return nil, err
	}

	if err := h.requireSharedScope(ctx, "yanking in stroppy/*"); err != nil {
		return nil, err
	}

	release, err := h.deps.Packages.Yank(ctx, caller, nil, params.Owner, params.Name, params.Version, req.Reason)
	if err != nil {
		return nil, err
	}

	out := packReleaseOf(release)

	return &out, nil
}

func (h *Handler) publish(
	ctx context.Context, caller auth.Actor, tenantID *uuid.UUID, req *oas.PackPublishRequest,
) (*oas.PackPublishResult, error) {
	files, err := publishFiles(req)
	if err != nil {
		return nil, err
	}

	out, err := h.deps.Packages.Publish(ctx, caller, tenantID, files)
	if err != nil {
		return nil, err
	}

	return publishResultOf(out), nil
}

// publishResultOf is the wire form of a publish or a check.
func publishResultOf(out *packages.PublishOutcome) *oas.PackPublishResult {
	res := &oas.PackPublishResult{
		Ok: out.OK, Diagnostics: packDiagnosticsOf(out.Diagnostics), Tests: packTestCasesOf(out.Tests),
	}
	if out.Address != "" {
		res.Address = oas.NewOptString(out.Address)
	}

	if out.Error != "" {
		res.Error = oas.NewOptString(out.Error)
	}

	return res
}

// publishFiles checks every published file's name and hash.
func publishFiles(req *oas.PackPublishRequest) (map[string]host.File, error) {
	files := make(map[string]host.File, len(req.Files))
	for name, wire := range req.Files {
		file, err := host.NewFile(name, wire.Content)
		if err != nil {
			return nil, errs.Invalid(err.Error())
		}

		if wire.SHA256 != "" && wire.SHA256 != file.SHA256 {
			return nil, errs.Invalid(name + ": content does not match its sha256").Because("pack_version_invalid")
		}

		files[name] = file
	}

	return files, nil
}

// CheckPack — the editor's live pass: the publication checks (and the
// tests when asked) over the files as held, nothing stored.
func (h *Handler) CheckPack(
	ctx context.Context, req *oas.PackCheckRequest, params oas.CheckPackParams,
) (*oas.PackPublishResult, error) {
	_, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	files, err := publishFiles(&oas.PackPublishRequest{Files: oas.PackPublishRequestFiles(req.Files)})
	if err != nil {
		return nil, err
	}

	runTests := req.RunTests.IsSet() && req.RunTests.Value

	out, err := h.deps.Packages.Check(ctx, &tenant.ID, files, runTests, host.Selection(req.Tests))
	if err != nil {
		return nil, err
	}

	return publishResultOf(out), nil
}

// GetPackFiles — a version's files with their contents.
func (h *Handler) GetPackFiles(ctx context.Context, params oas.GetPackFilesParams) (*oas.PackFiles, error) {
	_, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	files, err := h.deps.Packages.Files(ctx, &tenant.ID, params.Owner, params.Name, params.Version)
	if err != nil {
		return nil, err
	}

	out := oas.PackFilesFiles{}
	for name, file := range files {
		out[name] = oas.PackPublishFile{SHA256: file.SHA256, Content: file.Content}
	}

	return &oas.PackFiles{Files: out}, nil
}

// GetPackTexts — a version's words in a language, over its closure's.
func (h *Handler) GetPackTexts(ctx context.Context, params oas.GetPackTextsParams) (*oas.PackTexts, error) {
	_, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	texts, err := h.deps.PackPages.ReleaseTexts(ctx, tenant.ID,
		params.Owner, params.Name, params.Version, string(params.Lang))
	if err != nil {
		return nil, err
	}

	return &oas.PackTexts{Texts: texts}, nil
}

// ResolvePack — the pinned closure for a run.
func (h *Handler) ResolvePack(
	ctx context.Context, req *oas.PackResolveRequest, params oas.ResolvePackParams,
) (*oas.PackClosure, error) {
	_, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	mod, err := version.ParseModule(req.Package)
	if err != nil {
		return nil, errs.Invalid(err.Error())
	}

	extra := map[string]string{}
	if deps, ok := req.Deps.Get(); ok {
		extra = deps
	}

	pinned, err := h.deps.Packages.Resolve(ctx, &tenant.ID, mod, extra)
	if err != nil {
		return nil, err
	}

	return &oas.PackClosure{Closure: packClosureOf(pinned)}, nil
}

// GetPackClosure — the closure document a run pins, by its digest.
func (h *Handler) GetPackClosure(
	ctx context.Context, params oas.GetPackClosureParams,
) (*oas.PackClosureDocument, error) {
	_, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	document, err := h.deps.Packages.ClosureDocument(ctx, &tenant.ID, params.SHA256)
	if err != nil {
		return nil, err
	}

	out := packClosureDocumentOf(document)

	return &out, nil
}

// packClosureDocumentOf is the wire form of a closure document.
func packClosureDocumentOf(document *spec.Closure) oas.PackClosureDocument {
	out := oas.PackClosureDocument{Modules: make(oas.PackClosureDocumentModules, len(document.Modules))}

	for addr, mod := range document.Modules {
		files := make(oas.PackClosureModuleFiles, len(mod.Files))
		for name, file := range mod.Files {
			files[name] = oas.PackClosureFile{SHA256: file.SHA256, Size: file.Size, Content: file.Content}
		}

		out.Modules[addr] = oas.PackClosureModule{Version: mod.Version, Files: files}
	}

	return out
}

// YankPack — withdraw a version.
func (h *Handler) YankPack(
	ctx context.Context, req *oas.PackYankRequest, params oas.YankPackParams,
) (*oas.PackRelease, error) {
	caller, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	release, err := h.deps.Packages.Yank(ctx, caller, &tenant.ID, params.Owner, params.Name, params.Version, req.Reason)
	if err != nil {
		return nil, err
	}

	out := packReleaseOf(release)

	return &out, nil
}

// AdminListPacks — everything.
func (h *Handler) AdminListPacks(ctx context.Context) (*oas.AdminListPacksOK, error) {
	if err := h.requirePlatformAdmin(ctx, "listing every package"); err != nil {
		return nil, err
	}

	list, err := h.deps.Packages.ListAll(ctx)
	if err != nil {
		return nil, err
	}

	return &oas.AdminListPacksOK{Data: packPackagesOf(list)}, nil
}

func packPackagesOf(list []packages.Package) []oas.PackPackage {
	out := make([]oas.PackPackage, 0, len(list))
	for i := range list {
		out = append(out, packPackageOf(list[i]))
	}

	return out
}

func packPackageOf(pkg packages.Package) oas.PackPackage {
	scope := oas.PackScopeShared
	if pkg.Scope == packages.ScopeTenant {
		scope = oas.PackScopeTenant
	}

	versions := make([]oas.PackVersionSummary, 0, len(pkg.Versions))
	for i := range pkg.Versions {
		ver := pkg.Versions[i]
		versions = append(versions, oas.PackVersionSummary{
			Version: ver.Version, Prerelease: ver.Prerelease, Yanked: ver.Yanked, CreatedAt: ver.CreatedAt,
		})
	}

	return oas.PackPackage{
		Owner: pkg.Owner, Name: pkg.Name, Kind: oas.PackKind(pkg.Kind), Scope: scope, Latest: pkg.Latest,
		Title: wordsOf(pkg.Title), About: wordsOf(pkg.About), Versions: versions,
	}
}

// wordsOf is a text by language on the wire: an object even when empty.
func wordsOf(words map[string]string) oas.PackWords {
	if words == nil {
		return oas.PackWords{}
	}

	return words
}

func packReleaseOf(release packages.Release) oas.PackRelease {
	files := oas.PackReleaseFiles{}
	for name, info := range release.Files {
		files[name] = oas.PackFile{SHA256: info.SHA256, Size: info.Size}
	}

	out := oas.PackRelease{
		Owner: release.Owner, Name: release.Name, Version: release.Version, Prerelease: release.Prerelease,
		Abi: release.ABI, Manifest: packManifestOf(release.Manifest), Files: files,
		Title: wordsOf(release.Title), About: wordsOf(release.About),
		CreatedAt: release.CreatedAt, Yanked: release.Yanked(),
		Closure:       oas.PackReleaseClosure(packClosureOf(release.Closure)),
		ClosureSHA256: release.ClosureSHA256,
	}
	if release.Test != nil {
		out.Test = oas.NewOptPackTestManifest(packTestManifestOf(release.Test))
	}

	if release.CreatedBy != nil {
		out.CreatedBy = oas.NewOptUUID(*release.CreatedBy)
	}

	if release.YankedAt != nil {
		out.YankedAt = oas.NewOptDateTime(*release.YankedAt)
	}

	if release.YankReason != "" {
		out.YankReason = oas.NewOptString(release.YankReason)
	}

	return out
}

// packClosureOf is a pinned closure without content.
func packClosureOf(pinned map[string]packages.PinnedModule) oas.PackClosureClosure {
	closure := oas.PackClosureClosure{}

	for addr, mod := range pinned {
		files := oas.PackPinnedModuleFiles{}
		for name, info := range mod.Files {
			files[name] = oas.PackFile{SHA256: info.SHA256, Size: info.Size}
		}

		closure[addr] = oas.PackPinnedModule{Version: mod.Version, Files: files}
	}

	return closure
}

func packManifestOf(manifest *abi.Manifest) oas.PackManifest {
	if manifest == nil {
		return oas.PackManifest{}
	}

	out := oas.PackManifest{
		Kind: oas.PackKind(manifest.Kind), Name: manifest.Name, Version: manifest.Version, Abi: manifest.ABI,
		Deps: oas.PackManifestDeps(manifest.Deps),
	}
	if manifest.Locales != "" {
		out.Locales = oas.NewOptString(manifest.Locales)
	}

	return out
}

func packTestManifestOf(manifest *abi.TestManifest) oas.PackTestManifest {
	pages := oas.PackTestManifestPages{}
	for surface, widget := range manifest.Pages {
		pages[surface] = packWidgetOf(widget)
	}

	out := oas.PackTestManifest{
		Pack:   packManifestOf(manifest.Pack),
		Inputs: packInputsOf(manifest.Inputs), Steps: packStepsOf(manifest.Steps),
		Measures: packMeasuresOf(manifest.Measures), Alerts: packAlertsOf(manifest.Alerts),
		Files: packFileDeclsOf(manifest.Files), Failures: packKeyedOf(manifest.Failures),
		Refusals: packRefusalsOf(manifest.Refusals), Ranks: packRanksOf(manifest.Ranks),
		Rules: packRulesOf(manifest.Rules), Metrics: packMetricPicksOf(manifest.Metrics), Pages: pages,
		HasRun: manifest.HasRun,
	}
	if len(manifest.Schema) > 0 {
		out.Schema = oas.NewOptSchemaValue(schemaValue(manifest.Schema))
	}

	return out
}

func packInputsOf(inputs []abi.InputM) []oas.PackInput {
	out := make([]oas.PackInput, 0, len(inputs))
	for i := range inputs {
		in := inputs[i]

		wire := oas.PackInput{Key: in.Key, Kind: in.Kind, Default: plainJSON(in.Default)}
		if in.When != "" {
			wire.When = oas.NewOptString(in.When)
		}

		out = append(out, wire)
	}

	return out
}

func packStepsOf(steps []abi.StepM) []oas.PackStep {
	out := make([]oas.PackStep, 0, len(steps))
	for i := range steps {
		wire := oas.PackStep{Key: steps[i].Key, Progress: steps[i].Progress}
		if steps[i].Expected != "" {
			wire.Expected = oas.NewOptString(steps[i].Expected)
		}

		out = append(out, wire)
	}

	return out
}

func packMeasuresOf(measures []abi.MeasureM) []oas.PackMeasure {
	out := make([]oas.PackMeasure, 0, len(measures))
	for i := range measures {
		measure := measures[i]

		wire := oas.PackMeasure{
			Key: measure.Key, Unit: measure.Unit, Better: oas.PackMeasureBetter(measure.Better), By: measure.By,
		}
		if measure.Series != nil {
			wire.Series = oas.NewOptPackSource(packSourceOf(measure.Series))
		}

		if measure.Result != "" {
			wire.Result = oas.NewOptString(measure.Result)
		}

		if measure.Over != "" {
			wire.Over = oas.NewOptString(measure.Over)
		}

		out = append(out, wire)
	}

	return out
}

func packAlertsOf(alerts []abi.AlertM) []oas.PackAlert {
	out := make([]oas.PackAlert, 0, len(alerts))
	for i := range alerts {
		alert := alerts[i]

		wire := oas.PackAlert{
			Key: alert.Key, Measure: alert.Measure, Level: oas.PackAlertLevel(alert.Level), Hold: alert.Hold,
		}
		if alert.Above != nil {
			wire.Above = oas.NewOptFloat64(*alert.Above)
		}

		if alert.Below != nil {
			wire.Below = oas.NewOptFloat64(*alert.Below)
		}

		out = append(out, wire)
	}

	return out
}

func packFileDeclsOf(files []abi.FileM) []oas.PackFileDecl {
	out := make([]oas.PackFileDecl, 0, len(files))
	for i := range files {
		out = append(out, oas.PackFileDecl{Key: files[i].Key, Kind: oas.PackFileDeclKind(files[i].Kind)})
	}

	return out
}

func packKeyedOf(keyed []abi.KeyedM) []oas.PackKeyed {
	out := make([]oas.PackKeyed, 0, len(keyed))
	for i := range keyed {
		out = append(out, oas.PackKeyed{Key: keyed[i].Key, Params: keyed[i].Params})
	}

	return out
}

func packRefusalsOf(refusals []abi.RefusalM) []oas.PackRefusal {
	out := make([]oas.PackRefusal, 0, len(refusals))
	for i := range refusals {
		refusal := refusals[i]

		wire := oas.PackRefusal{Key: refusal.Key, Params: refusal.Params}
		if refusal.Field != "" {
			wire.Field = oas.NewOptString(refusal.Field)
		}

		out = append(out, wire)
	}

	return out
}

// packMetricPicksOf is a test's picks as the contract states them.
func packMetricPicksOf(picks []abi.PickM) []oas.PackMetricPick {
	out := make([]oas.PackMetricPick, 0, len(picks))
	for i := range picks {
		out = append(out, packMetricPickOf(picks[i]))
	}

	return out
}

func packMetricPickOf(pick abi.PickM) oas.PackMetricPick {
	item := oas.PackMetricPick{Key: pick.Key, By: pick.By}
	if pick.Name != "" {
		item.Name = oas.NewOptString(pick.Name)
	}

	if pick.Expr != "" {
		item.Expr = oas.NewOptString(pick.Expr)
	}

	if pick.Fn != "" {
		item.Fn = oas.NewOptMetricSeriesFn(oas.MetricSeriesFn(pick.Fn))
	}

	if pick.Agg != "" {
		item.Agg = oas.NewOptMetricSeriesAgg(oas.MetricSeriesAgg(pick.Agg))
	}

	return item
}

func packRanksOf(ranks []abi.RankM) []oas.PackRank {
	out := make([]oas.PackRank, 0, len(ranks))
	for i := range ranks {
		rank := ranks[i]
		out = append(out, oas.PackRank{
			Key: rank.Key, Measure: rank.Measure, Aggregate: oas.PackRankAggregate(rank.Aggregate),
			CompareBy: rank.CompareBy, Partition: rank.Partition,
		})
	}

	return out
}

func packRulesOf(rules []abi.Rule) []oas.PackRule {
	out := make([]oas.PackRule, 0, len(rules))
	for i := range rules {
		out = append(out, oas.PackRule{Expr: rules[i].Expr, Key: rules[i].Key})
	}

	return out
}

func packSourceOf(source *abi.Source) oas.PackSource {
	out := oas.PackSource{Kind: source.Kind, By: source.By}
	if source.Placeholder != "" {
		out.Placeholder = oas.NewOptString(source.Placeholder)
	}

	if source.Expr != "" {
		out.Expr = oas.NewOptString(source.Expr)
	}

	if source.Path != "" {
		out.Path = oas.NewOptString(source.Path)
	}

	if source.Measure != "" {
		out.Measure = oas.NewOptString(source.Measure)
	}

	if source.File != "" {
		out.File = oas.NewOptString(source.File)
	}

	if len(source.Labels) > 0 {
		out.Labels = oas.NewOptPackSourceLabels(source.Labels)
	}

	return out
}

func packWidgetOf(widget *abi.Widget) oas.PackWidget {
	out := oas.PackWidget{Kind: widget.Kind}
	if widget.Key != "" {
		out.Key = oas.NewOptString(widget.Key)
	}

	if len(widget.Params) > 0 {
		out.Params = oas.NewOptSchemaValue(schemaValue(widget.Params))
	}

	if len(widget.Field) > 0 {
		out.Field = oas.NewOptSchemaValue(schemaValue(widget.Field))
	}

	for i := range widget.Sources {
		out.Sources = append(out.Sources, packSourceOf(widget.Sources[i]))
	}

	for i := range widget.Children {
		out.Children = append(out.Children, packWidgetOf(widget.Children[i]))
	}

	for i := range widget.Tabs {
		out.Tabs = append(out.Tabs, oas.PackTab{Key: widget.Tabs[i].Key, Widget: packWidgetOf(widget.Tabs[i].Widget)})
	}

	return out
}

func packDiagnosticsOf(diags []check.Diagnostic) []oas.PackDiagnostic {
	out := make([]oas.PackDiagnostic, 0, len(diags))
	for i := range diags {
		diag := diags[i]

		wire := oas.PackDiagnostic{
			Severity: oas.PackDiagnosticSeverity(diag.Severity), Code: oas.PackCheckCode(diag.Code),
			File: diag.File, Line: diag.Line, Col: diag.Col, Message: diag.Message,
		}
		if len(diag.Params) > 0 {
			wire.Params = oas.NewOptPackDiagnosticParams(diag.Params)
		}

		out = append(out, wire)
	}

	return out
}

func packTestCasesOf(cases []host.TestCase) []oas.PackTestCase {
	out := make([]oas.PackTestCase, 0, len(cases))
	for i := range cases {
		testCase := cases[i]

		wire := oas.PackTestCase{
			File: testCase.File, Name: testCase.Name, Line: testCase.Line, Ok: testCase.OK, DurationMs: testCase.DurationMS,
		}
		if testCase.Error != "" {
			wire.Error = oas.NewOptString(testCase.Error)
		}

		if testCase.Detail != "" {
			wire.Detail = oas.NewOptString(testCase.Detail)
		}

		out = append(out, wire)
	}

	return out
}

// plainJSON is a plain value as raw JSON ({} for nil and failures).
func plainJSON(value any) jx.Raw {
	raw, err := json.Marshal(value)
	if err != nil || raw == nil {
		return jx.Raw("{}")
	}

	return jx.Raw(raw)
}

// schemaValue is a free-form object decoded from JSON; an empty map on
// a decode failure (the manifest is the server's own encoding).
func schemaValue(value any) oas.SchemaValue {
	out := oas.SchemaValue{}

	decode := func(decoder *jx.Decoder, key string) error {
		raw, err := decoder.Raw()
		if err != nil {
			return fmt.Errorf("schema value %q: %w", key, err)
		}

		out[key] = raw

		return nil
	}

	if err := jx.DecodeBytes(plainJSON(value)).Obj(decode); err != nil {
		return oas.SchemaValue{}
	}

	return out
}

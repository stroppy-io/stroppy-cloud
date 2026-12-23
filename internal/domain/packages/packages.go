// Package packages is the registry domain (§5): two areas (the shared
// stroppy/* and a tenant's own), immutable releases and X.Y.Z-rc.N
// pre-releases, resolution by MVS into a pinned closure, publication
// (resolve, evaluate, check, test, store), yank. The domain knows the
// rules; storage, the executor and the audit are ports.
package packages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	packexec "github.com/stroppy-io/stroppy-cloud/pipelines/pack/exec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/path"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Audit target kind of a package.
const auditTarget = "package"

// Roles allowed to publish into a tenant's area.
const (
	roleOwner = "owner"
	roleAdmin = "admin"
)

// Scope is the area a package lives in.
type Scope string

// Scopes.
const (
	ScopeShared Scope = "shared"
	ScopeTenant Scope = "tenant"
)

// SharedOwner is the owner of the shared area.
const SharedOwner = abi.ScopeShared

// Errors of the domain.
var (
	// ErrPublished is a unique violation on (owner, name, version): the
	// version is immutable and already there.
	ErrPublished = errors.New("already published")
	// ErrHashMismatch is a blob whose content is not its sha256.
	ErrHashMismatch = errors.New("blob does not match its hash")
	// errBadName is a published name that is not owner/name.
	errBadName = errors.New("name must be owner/name")
)

// FileInfo is a stored file: its hash and size.
type FileInfo struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// PinnedModule is a module of a closure as pinned: exact version, files
// by hash.
type PinnedModule struct {
	Version string              `json:"version"`
	Files   map[string]FileInfo `json:"files"`
}

// Manifest is pack(...) as declared.
type Manifest = abi.Manifest

// Release is an immutable version.
type Release struct {
	ID         uuid.UUID
	Owner      string
	Name       string
	Version    string
	Prerelease bool
	ABI        int
	Manifest   *Manifest
	// Test is what the test declares; nil for a package.
	Test *abi.TestManifest
	// Title and About are what the release is called and what it says about
	// itself, by language.
	Title   map[string]string
	About   map[string]string
	Files   map[string]FileInfo
	Closure map[string]PinnedModule
	// ClosureSHA256 is the digest of the release's closure document: what a
	// run pins and what the closures door serves it by. Empty on a release
	// stored before the digest existed.
	ClosureSHA256 string
	CreatedBy     *uuid.UUID
	CreatedAt     time.Time
	YankedAt      *time.Time
	YankReason    string
}

// Yanked reports whether the version was yanked.
func (r Release) Yanked() bool { return r.YankedAt != nil }

// Address is owner/name@version.
func (r Release) Address() string { return r.Owner + "/" + r.Name + "@" + r.Version }

// VersionSummary is one version of a package listing.
type VersionSummary struct {
	Version    string
	Prerelease bool
	Yanked     bool
	CreatedAt  time.Time
}

// Kind is what a published name is: a package, the part tests are assembled
// from, or a test, what a run runs. Both are published the same way.
type Kind = abi.ManifestKind

// Package is a package or a test with its versions, newest first.
type Package struct {
	Owner  string
	Name   string
	Kind   Kind
	Scope  Scope
	Latest string
	// Title and About are the latest release's, by language.
	Title    map[string]string
	About    map[string]string
	Versions []VersionSummary
}

// PublishOutcome is the verdict of a publish.
type PublishOutcome struct {
	OK          bool
	Address     string
	Error       string
	Diagnostics []check.Diagnostic
	Tests       []host.TestCase
}

// Repository stores packages and releases. Reads take the viewer's
// tenant: nil sees the shared area alone, a tenant sees it and its own;
// the source's reads (Releases, Release) are unfiltered and the source
// applies the visibility itself.
type Repository interface {
	EnsurePackage(ctx context.Context, owner, name string, kind Kind, tenantID *uuid.UUID) error
	Package(ctx context.Context, tenantID *uuid.UUID, owner, name string) (Package, bool, error)
	// Visible reports whether the viewer may read the package, without
	// reading its releases.
	Visible(ctx context.Context, tenantID *uuid.UUID, owner, name string) (bool, error)
	Packages(ctx context.Context, tenantID *uuid.UUID) ([]Package, error)
	// AllPackages is the admin's listing: every area.
	AllPackages(ctx context.Context) ([]Package, error)
	PutRelease(ctx context.Context, r Release) error
	Release(ctx context.Context, owner, name, ver string) (Release, bool, error)
	// ReleaseByClosure reads the release whose closure document has this
	// digest, under the viewer's area rule.
	ReleaseByClosure(ctx context.Context, tenantID *uuid.UUID, sha string) (Release, bool, error)
	// Versions are the package's versions without their documents.
	Versions(ctx context.Context, owner, name string) ([]VersionSummary, error)
	Yank(ctx context.Context, owner, name, ver, reason string) (bool, error)
}

// Blobs is the content store by sha256.
type Blobs interface {
	Put(ctx context.Context, sha string, content []byte) error
	Open(ctx context.Context, sha string) ([]byte, error)
}

// Executor runs the Starlark host outside this process.
type Executor interface {
	// Evaluate runs the publish-time pass over the closure.
	Evaluate(ctx context.Context, closure host.Closure, pkg version.Module) (*host.EvalResult, error)
	// Test runs the selected cases of the package's *_test.star (all of
	// them when the selection is empty).
	Test(ctx context.Context, closure host.Closure, pkg version.Module, selection host.Selection) (*host.TestResult, error)
}

// Access resolves the caller's role in a tenant, the platform admin flag
// and whether the actor carries a CI token.
type Access interface {
	RoleIn(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (slug, role string, err error)
	IsPlatformAdmin(ctx context.Context, actor auth.Actor) (bool, error)
	IsCIToken(ctx context.Context, actor auth.Actor) (bool, error)
}

// Recorder writes audit entries.
type Recorder interface {
	Record(ctx context.Context, e audit.Entry) error
}

// Service is the registry's use cases.
type Service struct {
	repo   Repository
	blobs  Blobs
	exec   Executor
	access Access
	audit  Recorder
}

// NewService builds the service.
func NewService(repo Repository, blobs Blobs, exec Executor, access Access, auditSvc Recorder) *Service {
	return &Service{repo: repo, blobs: blobs, exec: exec, access: access, audit: auditSvc}
}

// Viewer is the registry as a resolve.Source for one viewer: nil sees the
// shared area alone, a tenant sees it and its own packages. Every other
// name is not found: isolation on every resolve.
type Viewer struct {
	s        *Service
	tenantID *uuid.UUID
}

// Source is the registry as a resolve.Source for one viewer.
func (s *Service) Source(tenantID *uuid.UUID) *Viewer {
	return &Viewer{s: s, tenantID: tenantID}
}

// sees reports whether the viewer may read the owner's packages.
func (v *Viewer) sees(ctx context.Context, owner, name string) (bool, error) {
	if owner == SharedOwner {
		return true, nil
	}

	if v.tenantID == nil {
		return false, nil
	}

	return v.s.repo.Visible(ctx, v.tenantID, owner, name)
}

// Versions lists the owner's publishable versions of the module's line.
func (v *Viewer) Versions(ctx context.Context, mod version.Module) ([]version.Version, error) {
	if ok, err := v.sees(ctx, mod.Owner, mod.Name); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("%s: %w", mod, resolve.ErrNotFound)
	}

	published, err := v.s.repo.Versions(ctx, mod.Owner, mod.Name)
	if err != nil {
		return nil, err
	}

	out := make([]version.Version, 0, len(published))
	for i := range published {
		if published[i].Yanked {
			continue
		}

		ver, err := version.Parse(published[i].Version)
		if err != nil || ver.Major != mod.Major {
			continue
		}

		out = append(out, ver)
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("%s: %w", mod, resolve.ErrNotFound)
	}

	return out, nil
}

// Files returns the version's files out of the blob store.
func (v *Viewer) Files(ctx context.Context, mod version.Module, ver version.Version) (map[string]host.File, error) {
	if ok, err := v.sees(ctx, mod.Owner, mod.Name); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("%s: %w", mod, resolve.ErrNotFound)
	}

	release, ok, err := v.s.repo.Release(ctx, mod.Owner, mod.Name, ver.String())
	if err != nil {
		return nil, err
	}

	if !ok || release.Yanked() {
		return nil, fmt.Errorf("%s@%s: %w", mod, ver, resolve.ErrNotFound)
	}

	return v.s.contents(ctx, release.Files)
}

// contents reads a release's files out of the blob store, verifying
// every hash.
func (s *Service) contents(ctx context.Context, files map[string]FileInfo) (map[string]host.File, error) {
	out := make(map[string]host.File, len(files))
	for name, info := range files {
		content, err := s.blobs.Open(ctx, info.SHA256)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}

		file, err := host.NewFile(name, content)
		if err != nil {
			return nil, err
		}

		if file.SHA256 != info.SHA256 {
			return nil, fmt.Errorf("%s: blob %s: %w", name, info.SHA256, ErrHashMismatch)
		}

		out[name] = file
	}

	return out, nil
}

// Publish runs the pipeline of §5 for a package's files: the manifest
// decides the area (stroppy/* is the platform admin's, through the admin
// door; a tenant package is its tenant's admins'), then resolve,
// evaluate, check, test, store. Nothing is stored unless everything
// passes. tenantID nil is the admin door.
func (s *Service) Publish(
	ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, files map[string]host.File,
) (*PublishOutcome, error) {
	manifest, refused, err := s.readManifest(ctx, files)
	if manifest == nil {
		return refused, err
	}

	owner, name, _ := strings.Cut(manifest.Name, "/")
	if owner == "" || name == "" || strings.Contains(name, "/") {
		return &PublishOutcome{Error: errBadName.Error()}, nil
	}

	if err := s.authorize(ctx, actor, tenantID, owner, "publishing"); err != nil {
		return nil, err
	}

	if err := manifest.Check(); err != nil {
		return nil, manifestErr(err)
	}

	ver, _ := version.Parse(manifest.Version)
	pkg := version.Module{Owner: owner, Name: name, Major: ver.Major}

	if err := s.refusePublished(ctx, tenantID, manifest, pkg); err != nil {
		return nil, err
	}

	closure, err := s.module(ctx, tenantID, pkg, files)
	if err != nil {
		return nil, resolveErr(err)
	}

	// The checks size the module; the tests read the fixtures among the
	// files as they came.
	out, test, err := s.evaluate(ctx, closure.Closure, withFixtures(closure.Closure, pkg, files), pkg, true, nil)
	if err != nil || out.Error != "" {
		return out, err
	}

	release, err := s.store(ctx, actor, tenantID, owner, name, manifest, closure, test)
	if err != nil {
		if errors.Is(err, ErrPublished) {
			conflict := errs.Conflict(fmt.Sprintf("%s@%s is already published", name, manifest.Version))

			return nil, conflict.Because("pack_already_published")
		}

		return nil, err
	}

	published := map[string]any{"version": release.Version}
	if err := s.record(ctx, actor, tenantID, "pack.publish", release, published); err != nil {
		out.Diagnostics = append(out.Diagnostics, check.Diagnostic{
			Severity: check.SevWarning, Code: check.CodeEvalFailed, File: host.ManifestFile(files),
			Message: "published, but the audit entry failed: " + err.Error(),
		})
	}

	out.OK = true
	out.Address = release.Address()

	return out, nil
}

// readManifest reads the manifest of files as they came. Without one it is
// the verdict on a source that cannot be read, or the refusal.
func (s *Service) readManifest(ctx context.Context, files map[string]host.File) (*Manifest, *PublishOutcome, error) {
	if err := normalize(files); err != nil {
		return nil, nil, err
	}

	manifest, err := host.ReadManifest(ctx, files)
	if source, broken := errors.AsType[*host.SourceError](err); broken {
		return nil, checksFailed([]check.Diagnostic{source.Diagnostic}), nil
	}

	if err != nil {
		return nil, nil, manifestErr(err)
	}

	return manifest, nil, nil
}

// refusePublished refuses a version that is already in the registry: a
// version is immutable, and a package never becomes a test.
func (s *Service) refusePublished(
	ctx context.Context, tenantID *uuid.UUID, manifest *Manifest, pkg version.Module,
) error {
	known, exists, err := s.repo.Package(ctx, tenantID, pkg.Owner, pkg.Name)
	if err != nil {
		return err
	}

	if exists && known.Kind != manifest.Kind {
		return errs.Conflict(fmt.Sprintf("%s is published as a %s", pkg.Path(), known.Kind)).Because("pack_kind_changed")
	}

	_, exists, err = s.repo.Release(ctx, pkg.Owner, pkg.Name, manifest.Version)
	if err != nil {
		return err
	}

	if !exists {
		return nil
	}

	address := pkg.Path() + "@" + manifest.Version

	return errs.Conflict(address + " is already published; a version is immutable").Because("pack_already_published")
}

// module resolves a package's files as a release stores them: the module
// without the fixtures of its tests. A closure travels to a run as one
// result of an activity, and the publication checks size that document.
func (s *Service) module(
	ctx context.Context, tenantID *uuid.UUID, pkg version.Module, files map[string]host.File,
) (*resolve.Result, error) {
	return resolve.Resolve(ctx, s.Source(tenantID), pkg, host.ModuleFiles(files), nil)
}

// withFixtures is a module's closure with the package's files as they came:
// the fixtures its tests read (t.golden, t.fake_ctx) are among them.
func withFixtures(module host.Closure, pkg version.Module, files map[string]host.File) host.Closure {
	out := maps.Clone(module)
	root := out[pkg.String()]
	out[pkg.String()] = &host.Module{Version: root.Version, Files: files}

	return out
}

// normalize checks every file name and gives each file its path.
func normalize(files map[string]host.File) error {
	for name, file := range files {
		if _, err := path.ParsePath(name); err != nil {
			return errs.Invalid(fmt.Sprintf("%s: %v", name, err))
		}

		if string(file.Path) != name {
			normalized, err := host.NewFile(name, file.Content)
			if err != nil {
				return errs.Invalid(fmt.Sprintf("%s: %v", name, err))
			}

			files[name] = normalized
		}
	}

	return nil
}

// resolveErr maps a resolver failure: a missing module is not found,
// anything else is the resolver's verdict.
// resolveErr maps a resolver failure: a missing module is not found,
// anything else is the resolver's verdict on the package (never nil: a
// swallowed error here once turned a failed publish into a nil outcome).
func resolveErr(err error) error {
	if errors.Is(err, resolve.ErrNotFound) {
		return errs.NotFound(err.Error()).Because("pack_not_found")
	}

	return errs.Invalid(err.Error()).Because("pack_not_resolvable")
}

// Check runs the publication checks over files as the editor holds them,
// and the selected tests when asked (every case when the selection is
// empty), without storing anything: the live pass of the editor, the same
// rules as a publish.
func (s *Service) Check(
	ctx context.Context, tenantID *uuid.UUID, files map[string]host.File,
	runTests bool, selection host.Selection,
) (*PublishOutcome, error) {
	manifest, refused, err := s.readManifest(ctx, files)
	if manifest == nil {
		return refused, err
	}

	owner, name, _ := strings.Cut(manifest.Name, "/")

	// A check never writes, so it is every member's, whatever area the
	// files name: the editor of a shared package runs its tests read-only,
	// and the resolver's source already keeps a tenant to what it sees.
	// Publishing is the door the area rule guards.
	if err := manifest.Check(); err != nil {
		return nil, manifestErr(err)
	}

	ver, _ := version.Parse(manifest.Version)
	pkg := version.Module{Owner: owner, Name: name, Major: ver.Major}

	closure, err := s.module(ctx, tenantID, pkg, files)
	if err != nil {
		return nil, resolveErr(err)
	}

	out, _, err := s.evaluate(ctx, closure.Closure, withFixtures(closure.Closure, pkg, files), pkg, runTests, selection)
	if err != nil {
		return nil, err
	}

	out.OK = out.Error == ""

	return out, nil
}

// Files is a version's files with their contents, if the viewer sees its
// package: what the editor opens.
func (s *Service) Files(
	ctx context.Context, tenantID *uuid.UUID, owner, name, ver string,
) (map[string]host.File, error) {
	release, err := s.ReleaseOf(ctx, tenantID, owner, name, ver)
	if err != nil {
		return nil, err
	}

	return s.contents(ctx, release.Files)
}

// unchecked names why a logs query of the diagnostics was not validated
// ("" when every one was): VictoriaLogs unreachable, or none configured.
func unchecked(diags []check.Diagnostic) string {
	for _, diag := range diags {
		if why, ok := diag.Params[check.UncheckedParam]; ok {
			return diag.Message + " (" + why + ")"
		}
	}

	return ""
}

// evaluate runs the publish-time pass and, when asked, the selected tests
// of the package (all of them for an empty selection); the outcome is not
// OK when a check or a test failed.
// evaluate runs the publication checks over the module a release stores
// and the package's tests over the closure that carries their fixtures.
func (s *Service) evaluate(
	ctx context.Context, module, tests host.Closure, pkg version.Module, runTests bool, selection host.Selection,
) (*PublishOutcome, *abi.TestManifest, error) {
	out := &PublishOutcome{}

	eval, err := s.exec.Evaluate(ctx, module, pkg)
	if errors.Is(err, packexec.ErrWorkerDied) {
		return outOfMemory(module, pkg), nil, nil
	}

	if err != nil {
		return nil, nil, errs.Wrap(errs.CodeUnavailable, "executor", err)
	}

	out.Diagnostics = eval.Diagnostics
	if check.HasErrors(eval.Diagnostics) {
		return checksFailed(eval.Diagnostics), nil, nil
	}

	// A logs query nobody could ask VictoriaLogs about is never published on
	// trust: the warning is shown, and it is the refusal.
	if cause := unchecked(eval.Diagnostics); cause != "" {
		out.Error = "the publication checks could not run: " + cause

		return out, nil, nil
	}

	if !runTests {
		return out, nil, nil
	}

	results, err := s.exec.Test(ctx, tests, pkg, selection)
	if errors.Is(err, packexec.ErrWorkerDied) {
		return outOfMemory(module, pkg), nil, nil
	}

	if err != nil {
		return nil, nil, errs.Wrap(errs.CodeUnavailable, "executor", err)
	}

	out.Tests = results.Tests
	out.Diagnostics = append(out.Diagnostics, results.Diagnostics...)

	if failed := failedTests(results); failed != nil {
		out.Diagnostics = append(out.Diagnostics, failed...)
		out.Error = "the package's tests failed"

		return out, nil, nil
	}

	return out, eval.Test, nil
}

// checksFailed is the outcome of files the checks refuse.
func checksFailed(diagnostics []check.Diagnostic) *PublishOutcome {
	return &PublishOutcome{Error: "the publication checks failed", Diagnostics: diagnostics}
}

// outOfMemory is the outcome of an evaluation the kernel killed for
// memory: a typed refusal, not an outage.
func outOfMemory(module host.Closure, pkg version.Module) *PublishOutcome {
	return &PublishOutcome{
		Error: "the evaluation exceeded its memory and was killed",
		Diagnostics: []check.Diagnostic{{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: module.ManifestFile(pkg),
			Message: "the evaluation exceeded its memory and was killed",
		}},
	}
}

// failedTests is the diagnostic of every failed test case, nil when all
// passed (a test file that did not evaluate counts as failed).
func failedTests(tests *host.TestResult) []check.Diagnostic {
	var out []check.Diagnostic

	if len(tests.Diagnostics) > 0 {
		out = append(out, tests.Diagnostics...)
	}

	for _, testCase := range tests.Tests {
		if testCase.OK {
			continue
		}

		out = append(out, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeTestFailed, File: testCase.File, Line: testCase.Line,
			Message: fmt.Sprintf("%s: %s", testCase.Name, testCase.Error),
		})
	}

	return out
}

// manifestErr maps a manifest's problem to a pack_* reason: the version's
// shape, the ABI, or the manifest's own syntax (an invalid request).
func manifestErr(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "X.Y.Z"):
		return errs.Invalid(msg).Because("pack_version_invalid")
	case strings.Contains(msg, "ABI"):
		return errs.Invalid(msg).Because("pack_abi_unsupported")
	}

	return errs.Invalid(msg)
}

// authorize applies the area rule for a mutating door: stroppy/* is the
// platform admin's (the admin door, tenantID nil); a tenant package is
// its tenant's admins' (owner equal to the tenant's slug).
func (s *Service) authorize(ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, owner, what string) error {
	if owner == SharedOwner {
		return s.authorizeShared(ctx, actor, tenantID, what)
	}

	if tenantID == nil {
		return errs.Forbidden("a tenant package is managed through its tenant").Because("pack_scope_forbidden")
	}

	slug, role, err := s.access.RoleIn(ctx, actor, *tenantID)
	if err != nil {
		return err
	}

	if role != roleOwner && role != roleAdmin {
		return errs.Forbidden(what + " requires role admin").Because("requires_role_admin")
	}

	if slug != owner {
		forbidden := errs.Forbidden(fmt.Sprintf("the package owner %q is not this tenant (%s)", owner, slug))

		return forbidden.Because("pack_scope_forbidden")
	}

	return nil
}

// authorizeShared is the shared area's rule: through the admin door only,
// by the platform admin or a CI token (whose one and only right it is).
func (s *Service) authorizeShared(ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, what string) error {
	if tenantID != nil {
		return errs.Forbidden("the shared area is managed through the admin door").Because("pack_scope_forbidden")
	}

	admin, err := s.access.IsPlatformAdmin(ctx, actor)
	if err != nil {
		return err
	}

	ci, err := s.access.IsCIToken(ctx, actor)
	if err != nil {
		return err
	}

	if !admin && !ci {
		return errs.Forbidden(what + " stroppy/* requires the platform admin or a CI token").
			Because("platform_admin_required")
	}

	return nil
}

// store writes the blobs and the release row; the package row is
// ensured first.
func (s *Service) store(
	ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, owner, name string,
	manifest *Manifest, result *resolve.Result, test *abi.TestManifest,
) (Release, error) {
	release := Release{
		ID: uuid.New(), Owner: owner, Name: name, Version: manifest.Version, Prerelease: manifest.PreRelease(),
		ABI: manifest.ABI, Manifest: manifest, Test: test, Closure: pin(result.Closure),
		Files: map[string]FileInfo{},
	}

	digest, err := closureDigest(release.Closure)
	if err != nil {
		return Release{}, errs.Wrap(errs.CodeInternal, "closure", err)
	}

	release.ClosureSHA256 = digest

	if actor.UserID != uuid.Nil {
		creator := actor.UserID
		release.CreatedBy = &creator
	}

	pkgFiles := result.Closure[fmt.Sprintf("%s/%s@v%d", owner, name, majorOf(manifest.Version))]
	for _, file := range pkgFiles.Files {
		if err := s.blobs.Put(ctx, file.SHA256, file.Content); err != nil {
			return Release{}, errs.Wrap(errs.CodeInternal, "blobs", err)
		}

		release.Files[string(file.Path)] = FileInfo{SHA256: file.SHA256, Size: int64(len(file.Content))}
	}

	release.Title, release.About, err = facesOf(manifest, pkgFiles.Files)
	if err != nil {
		return Release{}, errs.Wrap(errs.CodeInternal, "locales", err)
	}

	var ownerTenant *uuid.UUID
	if owner != SharedOwner {
		ownerTenant = tenantID
	}

	if err := s.repo.EnsurePackage(ctx, owner, name, manifest.Kind, ownerTenant); err != nil {
		return Release{}, err
	}

	if err := s.repo.PutRelease(ctx, release); err != nil {
		return Release{}, err
	}

	return release, nil
}

// facesOf are the release's title and what it says about itself, by language,
// as its own texts word them.
func facesOf(manifest *Manifest, files map[string]host.File) (map[string]string, map[string]string, error) {
	title, about := map[string]string{}, map[string]string{}
	if manifest.Locales == "" {
		return title, about, nil
	}

	for _, lang := range check.Languages() {
		file, ok := files[manifest.Locales+"/"+lang+".json"]
		if !ok {
			continue
		}

		var texts map[string]string
		if err := json.Unmarshal(file.Content, &texts); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", file.Path, err)
		}

		if text := texts[check.TextTitle]; text != "" {
			title[lang] = text
		}

		if text := texts[check.TextAbout]; text != "" {
			about[lang] = text
		}
	}

	return title, about, nil
}

// pin is a closure without content: versions and files by hash.
func pin(closure host.Closure) map[string]PinnedModule {
	out := make(map[string]PinnedModule, len(closure))
	for addr, mod := range closure {
		pinned := PinnedModule{Version: mod.Version.String(), Files: map[string]FileInfo{}}
		for name, file := range mod.Files {
			pinned.Files[name] = FileInfo{SHA256: file.SHA256, Size: int64(len(file.Content))}
		}

		out[addr] = pinned
	}

	return out
}

func majorOf(ver string) int {
	if parsed, err := version.Parse(ver); err == nil {
		return parsed.Major
	}

	return 0
}

// record writes the audit entry; a failure is returned to be shown, not
// hidden: the mutation happened, the trail of it did not.
func (s *Service) record(
	ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, action string, release Release, details map[string]any,
) error {
	if s.audit == nil {
		return nil
	}

	entry := audit.Entry{
		TenantID: tenantID, Action: action,
		Target:  audit.Target{Kind: auditTarget, ID: release.Address(), Name: release.Address()},
		Details: details,
	}

	switch {
	case actor.UserID != uuid.Nil:
		entry.ActorKind, entry.ActorID, entry.ActorName = audit.ActorUser, actor.UserID.String(), actor.Email
	case actor.TokenID != uuid.Nil:
		entry.ActorKind, entry.ActorID, entry.ActorName = audit.ActorToken, actor.TokenID.String(), actor.TokenName
	default:
		entry.ActorKind = audit.ActorSystem
	}

	return s.audit.Record(ctx, entry)
}

// Resolve pins a package's latest release with its dependencies for a
// viewer, as a closure without content (run submission pins this, the
// interpreter fetches the blobs). extra are the preset's minimums: a
// named pre-release is the only way an rc enters a closure.
func (s *Service) Resolve(
	ctx context.Context, tenantID *uuid.UUID, pkg version.Module, extra map[string]string,
) (map[string]PinnedModule, error) {
	source := s.Source(tenantID)

	versions, err := source.Versions(ctx, pkg)
	if err != nil {
		return nil, errs.NotFound(pkg.Path()).Because("pack_not_found")
	}

	// The package itself: the latest release of its line, or the named rc.
	files, err := source.Files(ctx, pkg, pickSelf(versions, extra[pkg.String()]))
	if err != nil {
		return nil, errs.NotFound(err.Error()).Because("pack_not_found")
	}

	// Its own version is picked: the rest are the versions of its parts.
	parts := maps.Clone(extra)
	delete(parts, pkg.String())

	result, err := resolve.Resolve(ctx, source, pkg, files, parts)
	if err != nil {
		if errors.Is(err, resolve.ErrNotFound) {
			return nil, errs.NotFound(err.Error()).Because("pack_not_found")
		}

		return nil, errs.Invalid(err.Error())
	}

	return pin(result.Closure), nil
}

// pickSelf is the version the package itself resolves to: the newest
// release, or the rc the preset named for owner/name@vN.
func pickSelf(versions []version.Version, named string) version.Version {
	if want, err := version.Parse(named); err == nil {
		for _, candidate := range versions {
			if candidate == want {
				return candidate
			}
		}
	}

	var best version.Version

	found := false
	for _, candidate := range versions {
		if candidate.IsRelease() && (!found || best.Less(candidate)) {
			best, found = candidate, true
		}
	}

	return best
}

// ClosureFiles reads a pinned closure's contents by hash for a run.
func (s *Service) ClosureFiles(ctx context.Context, pinned map[string]PinnedModule) (host.Closure, error) {
	closure := host.Closure{}

	for addr, mod := range pinned {
		files := map[string]host.File{}

		for name, info := range mod.Files {
			content, err := s.blobs.Open(ctx, info.SHA256)
			if err != nil {
				return nil, fmt.Errorf("%s/%s: %w", addr, name, err)
			}

			file, err := host.NewFile(name, content)
			if err != nil {
				return nil, err
			}

			if file.SHA256 != info.SHA256 {
				return nil, fmt.Errorf("%s/%s: %w", addr, name, ErrHashMismatch)
			}

			files[name] = file
		}

		parsed, err := version.ParseModule(addr)
		if err != nil {
			return nil, err
		}

		ver, err := version.Parse(mod.Version)
		if err != nil {
			return nil, err
		}

		closure.Put(parsed, ver, files)
	}

	return closure, nil
}

// Open reads an immutable asset whose hash was taken from an already authorized release.
func (s *Service) Open(ctx context.Context, sha string) ([]byte, error) {
	return s.blobs.Open(ctx, sha)
}

// ClosureDocument is what a run's interpreter fetches: the closure a digest
// names, with every file's content, under the viewer's area rule (the shared
// area and the tenant's own). The document is verified before it leaves —
// its digest, then every file's hash and size — the checks the run repeats.
func (s *Service) ClosureDocument(ctx context.Context, tenantID *uuid.UUID, sha string) (*spec.Closure, error) {
	release, ok, err := s.repo.ReleaseByClosure(ctx, tenantID, sha)
	if err != nil {
		return nil, err
	}

	if !ok || release.ClosureSHA256 != sha {
		return nil, errs.NotFound(sha).Because("closure_not_found")
	}

	files, err := s.ClosureFiles(ctx, release.Closure)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "closure files", err)
	}

	document := host.DocumentOf(files)

	digest, err := document.Digest()
	if err != nil || digest != sha {
		return nil, errs.Wrap(errs.CodeInternal, "closure digest",
			fmt.Errorf("%w: %s is %s", ErrClosureUnavailable, sha, digest))
	}

	if err := document.Verify(); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "closure verify", err)
	}

	return document, nil
}

// List is what a viewer sees: the shared area and, for a tenant, its own.
func (s *Service) List(ctx context.Context, tenantID *uuid.UUID) ([]Package, error) {
	return s.repo.Packages(ctx, tenantID)
}

// ListAll is every package of every area (the admin's listing).
func (s *Service) ListAll(ctx context.Context) ([]Package, error) { return s.repo.AllPackages(ctx) }

// Get is one package, if the viewer sees it.
func (s *Service) Get(ctx context.Context, tenantID *uuid.UUID, owner, name string) (Package, error) {
	pkg, ok, err := s.repo.Package(ctx, tenantID, owner, name)
	if err != nil {
		return Package{}, err
	}

	if !ok {
		return Package{}, errs.NotFound(owner + "/" + name).Because("pack_not_found")
	}

	return pkg, nil
}

// LatestRelease resolves a major line to its newest visible, non-yanked stable release.
func (s *Service) LatestRelease(ctx context.Context, tenantID *uuid.UUID, module version.Module) (Release, error) {
	latest, err := s.LatestVersion(ctx, tenantID, module)
	if err != nil {
		return Release{}, err
	}

	return s.ReleaseOf(ctx, tenantID, module.Owner, module.Name, latest)
}

// LatestVersion is the version LatestRelease resolves to, without reading
// the release.
func (s *Service) LatestVersion(ctx context.Context, tenantID *uuid.UUID, module version.Module) (string, error) {
	available, err := s.Source(tenantID).Versions(ctx, module)
	if errors.Is(err, resolve.ErrNotFound) {
		return "", errs.NotFound(module.String()).Because("pack_not_found")
	}

	if err != nil {
		return "", err
	}

	var best version.Version

	found := false
	for _, ver := range available {
		if ver.IsRelease() && (!found || best.Less(ver)) {
			best, found = ver, true
		}
	}

	if !found {
		return "", errs.NotFound(module.String()).Because("pack_not_found")
	}

	return best.String(), nil
}

// ReleaseOf is one version, if the viewer sees its package.
func (s *Service) ReleaseOf(ctx context.Context, tenantID *uuid.UUID, owner, name, ver string) (Release, error) {
	if ok, err := s.repo.Visible(ctx, tenantID, owner, name); err != nil {
		return Release{}, err
	} else if !ok {
		return Release{}, errs.NotFound(owner + "/" + name).Because("pack_not_found")
	}

	release, ok, err := s.repo.Release(ctx, owner, name, ver)
	if err != nil {
		return Release{}, err
	}

	if !ok {
		return Release{}, errs.NotFound(owner + "/" + name + "@" + ver).Because("pack_not_found")
	}

	return release, nil
}

// Pinned is a release a closure pins: visible to whoever reads the
// release that pins it, which was authorized when it was published.
func (s *Service) Pinned(ctx context.Context, owner, name, ver string) (Release, error) {
	release, ok, err := s.repo.Release(ctx, owner, name, ver)
	if err != nil {
		return Release{}, err
	}

	if !ok {
		return Release{}, errs.NotFound(owner + "/" + name + "@" + ver).Because("pack_not_found")
	}

	return release, nil
}

// Yank withdraws a version from resolution with a reason; pinned runs
// keep working. Role admin+ (the shared area: the platform admin).
func (s *Service) Yank(
	ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, owner, name, ver, reason string,
) (Release, error) {
	if err := s.authorize(ctx, actor, tenantID, owner, "yanking"); err != nil {
		return Release{}, err
	}

	release, ok, err := s.repo.Release(ctx, owner, name, ver)
	if err != nil {
		return Release{}, err
	}

	if !ok {
		return Release{}, errs.NotFound(owner + "/" + name + "@" + ver).Because("pack_not_found")
	}

	if release.Yanked() {
		return Release{}, errs.Conflict("already yanked").Because("pack_yanked")
	}

	done, err := s.repo.Yank(ctx, owner, name, ver, reason)
	if err != nil {
		return Release{}, err
	}

	if !done {
		return Release{}, errs.Conflict("already yanked").Because("pack_yanked")
	}

	now := time.Now()

	release.YankedAt, release.YankReason = &now, reason
	if err := s.record(ctx, actor, tenantID, "pack.yank", release, map[string]any{"reason": reason}); err != nil {
		return release, fmt.Errorf("yanked %s, but the audit entry failed: %w", release.Address(), err)
	}

	return release, nil
}

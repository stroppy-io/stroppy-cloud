// Package packages is the registry domain (§5): two areas (the shared
// stroppy/* and a tenant's own), immutable releases and X.Y.Z-rc.N
// pre-releases, resolution by MVS into a pinned closure, publication
// (resolve, evaluate, check, test, store), yank. The domain knows the
// rules; storage, the executor and the audit are ports.
package packages

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/path"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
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
	Tests      []*abi.TestManifest
	Files      map[string]FileInfo
	Closure    map[string]PinnedModule
	CreatedBy  *uuid.UUID
	CreatedAt  time.Time
	YankedAt   *time.Time
	YankReason string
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

// Package is a package with its versions, newest first.
type Package struct {
	Owner    string
	Name     string
	Scope    Scope
	Latest   string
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
	EnsurePackage(ctx context.Context, owner, name string, tenantID *uuid.UUID) error
	Package(ctx context.Context, tenantID *uuid.UUID, owner, name string) (Package, bool, error)
	Packages(ctx context.Context, tenantID *uuid.UUID) ([]Package, error)
	// AllPackages is the admin's listing: every area.
	AllPackages(ctx context.Context) ([]Package, error)
	PutRelease(ctx context.Context, r Release) error
	Release(ctx context.Context, owner, name, ver string) (Release, bool, error)
	Releases(ctx context.Context, owner, name string) ([]Release, error)
	Yank(ctx context.Context, owner, name, ver, reason string) (bool, error)
}

// ErrPublished is a unique violation on (owner, name, version): the
// version is immutable and already there.
var ErrPublished = errors.New("already published")

// Blobs is the content store by sha256.
type Blobs interface {
	Put(ctx context.Context, sha string, content []byte) error
	Open(ctx context.Context, sha string) ([]byte, error)
}

// Executor runs the Starlark host outside this process.
type Executor interface {
	// Evaluate runs the publish-time pass over the closure.
	Evaluate(ctx context.Context, closure host.Closure, pkg version.Module) (*host.EvalResult, error)
	// Test runs the package's *_test.star.
	Test(ctx context.Context, closure host.Closure, pkg version.Module) (*host.TestResult, error)
}

// Access resolves the caller's role in a tenant and the platform admin flag.
type Access interface {
	RoleIn(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (slug, role string, err error)
	IsPlatformAdmin(ctx context.Context, actor auth.Actor) (bool, error)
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

// Source is the registry as a resolve.Source for one viewer: nil sees the
// shared area alone, a tenant sees it and its own packages. Every other
// name is not found: isolation on every resolve.
func (s *Service) Source(tenantID *uuid.UUID) resolve.Source {
	return &viewer{s: s, tenantID: tenantID}
}

type viewer struct {
	s        *Service
	tenantID *uuid.UUID
}

// sees reports whether the viewer may read the owner's packages.
func (v *viewer) sees(ctx context.Context, owner, name string) (bool, error) {
	if owner == SharedOwner {
		return true, nil
	}
	if v.tenantID == nil {
		return false, nil
	}
	_, ok, err := v.s.repo.Package(ctx, v.tenantID, owner, name)
	return ok, err
}

func (v *viewer) Versions(ctx context.Context, mod version.Module) ([]version.Version, error) {
	if ok, err := v.sees(ctx, mod.Owner, mod.Name); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("%s: %w", mod, resolve.ErrNotFound)
	}
	releases, err := v.s.repo.Releases(ctx, mod.Owner, mod.Name)
	if err != nil {
		return nil, err
	}
	out := make([]version.Version, 0, len(releases))
	for _, r := range releases {
		if r.Yanked() {
			continue
		}
		ver, err := version.Parse(r.Version)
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

func (v *viewer) Files(ctx context.Context, mod version.Module, ver version.Version) (map[string]host.File, error) {
	if ok, err := v.sees(ctx, mod.Owner, mod.Name); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("%s: %w", mod, resolve.ErrNotFound)
	}
	r, ok, err := v.s.repo.Release(ctx, mod.Owner, mod.Name, ver.String())
	if err != nil {
		return nil, err
	}
	if !ok || r.Yanked() {
		return nil, fmt.Errorf("%s@%s: %w", mod, ver, resolve.ErrNotFound)
	}
	return v.s.contents(ctx, r.Files)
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
		f, err := host.NewFile(name, content)
		if err != nil {
			return nil, err
		}
		if f.SHA256 != info.SHA256 {
			return nil, fmt.Errorf("%s: blob %s does not match its hash", name, info.SHA256)
		}
		out[name] = f
	}
	return out, nil
}

// Publish runs the pipeline of §5 for a package's files: the manifest
// decides the area (stroppy/* is the platform admin's, through the admin
// door; a tenant package is its tenant's admins'), then resolve,
// evaluate, check, test, store. Nothing is stored unless everything
// passes. tenantID nil is the admin door.
func (s *Service) Publish(ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, files map[string]host.File) (*PublishOutcome, error) {
	for name, f := range files {
		if _, err := path.ParsePath(name); err != nil {
			return nil, errs.Invalid(fmt.Sprintf("%s: %v", name, err))
		}
		if string(f.Path) != name {
			nf, err := host.NewFile(name, f.Content)
			if err != nil {
				return nil, errs.Invalid(fmt.Sprintf("%s: %v", name, err))
			}
			files[name] = nf
		}
	}
	m, err := host.ReadManifest(files)
	if err != nil {
		return nil, manifestErr(err)
	}
	owner, name, _ := strings.Cut(m.Name, "/")
	if owner == "" || name == "" || strings.Contains(name, "/") {
		return &PublishOutcome{Error: "pack.star: name must be owner/name"}, nil
	}
	if err := s.authorize(ctx, actor, tenantID, owner, "publishing"); err != nil {
		return nil, err
	}
	ver, err := version.Parse(m.Version)
	if err != nil {
		return nil, errs.Invalid(fmt.Sprintf("pack.star: %v", err)).Because("pack_version_invalid")
	}
	if m.ABI < 1 || m.ABI > abi.ABI {
		return nil, errs.Invalid(fmt.Sprintf("pack %s requires abi %d, the core's is %d", m.Name, m.ABI, abi.ABI)).Because("pack_abi_unsupported")
	}
	pkg := version.Module{Owner: owner, Name: name, Major: ver.Major}
	if _, exists, err := s.repo.Release(ctx, owner, name, m.Version); err != nil {
		return nil, err
	} else if exists {
		return nil, errs.Conflict(fmt.Sprintf("%s@%s is already published; a version is immutable", m.Name, m.Version)).Because("pack_already_published")
	}
	res, err := resolve.Resolve(ctx, s.Source(tenantID), pkg, files, nil)
	if err != nil {
		if errors.Is(err, resolve.ErrNotFound) {
			return nil, errs.NotFound(err.Error()).Because("pack_not_found")
		}
		return &PublishOutcome{Error: err.Error()}, nil
	}
	out := &PublishOutcome{}
	eval, err := s.exec.Evaluate(ctx, res.Closure, pkg)
	if err != nil {
		return nil, errs.Wrap(errs.CodeUnavailable, "executor", err)
	}
	out.Diagnostics = eval.Diagnostics
	if check.HasErrors(eval.Diagnostics) {
		out.Error = "the publication checks failed"
		return out, nil
	}
	tests, err := s.exec.Test(ctx, res.Closure, pkg)
	if err != nil {
		return nil, errs.Wrap(errs.CodeUnavailable, "executor", err)
	}
	out.Tests = tests.Tests
	out.Diagnostics = append(out.Diagnostics, tests.Diagnostics...)
	failed := len(tests.Diagnostics) > 0
	for _, tc := range tests.Tests {
		if tc.OK {
			continue
		}
		failed = true
		out.Diagnostics = append(out.Diagnostics, check.Diagnostic{Severity: check.SevError, Code: check.CodeTestFailed, File: tc.File, Line: tc.Line, Message: fmt.Sprintf("%s: %s", tc.Name, tc.Error)})
	}
	if failed {
		out.Error = "the package's tests failed"
		return out, nil
	}
	r, err := s.store(ctx, actor, tenantID, owner, name, m, res, eval)
	if err != nil {
		if errors.Is(err, ErrPublished) {
			return nil, errs.Conflict(fmt.Sprintf("%s@%s is already published", m.Name, m.Version)).Because("pack_already_published")
		}
		return nil, err
	}
	if err := s.record(ctx, actor, tenantID, "pack.publish", r, map[string]any{"version": r.Version}); err != nil {
		out.Diagnostics = append(out.Diagnostics, check.Diagnostic{Severity: check.SevWarning, Code: check.CodeEvalFailed, File: host.PackFile, Message: "published, but the audit entry failed: " + err.Error()})
	}
	out.OK = true
	out.Address = r.Address()
	return out, nil
}

// manifestErr maps a pack.star problem to a pack_* reason: the version's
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
		if tenantID != nil {
			return errs.Forbidden("the shared area is managed through the admin door").Because("pack_scope_forbidden")
		}
		admin, err := s.access.IsPlatformAdmin(ctx, actor)
		if err != nil {
			return err
		}
		if !admin {
			return errs.Forbidden(what + " stroppy/* requires the platform admin").Because("platform_admin_required")
		}
		return nil
	}
	if tenantID == nil {
		return errs.Forbidden("a tenant package is managed through its tenant").Because("pack_scope_forbidden")
	}
	slug, role, err := s.access.RoleIn(ctx, actor, *tenantID)
	if err != nil {
		return err
	}
	if role != "owner" && role != "admin" {
		return errs.Forbidden(what + " requires role admin").Because("requires_role_admin")
	}
	if slug != owner {
		return errs.Forbidden(fmt.Sprintf("the package owner %q is not this tenant (%s)", owner, slug)).Because("pack_scope_forbidden")
	}
	return nil
}

// store writes the blobs and the release row; the package row is
// ensured first.
func (s *Service) store(ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, owner, name string, m *Manifest, res *resolve.Result, eval *host.EvalResult) (Release, error) {
	pkgFiles := res.Closure[fmt.Sprintf("%s/%s@v%d", owner, name, majorOf(m.Version))]
	files := map[string]FileInfo{}
	for _, f := range pkgFiles.Files {
		if err := s.blobs.Put(ctx, f.SHA256, f.Content); err != nil {
			return Release{}, errs.Wrap(errs.CodeInternal, "blobs", err)
		}
		files[string(f.Path)] = FileInfo{SHA256: f.SHA256, Size: int64(len(f.Content))}
	}
	closure := pin(res.Closure)
	var creator *uuid.UUID
	if actor.UserID != uuid.Nil {
		id := actor.UserID
		creator = &id
	}
	r := Release{
		ID: uuid.New(), Owner: owner, Name: name, Version: m.Version, Prerelease: m.PreRelease(), ABI: m.ABI,
		Manifest: m, Tests: eval.Tests, Files: files, Closure: closure, CreatedBy: creator,
	}
	var owner0 *uuid.UUID
	if owner != SharedOwner {
		owner0 = tenantID
	}
	if err := s.repo.EnsurePackage(ctx, owner, name, owner0); err != nil {
		return Release{}, err
	}
	if err := s.repo.PutRelease(ctx, r); err != nil {
		return Release{}, err
	}
	return r, nil
}

// pin is a closure without content: versions and files by hash.
func pin(c host.Closure) map[string]PinnedModule {
	out := make(map[string]PinnedModule, len(c))
	for addr, mod := range c {
		pm := PinnedModule{Version: mod.Version.String(), Files: map[string]FileInfo{}}
		for name, f := range mod.Files {
			pm.Files[name] = FileInfo{SHA256: f.SHA256, Size: int64(len(f.Content))}
		}
		out[addr] = pm
	}
	return out
}

func majorOf(v string) int {
	if p, err := version.Parse(v); err == nil {
		return p.Major
	}
	return 0
}

// record writes the audit entry; a failure is returned to be shown, not
// hidden: the mutation happened, the trail of it did not.
func (s *Service) record(ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, action string, r Release, details map[string]any) error {
	if s.audit == nil {
		return nil
	}
	e := audit.Entry{TenantID: tenantID, Action: action, Target: audit.Target{Kind: "package", ID: r.Address(), Name: r.Address()}, Details: details}
	switch {
	case actor.UserID != uuid.Nil:
		e.ActorKind, e.ActorID, e.ActorName = audit.ActorUser, actor.UserID.String(), actor.Email
	case actor.TokenID != uuid.Nil:
		e.ActorKind, e.ActorID = audit.ActorToken, actor.TokenID.String()
	default:
		e.ActorKind = audit.ActorSystem
	}
	return s.audit.Record(ctx, e)
}

// Resolve pins a package's latest release with its dependencies for a
// viewer, as a closure without content (run submission pins this, the
// interpreter fetches the blobs). extra are the preset's minimums: a
// named pre-release is the only way an rc enters a closure.
func (s *Service) Resolve(ctx context.Context, tenantID *uuid.UUID, pkg version.Module, extra map[string]string) (map[string]PinnedModule, error) {
	src := s.Source(tenantID)
	vers, err := src.Versions(ctx, pkg)
	if err != nil {
		return nil, errs.NotFound(pkg.Path()).Because("pack_not_found")
	}
	// The package itself: the latest release of its line, or the named rc.
	files, err := src.Files(ctx, pkg, pickSelf(vers, extra[fmt.Sprintf("%s@v%d", pkg.Path(), pkg.Major)]))
	if err != nil {
		return nil, errs.NotFound(err.Error()).Because("pack_not_found")
	}
	res, err := resolve.Resolve(ctx, src, pkg, files, extra)
	if err != nil {
		if errors.Is(err, resolve.ErrNotFound) {
			return nil, errs.NotFound(err.Error()).Because("pack_not_found")
		}
		return nil, errs.Invalid(err.Error())
	}
	return pin(res.Closure), nil
}

// pickSelf is the version the package itself resolves to: the newest
// release, or the rc the preset named for owner/name@vN.
func pickSelf(vers []version.Version, named string) version.Version {
	if named != "" {
		want, err := version.Parse(named)
		if err == nil {
			for _, v := range vers {
				if v == want {
					return v
				}
			}
		}
	}
	var best version.Version
	found := false
	for _, v := range vers {
		if v.IsRelease() && (!found || best.Less(v)) {
			best, found = v, true
		}
	}
	return best
}

// ClosureFiles reads a pinned closure's contents by hash for a run.
func (s *Service) ClosureFiles(ctx context.Context, pinned map[string]PinnedModule) (host.Closure, error) {
	c := host.Closure{}
	for addr, pm := range pinned {
		files := map[string]host.File{}
		for name, info := range pm.Files {
			content, err := s.blobs.Open(ctx, info.SHA256)
			if err != nil {
				return nil, fmt.Errorf("%s/%s: %w", addr, name, err)
			}
			f, err := host.NewFile(name, content)
			if err != nil {
				return nil, err
			}
			if f.SHA256 != info.SHA256 {
				return nil, fmt.Errorf("%s/%s: blob does not match its hash", addr, name)
			}
			files[name] = f
		}
		mod, err := version.ParseModule(addr)
		if err != nil {
			return nil, err
		}
		ver, err := version.Parse(pm.Version)
		if err != nil {
			return nil, err
		}
		c.Put(mod, ver, files)
	}
	return c, nil
}

// List is what a viewer sees: the shared area and, for a tenant, its own.
func (s *Service) List(ctx context.Context, tenantID *uuid.UUID) ([]Package, error) {
	return s.repo.Packages(ctx, tenantID)
}

// Get is one package, if the viewer sees it.
// ListAll is every package of every area (the admin's listing).
func (s *Service) ListAll(ctx context.Context) ([]Package, error) { return s.repo.AllPackages(ctx) }

func (s *Service) Get(ctx context.Context, tenantID *uuid.UUID, owner, name string) (Package, error) {
	p, ok, err := s.repo.Package(ctx, tenantID, owner, name)
	if err != nil {
		return Package{}, err
	}
	if !ok {
		return Package{}, errs.NotFound(owner + "/" + name).Because("pack_not_found")
	}
	return p, nil
}

// ReleaseOf is one version, if the viewer sees its package.
func (s *Service) ReleaseOf(ctx context.Context, tenantID *uuid.UUID, owner, name, ver string) (Release, error) {
	if _, ok, err := s.repo.Package(ctx, tenantID, owner, name); err != nil {
		return Release{}, err
	} else if !ok {
		return Release{}, errs.NotFound(owner + "/" + name).Because("pack_not_found")
	}
	r, ok, err := s.repo.Release(ctx, owner, name, ver)
	if err != nil {
		return Release{}, err
	}
	if !ok {
		return Release{}, errs.NotFound(owner + "/" + name + "@" + ver).Because("pack_not_found")
	}
	return r, nil
}

// Yank withdraws a version from resolution with a reason; pinned runs
// keep working. Role admin+ (the shared area: the platform admin).
func (s *Service) Yank(ctx context.Context, actor auth.Actor, tenantID *uuid.UUID, owner, name, ver, reason string) (Release, error) {
	if err := s.authorize(ctx, actor, tenantID, owner, "yanking"); err != nil {
		return Release{}, err
	}
	r, ok, err := s.repo.Release(ctx, owner, name, ver)
	if err != nil {
		return Release{}, err
	}
	if !ok {
		return Release{}, errs.NotFound(owner + "/" + name + "@" + ver).Because("pack_not_found")
	}
	if r.Yanked() {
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
	r.YankedAt, r.YankReason = &now, reason
	if err := s.record(ctx, actor, tenantID, "pack.yank", r, map[string]any{"reason": reason}); err != nil {
		return r, fmt.Errorf("yanked %s, but the audit entry failed: %w", r.Address(), err)
	}
	return r, nil
}

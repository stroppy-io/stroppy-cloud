package packages

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	packexec "github.com/stroppy-io/stroppy-cloud/pipelines/pack/exec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// memory doubles of the ports.
type memRepo struct {
	packages map[string]Package
	releases map[string]Release
	tenants  map[string]*uuid.UUID // package key -> owning tenant
}

func newRepo() *memRepo {
	return &memRepo{packages: map[string]Package{}, releases: map[string]Release{}, tenants: map[string]*uuid.UUID{}}
}

func key(owner, name string) string { return owner + "/" + name }

func (m *memRepo) EnsurePackage(_ context.Context, owner, name string, tenantID *uuid.UUID) error {
	k := key(owner, name)
	if _, ok := m.packages[k]; ok {
		return nil
	}
	scope := ScopeShared
	if tenantID != nil {
		scope = ScopeTenant
		id := *tenantID
		m.tenants[k] = &id
	}
	m.packages[k] = Package{Owner: owner, Name: name, Scope: scope}
	return nil
}

func (m *memRepo) Package(_ context.Context, tenantID *uuid.UUID, owner, name string) (Package, bool, error) {
	p, ok := m.packages[key(owner, name)]
	if !ok {
		return Package{}, false, nil
	}
	if p.Scope == ScopeTenant && (tenantID == nil || m.tenants[key(owner, name)] == nil || *tenantID != *m.tenants[key(owner, name)]) {
		return Package{}, false, nil
	}
	return p, true, nil
}

func (m *memRepo) Packages(_ context.Context, tenantID *uuid.UUID) ([]Package, error) {
	var out []Package
	for _, p := range m.packages {
		owner0 := m.tenants[key(p.Owner, p.Name)]
		if p.Scope == ScopeShared || (tenantID != nil && owner0 != nil && *tenantID == *owner0) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memRepo) AllPackages(ctx context.Context) ([]Package, error) {
	var out []Package
	for _, p := range m.packages {
		out = append(out, p)
	}
	return out, nil
}

func (m *memRepo) PutRelease(_ context.Context, r Release) error {
	k := r.Address()
	if _, ok := m.releases[k]; ok {
		return ErrPublished
	}
	m.releases[k] = r
	return nil
}

func (m *memRepo) Release(_ context.Context, owner, name, ver string) (Release, bool, error) {
	r, ok := m.releases[owner+"/"+name+"@"+ver]
	return r, ok, nil
}

func (m *memRepo) ReleaseByClosure(_ context.Context, tenantID *uuid.UUID, sha string) (Release, bool, error) {
	for _, r := range m.releases {
		if sha == "" || r.ClosureSHA256 != sha {
			continue
		}
		pkg := m.packages[key(r.Owner, r.Name)]
		if pkg.Scope == ScopeTenant && (tenantID == nil || m.tenants[key(r.Owner, r.Name)] == nil || *tenantID != *m.tenants[key(r.Owner, r.Name)]) {
			return Release{}, false, nil
		}
		return r, true, nil
	}
	return Release{}, false, nil
}

func (m *memRepo) Versions(_ context.Context, owner, name string) ([]VersionSummary, error) {
	var out []VersionSummary
	for _, r := range m.releases {
		if r.Owner == owner && r.Name == name {
			out = append(out, VersionSummary{Version: r.Version, Yanked: r.Yanked()})
		}
	}
	return out, nil
}

func (m *memRepo) Visible(ctx context.Context, tenantID *uuid.UUID, owner, name string) (bool, error) {
	_, ok, err := m.Package(ctx, tenantID, owner, name)
	return ok, err
}

func (m *memRepo) Yank(_ context.Context, owner, name, ver, reason string) (bool, error) {
	k := owner + "/" + name + "@" + ver
	r, ok := m.releases[k]
	if !ok || r.Yanked() {
		return false, nil
	}
	now := time.Now()
	r.YankReason, r.YankedAt = reason, &now
	m.releases[k] = r
	return true, nil
}

type memBlobs struct{ blobs map[string][]byte }

func (m *memBlobs) Put(_ context.Context, sha string, content []byte) error {
	if m.blobs == nil {
		m.blobs = map[string][]byte{}
	}
	m.blobs[sha] = content
	return nil
}

func (m *memBlobs) Open(_ context.Context, sha string) ([]byte, error) {
	if c, ok := m.blobs[sha]; ok {
		return c, nil
	}
	return nil, errors.New("blob not found")
}

// fakeExec runs the real host in-process.
type fakeExec struct{ host *host.Host }

func (f *fakeExec) Evaluate(ctx context.Context, c host.Closure, pkg version.Module) (*host.EvalResult, error) {
	return f.host.Evaluate(ctx, c, pkg)
}

func (f *fakeExec) Test(
	ctx context.Context, c host.Closure, pkg version.Module, selection host.Selection,
) (*host.TestResult, error) {
	return f.host.TestPackage(ctx, c, pkg, "", selection)
}

type memAccess struct {
	admin bool
	roles map[uuid.UUID]string // tenant -> role; its slug is the owner name
}

func (a *memAccess) RoleIn(_ context.Context, actor auth.Actor, tenantID uuid.UUID) (string, string, error) {
	// A token is confined to its tenant: a CI token (no tenant) is a
	// member of none.
	if actor.IsAPIToken() && actor.TokenTenant != tenantID {
		return "", "viewer", nil
	}
	if role, ok := a.roles[tenantID]; ok {
		return slugOf[tenantID], role, nil
	}
	return "", "viewer", nil
}

func (a *memAccess) IsPlatformAdmin(context.Context, auth.Actor) (bool, error) { return a.admin, nil }

func (a *memAccess) IsCIToken(_ context.Context, actor auth.Actor) (bool, error) {
	return actor.TokenRole == "ci", nil
}

// slugOf names each known tenant by its slug.
var slugOf = map[uuid.UUID]string{acme: "acme", uuid.MustParse("22222222-2222-2222-2222-222222222222"): "other"}

type memAudit struct{ entries []audit.Entry }

func (m *memAudit) Record(_ context.Context, e audit.Entry) error {
	m.entries = append(m.entries, e)
	return nil
}

const (
	stdPack = `pack(name = "stroppy/std", version = "0.12.0", abi = 1, exports = ["stroppy.star"])`
	stdSrc  = `feature = 1`
)

const xSrc = `
load("stroppy/std@v0/stroppy.star", "feature")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run")
tps = measure("tps", unit = "reqps", better = "higher")
def stand(i, env):
    return [role("db", count = feature)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], run = run)
`

const xTestSrc = `
load("@testing", "t")
load("x.star", "x")
def test_ok():
    t.eq(x.key, "x")
`

var xLocales = map[string]string{
	"en": `{"tests.x":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t"}`,
	"ru": `{"tests.x":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t"}`,
}

// fixtureTestSrc is a test that reads a fixture of the package's tests.
const fixtureTestSrc = `
load("@testing", "t")
load("x.star", "x")
def test_reads_a_fixture():
    st = t.stand(x)
    ctx = t.fake_ctx(files = {"/ws/out/report.json": "testdata/report.json"})
    read = ctx.file.read(st.db.first(), "/ws/out/report.json")
    t.eq(read.ok, True)
    t.eq(read.text, "{}")
`

func hf(tb testing.TB, name, content string) host.File {
	tb.Helper()

	hf, err := host.NewFile(name, []byte(content))
	require.NoError(tb, err)

	return hf
}

func filesOf(tb testing.TB, m map[string]string) map[string]host.File {
	tb.Helper()

	out := map[string]host.File{}
	for k, v := range m {
		out[k] = hf(tb, k, v)
	}
	return out
}

func xFiles(tb testing.TB, testFile string) map[string]host.File {
	tb.Helper()

	return filesOf(tb, map[string]string{
		"pack.star": `pack(name = "acme/x", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")`,
		"x.star":    xSrc, "x_test.star": testFile, "locales/en.json": xLocales["en"], "locales/ru.json": xLocales["ru"],
	})
}

var acme = uuid.MustParse("11111111-1111-1111-1111-111111111111")

// harness is a registry under test with its in-memory ports.
type harness struct {
	svc      *Service
	repo     *memRepo
	blobs    *memBlobs
	auditLog *memAudit
}

func setup(t *testing.T, testFile string) *harness {
	t.Helper()
	repo, blobs, auditLog := newRepo(), &memBlobs{}, &memAudit{}
	s := NewService(repo, blobs, &fakeExec{host: host.New(nil, host.DefaultLimits(), nil)}, &memAccess{admin: true, roles: map[uuid.UUID]string{acme: "admin"}}, auditLog)
	// std is published in the shared area.
	std, _ := version.ParseModule("stroppy/std@v0")
	require.NoError(t, repo.EnsurePackage(context.Background(), "stroppy", "std", nil))
	for _, c := range []string{stdPack, stdSrc} {
		require.NoError(t, s.blobs.Put(context.Background(), hf(t, "s", c).SHA256, []byte(c)))
	}
	repo.releases["stroppy/std@0.12.0"] = Release{ID: uuid.New(), Owner: "stroppy", Name: "std", Version: "0.12.0", ABI: 1, Manifest: &Manifest{Name: "stroppy/std", Version: "0.12.0", ABI: 1}, Files: map[string]FileInfo{"pack.star": {SHA256: hf(t, "s", stdPack).SHA256, Size: int64(len(stdPack))}, "stroppy.star": {SHA256: hf(t, "s", stdSrc).SHA256, Size: int64(len(stdSrc))}}, Closure: map[string]PinnedModule{}}
	_ = std
	return &harness{svc: s, repo: repo, blobs: blobs, auditLog: auditLog}
}

func TestPublishTenantPackage(t *testing.T) {
	t.Parallel()
	h := setup(t, xTestSrc)
	s, repo, blobs, auditLog := h.svc, h.repo, h.blobs, h.auditLog
	actor := auth.Actor{UserID: uuid.New(), Email: "a@acme"}
	out, err := s.Publish(context.Background(), actor, &acme, xFiles(t, xTestSrc))
	require.NoError(t, err)
	require.True(t, out.OK, "%+v", out)
	require.Equal(t, "acme/x@0.1.0", out.Address)
	require.Len(t, out.Tests, 1)
	r, ok, err := repo.Release(context.Background(), "acme", "x", "0.1.0")
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, r.Files, 5)
	require.Equal(t, "0.12.0", r.Closure["stroppy/std@v0"].Version)
	require.Len(t, r.Tests, 1)
	require.Equal(t, "acme/x@0.1.0/x.star", r.Tests[0].Module)
	require.Equal(t, ScopeTenant, repo.packages["acme/x"].Scope)
	for _, fi := range r.Files {
		require.Contains(t, blobs.blobs, fi.SHA256)
	}
	require.Len(t, auditLog.entries, 1)
	require.Equal(t, "pack.publish", auditLog.entries[0].Action)

	// Immutable: the same version again is a conflict.
	_, err = s.Publish(context.Background(), actor, &acme, xFiles(t, xTestSrc))
	var de *errs.Error
	require.ErrorAs(t, err, &de)
	require.ErrorAs(t, err, &de)
	require.Equal(t, errs.CodeConflict, de.Code)
	require.Equal(t, "pack_already_published", de.Reason)

	// An rc of the same line publishes beside the release.
	rc := xFiles(t, xTestSrc)
	rc["pack.star"] = hf(t, "pack.star", `pack(name = "acme/x", version = "0.1.1-rc.1", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")`)
	out, err = s.Publish(context.Background(), actor, &acme, rc)
	require.NoError(t, err)
	require.True(t, out.OK)
	require.True(t, repo.releases["acme/x@0.1.1-rc.1"].Prerelease)
}

// A release stores the module, never the fixtures of its tests: a closure
// travels to a run as one result of an activity, and the golden reports a
// package's tests read made one of 33 MB where the engine takes two. A
// closure no run could receive is refused here, and nothing is stored.
func TestPublishStoresTheModuleWithoutFixtures(t *testing.T) {
	t.Parallel()
	h := setup(t, xTestSrc)
	ctx := context.Background()
	actor := auth.Actor{UserID: uuid.New(), Email: "a@acme"}

	// The package's test reads the fixture: it is among the files the tests
	// run over, and none of it is the release's.
	files := xFiles(t, fixtureTestSrc)
	files["testdata/report.json"] = hf(t, "testdata/report.json", "{}")

	out, err := h.svc.Publish(ctx, actor, &acme, files)
	require.NoError(t, err)
	require.True(t, out.OK, "%+v", out)
	require.Len(t, out.Tests, 1)
	require.True(t, out.Tests[0].OK, "%+v", out.Tests[0])

	release, ok, err := h.repo.Release(ctx, "acme", "x", "0.1.0")
	require.NoError(t, err)
	require.True(t, ok)
	require.NotContains(t, release.Files, "testdata/report.json")
	require.Len(t, release.Files, 5)

	// The next version's module is too large to travel: the publish says
	// so with its size, and stores none of it.
	big := xFiles(t, xTestSrc)
	big["pack.star"] = hf(t, "pack.star", strings.Replace(
		`pack(name = "acme/x", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")`,
		"0.1.0", "0.2.0", 1))
	big["data/big.bin"] = hf(t, "data/big.bin", strings.Repeat("x", spec.MaxClosureBytes))

	before := len(h.blobs.blobs)

	out, err = h.svc.Publish(ctx, actor, &acme, big)
	require.NoError(t, err)
	require.False(t, out.OK, "%+v", out)

	found := false
	for _, diag := range out.Diagnostics {
		found = found || diag.Code == check.CodeClosureTooLarge && diag.Params["limit"] == strconv.Itoa(spec.MaxClosureBytes)
	}
	require.True(t, found, "%+v", out.Diagnostics)

	_, stored, err := h.repo.Release(ctx, "acme", "x", "0.2.0")
	require.NoError(t, err)
	require.False(t, stored)
	require.Len(t, h.blobs.blobs, before)
}

func TestPublishRejects(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		mutate   func(files map[string]host.File)
		actor    auth.Actor
		tenant   *uuid.UUID
		reason   string
		errMsg   string
		nonAdmin bool
	}{
		{"failing test", func(files map[string]host.File) {
			files["x_test.star"] = hf(t, "x_test.star", strings.Replace(xTestSrc, `t.eq(x.key, "x")`, `t.eq(x.key, "y")`, 1))
		}, auth.Actor{UserID: uuid.New()}, &acme, "", "tests failed", false},
		{"check failure", func(files map[string]host.File) {
			files["x.star"] = hf(t, "x.star", strings.Replace(xSrc, `steps = [s_run]`, `steps = []`, 1))
		}, auth.Actor{UserID: uuid.New()}, &acme, "", "checks failed", false},
		{"missing dep", func(files map[string]host.File) {
			files["pack.star"] = hf(t, "pack.star", `pack(name = "acme/x", version = "0.1.0", abi = 1, deps = {"nope/lib@v0": "1.0.0"}, exports = ["x.star"], locales = "locales")`)
		}, auth.Actor{UserID: uuid.New()}, &acme, "pack_not_found", "", false},
		{"bad abi", func(files map[string]host.File) {
			files["pack.star"] = hf(t, "pack.star", `pack(name = "acme/x", version = "0.1.0", abi = 99, exports = ["x.star"], locales = "locales")`)
		}, auth.Actor{UserID: uuid.New()}, &acme, "pack_abi_unsupported", "", false},
		{"bad version", func(files map[string]host.File) {
			files["pack.star"] = hf(t, "pack.star", `pack(name = "acme/x", version = "0.1", abi = 1, exports = ["x.star"], locales = "locales")`)
		}, auth.Actor{UserID: uuid.New()}, &acme, "pack_version_invalid", "", false},
		{"broken manifest", func(files map[string]host.File) {
			files["pack.star"] = hf(t, "pack.star", `pack(name = "acme/x", version = )`)
		}, auth.Actor{UserID: uuid.New()}, &acme, "invalid", "", false},
		{"shared needs admin", func(files map[string]host.File) {
			files["pack.star"] = hf(t, "pack.star", `pack(name = "stroppy/y", version = "0.1.0", abi = 1, exports = ["x.star"], locales = "locales")`)
		}, auth.Actor{UserID: uuid.New()}, nil, "platform_admin_required", "", true},
		{"tenant package through admin door", func(files map[string]host.File) {}, auth.Actor{UserID: uuid.New()}, nil, "pack_scope_forbidden", "", false},
		{"hostile path", func(files map[string]host.File) {
			files["../x.star"] = host.File{Path: "../x.star", Content: []byte("x = 1")}
		}, auth.Actor{UserID: uuid.New()}, &acme, "invalid", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := setup(t, xTestSrc)
			s, repo := h.svc, h.repo
			if tc.nonAdmin {
				s = NewService(repo, s.blobs, s.exec, &memAccess{admin: false}, nil)
			}
			files := xFiles(t, xTestSrc)
			tc.mutate(files)
			out, err := s.Publish(context.Background(), tc.actor, tc.tenant, files)
			if tc.reason != "" {
				require.Nil(t, out)
				var de *errs.Error
				require.ErrorAs(t, err, &de)
				if tc.reason == "invalid" {
					require.Equal(t, errs.CodeInvalid, de.Code)
				} else {
					require.Equal(t, tc.reason, de.Reason)
				}
			} else {
				require.NoError(t, err)
				require.False(t, out.OK)
				require.Contains(t, out.Error, tc.errMsg)
			}
			require.Empty(t, repo.releases["acme/x@0.1.0"])
			require.Empty(t, repo.releases["stroppy/y@0.1.0"])
		})
	}
}

// A CI token publishes and yanks in the shared scope and nowhere else.
func TestCITokenScope(t *testing.T) {
	t.Parallel()
	h := setup(t, xTestSrc)
	s, repo, auditLog := h.svc, h.repo, h.auditLog
	ci := auth.Actor{TokenID: uuid.New(), TokenRole: "ci", TokenName: "github-actions"}
	shared := xFiles(t, xTestSrc)
	shared["pack.star"] = hf(t, "pack.star", `pack(name = "stroppy/y", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")`)
	out, err := s.Publish(context.Background(), ci, nil, shared)
	require.NoError(t, err)
	require.True(t, out.OK, "%+v", out)
	require.Equal(t, "github-actions", auditLog.entries[0].ActorName)
	require.Equal(t, audit.ActorToken, auditLog.entries[0].ActorKind)
	_, err = s.Yank(context.Background(), ci, nil, "stroppy", "y", "0.1.0", "done")
	require.NoError(t, err)
	// Not a tenant admin, not a platform admin: tenant doors and the
	// admin listing refuse it.
	_, err = s.Publish(context.Background(), ci, &acme, xFiles(t, xTestSrc))
	require.ErrorAs(t, err, new(*errs.Error))
	_, err = s.Yank(context.Background(), ci, &acme, "stroppy", "std", "0.12.0", "nope")
	require.ErrorAs(t, err, new(*errs.Error))
	s = NewService(repo, s.blobs, s.exec, &memAccess{admin: false, roles: map[uuid.UUID]string{acme: "admin"}}, nil)
	_, err = s.Publish(context.Background(), ci, nil, shared)
	require.ErrorAs(t, err, new(*errs.Error))
	require.True(t, repo.releases["stroppy/y@0.1.0"].Yanked())
}

func TestPublishSharedAsAdmin(t *testing.T) {
	t.Parallel()
	h := setup(t, xTestSrc)
	s, repo := h.svc, h.repo
	files := xFiles(t, xTestSrc)
	files["pack.star"] = hf(t, "pack.star", `pack(name = "stroppy/y", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")`)
	out, err := s.Publish(context.Background(), auth.Actor{UserID: uuid.New()}, nil, files)
	require.NoError(t, err)
	require.True(t, out.OK, "%+v", out)
	require.Equal(t, ScopeShared, repo.packages["stroppy/y"].Scope)
	require.NotNil(t, repo.releases["stroppy/y@0.1.0"].CreatedBy)
}

// A tenant sees the shared area and its own; another tenant's package is
// not found on every read and every resolve.
func TestIsolation(t *testing.T) {
	t.Parallel()
	h := setup(t, xTestSrc)
	s, repo := h.svc, h.repo
	_, err := s.Publish(context.Background(), auth.Actor{UserID: uuid.New()}, &acme, xFiles(t, xTestSrc))
	require.NoError(t, err)
	other := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	list, err := s.List(context.Background(), &other)
	require.NoError(t, err)
	require.Len(t, list, 1) // std only
	list, err = s.List(context.Background(), &acme)
	require.NoError(t, err)
	require.Len(t, list, 2)
	_, err = s.Get(context.Background(), &other, "acme", "x")
	require.ErrorAs(t, err, new(*errs.Error))
	_, err = s.ReleaseOf(context.Background(), &other, "acme", "x", "0.1.0")
	require.ErrorAs(t, err, new(*errs.Error))
	x, _ := version.ParseModule("acme/x@v0")
	_, err = s.Resolve(context.Background(), &other, x, nil)
	require.ErrorAs(t, err, new(*errs.Error))
	closure, err := s.Resolve(context.Background(), &acme, x, nil)
	require.NoError(t, err)
	require.Equal(t, "0.1.0", closure["acme/x@v0"].Version)
	require.Equal(t, "0.12.0", closure["stroppy/std@v0"].Version)
	// A tenant package cannot be a dependency of the shared area.
	shared := xFiles(t, xTestSrc)
	shared["pack.star"] = hf(t, "pack.star", `pack(name = "stroppy/y", version = "0.1.0", abi = 1, deps = {"acme/x@v0": "0.1.0"}, exports = ["x.star"], locales = "locales")`)
	_, err = s.Publish(context.Background(), auth.Actor{UserID: uuid.New()}, nil, shared)
	var de *errs.Error
	require.ErrorAs(t, err, &de)
	_, err = s.Yank(context.Background(), auth.Actor{UserID: uuid.New()}, &other, "acme", "x", "0.1.0", "nope")
	require.ErrorAs(t, err, new(*errs.Error))
	require.False(t, repo.releases["acme/x@0.1.0"].Yanked())
}

func TestResolveYankAndNamedRC(t *testing.T) {
	t.Parallel()
	h := setup(t, xTestSrc)
	s := h.svc
	x, _ := version.ParseModule("acme/x@v0")
	_, err := s.Publish(context.Background(), auth.Actor{UserID: uuid.New()}, &acme, xFiles(t, xTestSrc))
	require.NoError(t, err)
	rc := xFiles(t, xTestSrc)
	rc["pack.star"] = hf(t, "pack.star", `pack(name = "acme/x", version = "0.2.0-rc.1", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")`)
	_, err = s.Publish(context.Background(), auth.Actor{UserID: uuid.New()}, &acme, rc)
	require.NoError(t, err)
	// @v0 resolves the latest release; the rc only when named.
	closure, err := s.Resolve(context.Background(), &acme, x, nil)
	require.NoError(t, err)
	require.Equal(t, "0.1.0", closure["acme/x@v0"].Version)
	closure, err = s.Resolve(context.Background(), &acme, x, map[string]string{"acme/x@v0": "0.2.0-rc.1"})
	require.NoError(t, err)
	require.Equal(t, "0.2.0-rc.1", closure["acme/x@v0"].Version)
	// Yank the release: resolves take the rc... no, the next release; the
	// pinned closure still loads.
	r, err := s.Yank(context.Background(), auth.Actor{UserID: uuid.New()}, &acme, "acme", "x", "0.1.0", "broken")
	require.NoError(t, err)
	require.True(t, r.Yanked())
	_, err = s.Resolve(context.Background(), &acme, x, nil)
	require.ErrorAs(t, err, new(*errs.Error))
	_, err = s.Yank(context.Background(), auth.Actor{UserID: uuid.New()}, &acme, "acme", "x", "0.1.0", "again")
	require.ErrorAs(t, err, new(*errs.Error))
	pinned := map[string]PinnedModule{"acme/x@v0": {Version: "0.1.0", Files: map[string]FileInfo{"x.star": {SHA256: hf(t, "x.star", xSrc).SHA256}}}}
	contents, err := s.ClosureFiles(context.Background(), pinned)
	require.NoError(t, err)
	require.Len(t, contents["acme/x@v0"].Files, 1)
	// A hash mismatch is refused.
	pinned["acme/x@v0"].Files["x.star"] = FileInfo{SHA256: hf(t, "x.star", "other").SHA256}
	_, err = s.ClosureFiles(context.Background(), pinned)
	require.Error(t, err)
}

func TestDiagnosticsOfAFailedTest(t *testing.T) {
	t.Parallel()
	h := setup(t, xTestSrc)
	s := h.svc
	files := xFiles(t, strings.Replace(xTestSrc, `t.eq(x.key, "x")`, `t.eq(x.key, "y")`, 1))
	out, err := s.Publish(context.Background(), auth.Actor{UserID: uuid.New()}, &acme, files)
	require.NoError(t, err)
	require.False(t, out.OK)
	var codes []string
	for _, d := range out.Diagnostics {
		codes = append(codes, d.Code)
	}
	require.Contains(t, codes, check.CodeTestFailed)
	require.Equal(t, "pack.star", files["pack.star"].Path.String())
}

// dyingExec is an executor whose worker the kernel killed for memory.
type dyingExec struct{}

func (d *dyingExec) Evaluate(context.Context, host.Closure, version.Module) (*host.EvalResult, error) {
	return nil, fmt.Errorf("%w: exit status 2", packexec.ErrWorkerDied)
}

func (d *dyingExec) Test(context.Context, host.Closure, version.Module, host.Selection) (*host.TestResult, error) {
	return nil, fmt.Errorf("%w: exit status 2", packexec.ErrWorkerDied)
}

// A worker killed for memory is a typed refusal of the package, not an
// outage: the publish ends with an evaluation_failed diagnostic.
func TestWorkerOutOfMemoryIsATypedRefusal(t *testing.T) {
	t.Parallel()
	base := setup(t, xTestSrc)
	svc := NewService(base.repo, base.blobs, &dyingExec{}, &memAccess{admin: true, roles: map[uuid.UUID]string{acme: "admin"}}, base.auditLog)

	out, err := svc.Publish(context.Background(), auth.Actor{UserID: uuid.New()}, &acme, xFiles(t, xTestSrc))
	require.NoError(t, err)
	require.False(t, out.OK)
	require.Contains(t, out.Error, "exceeded its memory")
	require.Len(t, out.Diagnostics, 1)
	require.Equal(t, check.CodeEvalFailed, out.Diagnostics[0].Code)
}

// A resolver verdict (not a missing module) is a typed refusal of the
// publish, never a nil outcome.
func TestResolveVerdictIsATypedRefusal(t *testing.T) {
	t.Parallel()
	base := setup(t, xTestSrc)
	// The registry's std names another package in its pack.star.
	bad := hf(t, "pack.star", strings.Replace(stdPack, `"stroppy/std"`, `"stroppy/other"`, 1))
	base.blobs.blobs[bad.SHA256] = bad.Content

	release := base.repo.releases["stroppy/std@0.12.0"]
	release.Files["pack.star"] = FileInfo{SHA256: bad.SHA256, Size: int64(len(bad.Content))}
	base.repo.releases["stroppy/std@0.12.0"] = release

	out, err := base.svc.Publish(context.Background(), auth.Actor{UserID: uuid.New()}, &acme, xFiles(t, xTestSrc))
	require.Error(t, err)
	require.Nil(t, out)
	require.ErrorContains(t, err, "pack.star names")

	var refusal *errs.Error
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, errs.CodeInvalid, refusal.Code)
	require.Equal(t, "pack_not_resolvable", refusal.Reason)
}

// Check is the editor's live pass: the publication checks over the files
// as held, nothing stored; the tests only when asked.
func TestCheckStoresNothing(t *testing.T) {
	t.Parallel()
	base := setup(t, xTestSrc)

	out, err := base.svc.Check(context.Background(), &acme, xFiles(t, xTestSrc), false, nil)
	require.NoError(t, err)
	require.True(t, out.OK, "%+v", out)
	require.Empty(t, out.Tests)
	_, stored, err := base.repo.Release(context.Background(), "acme", "x", "0.1.0")
	require.NoError(t, err)
	require.False(t, stored, "check must not publish")

	out, err = base.svc.Check(context.Background(), &acme, xFiles(t, xTestSrc), true, nil)
	require.NoError(t, err)
	require.True(t, out.OK, "%+v", out)
	require.Len(t, out.Tests, 1)

	// A selection that names no case of the package runs none.
	out, err = base.svc.Check(context.Background(), &acme, xFiles(t, xTestSrc), true,
		host.Selection{"x_test.star::test_absent"})
	require.NoError(t, err)
	require.True(t, out.OK, "%+v", out)
	require.Empty(t, out.Tests)
}

// Files is a version's contents for the viewer (empty for a stranger).
func TestFilesOfRelease(t *testing.T) {
	t.Parallel()
	base := setup(t, xTestSrc)
	files, err := base.svc.Files(context.Background(), nil, "stroppy", "std", "0.12.0")
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.Equal(t, stdPack, string(files["pack.star"].Content))

	_, err = base.svc.Files(context.Background(), nil, "acme", "x", "0.1.0")
	require.Error(t, err)
}

// A check never writes, so it is every member's, whatever area the files
// name: a member runs the publication checks and the tests of a package
// named stroppy/* read-only (the editor of a shared package); publishing
// it stays the admin door's.
func TestCheckIsForEveryMember(t *testing.T) {
	t.Parallel()
	base := setup(t, xTestSrc)
	s := NewService(base.repo, base.blobs, base.svc.exec, &memAccess{admin: false, roles: map[uuid.UUID]string{acme: "member"}}, base.auditLog)
	member := auth.Actor{UserID: uuid.New()}

	shared := xFiles(t, xTestSrc)
	shared["pack.star"] = hf(t, "pack.star", strings.Replace(
		`pack(name = "acme/x", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")`,
		"acme/x", "stroppy/x", 1))

	out, err := s.Check(context.Background(), &acme, shared, true, nil)
	require.NoError(t, err)
	require.True(t, out.OK, "%+v", out)
	require.Len(t, out.Tests, 1)

	_, err = s.Publish(context.Background(), member, &acme, shared)
	var refusal *errs.Error
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, "pack_scope_forbidden", refusal.Reason)
}

// A published release carries the digest of its closure, and the document
// the digest names is served whole and verified, to its own tenant alone.
func TestClosureDocument(t *testing.T) {
	t.Parallel()

	h := setup(t, xTestSrc)
	ctx := context.Background()
	actor := auth.Actor{UserID: uuid.New(), Email: "a@acme"}
	other := uuid.MustParse("22222222-2222-2222-2222-222222222222")

	out, err := h.svc.Publish(ctx, actor, &acme, xFiles(t, xTestSrc))
	require.NoError(t, err)
	require.True(t, out.OK, "%+v", out)

	release, ok, err := h.repo.Release(ctx, "acme", "x", "0.1.0")
	require.NoError(t, err)
	require.True(t, ok)

	// The digest is of the pinned set without content, the same the bare
	// document computes.
	bare, err := bareClosure(release.Closure).Digest()
	require.NoError(t, err)
	require.Equal(t, bare, release.ClosureSHA256)
	require.True(t, strings.HasPrefix(release.ClosureSHA256, "sha256:"))

	// The tenant reads the document: every module, every file with its
	// content, and it verifies.
	document, err := h.svc.ClosureDocument(ctx, &acme, release.ClosureSHA256)
	require.NoError(t, err)
	require.Len(t, document.Modules, 2)

	pkg := document.Modules["acme/x@v0"]
	require.Equal(t, "0.1.0", pkg.Version)
	require.Equal(t, xSrc, string(pkg.Files["x.star"].Content))
	require.Equal(t, "0.12.0", document.Modules["stroppy/std@v0"].Version)

	digest, err := document.Digest()
	require.NoError(t, err)
	require.Equal(t, release.ClosureSHA256, digest)
	require.NoError(t, document.Verify())

	// Another tenant, the shared area alone and an unknown digest: nothing.
	for _, viewer := range []*uuid.UUID{&other, nil} {
		_, err = h.svc.ClosureDocument(ctx, viewer, release.ClosureSHA256)
		var de *errs.Error
		require.ErrorAs(t, err, &de)
		require.Equal(t, errs.CodeNotFound, de.Code)
		require.Equal(t, "closure_not_found", de.Reason)
	}

	_, err = h.svc.ClosureDocument(ctx, &acme, "sha256:"+strings.Repeat("0", 64))
	var de *errs.Error
	require.ErrorAs(t, err, &de)
	require.Equal(t, errs.CodeNotFound, de.Code)

	// Content that no longer matches its hash never leaves.
	h.blobs.blobs[pkg.Files["x.star"].SHA256] = []byte("tampered")
	_, err = h.svc.ClosureDocument(ctx, &acme, release.ClosureSHA256)
	require.Error(t, err)
}

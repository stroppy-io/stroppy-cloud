//go:build integration

package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

/*
REGISTRY: the package doors over real Postgres, the real executor pool
(this test binary re-executed as pack-exec) and the directory blob store.
*/

type packFile struct {
	SHA256  string `json:"sha256"`
	Content string `json:"content"`
}

func publishBody(t *testing.T, name string, files map[string][]byte) map[string]any {
	t.Helper()
	body := map[string]any{"name": name, "files": map[string]packFile{}}
	for path, content := range files {
		body["files"].(map[string]packFile)[path] = packFile{SHA256: "", Content: base64.StdEncoding.EncodeToString(content)}
	}
	return body
}

// publishSharedStd publishes stroppy/std to the shared area through the
// admin door, or accepts that an earlier test already did: the area is one
// for the whole suite and a published version is immutable.
func publishSharedStd(t *testing.T, e *e2e, token string) {
	t.Helper()

	first := e.req("POST", "/api/v1/admin/packs:publish", publishBody(t, "stroppy/std", treeFiles(t, "../../../packs/stroppy/std@v0")), token)
	if first.Status != http.StatusOK {
		e.problem(first, http.StatusConflict, "conflict", "pack_already_published")

		return
	}

	var shared packRelease
	e.want(first, http.StatusOK, &shared)
	require.True(t, shared.OK, "%+v", shared)
}

// brokenFiles is xFiles with a file that names an unknown function.
func brokenFiles(t *testing.T) map[string][]byte {
	t.Helper()

	files := xFiles(t)
	files["x.star"] = []byte("load(\"stroppy/std@v0/stroppy.star\", \"stroppy\")\nnope = unknown_fn(1)\n")

	return files
}

// stdVersion is the release of stroppy/std in the working tree: what the
// fixtures depend on and what the tests publish from packs/.
func stdVersion(t *testing.T) string {
	t.Helper()

	raw, err := os.ReadFile("../../../packs/stroppy/std@v0/pack.star")
	require.NoError(t, err)
	found := regexp.MustCompile(`(?m)^\s+version = "([^"]+)",`).FindSubmatch(raw)
	require.NotNil(t, found, "no version in the std manifest")

	return string(found[1])
}

func xPack(t *testing.T) string {
	t.Helper()

	return `pack(name = "acropack/x", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "` + stdVersion(t) + `"}, exports = ["x.star"], locales = "locales")`
}

const xSrc = `
load("stroppy/std@v0/stroppy.star", "stroppy")
STROPPY = stroppy.release("6.6.0")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", progress = STROPPY.progress)
tps = measure("tps", unit = "reqps", better = "higher")
def stand(i, env):
    return [role("db", count = 1)]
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

func xFiles(t *testing.T) map[string][]byte {
	t.Helper()

	return map[string][]byte{
		"pack.star": []byte(xPack(t)), "x.star": []byte(xSrc), "x_test.star": []byte(xTestSrc),
		"locales/en.json": []byte(xLocales["en"]), "locales/ru.json": []byte(xLocales["ru"]),
	}
}

// treeFiles reads a packs/ fixture package from the working tree.
func treeFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	require.NoError(t, filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = raw
		return nil
	}))
	return out
}

type packPkg struct {
	Owner    string `json:"owner"`
	Name     string `json:"name"`
	Scope    string `json:"scope"`
	Latest   string `json:"latest"`
	Versions []struct {
		Version    string `json:"version"`
		Prerelease bool   `json:"prerelease"`
		Yanked     bool   `json:"yanked"`
	} `json:"versions"`
}

type packList struct {
	Data []packPkg `json:"data"`
}

type packRelease struct {
	Owner      string `json:"owner"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	Prerelease bool   `json:"prerelease"`
	ABI        int    `json:"abi"`
	Manifest   struct {
		Name    string            `json:"name"`
		Version string            `json:"version"`
		Deps    map[string]string `json:"deps"`
	} `json:"manifest"`
	Tests []struct {
		Key    string `json:"key"`
		Module string `json:"module"`
		Steps  []struct {
			Key      string `json:"key"`
			Progress bool   `json:"progress"`
		} `json:"steps"`
		Pages map[string]struct {
			Kind string `json:"kind"`
		} `json:"pages"`
	} `json:"tests"`
	Files         map[string]struct{ SHA256 string } `json:"files"`
	ClosureSHA256 string                             `json:"closure_sha256"`
	Yanked        bool                               `json:"yanked"`
	Address       string                             `json:"address"`
	OK            bool                               `json:"ok"`
	Error         string                             `json:"error"`
	Diagnostics   []struct {
		Code    string `json:"code"`
		File    string `json:"file"`
		Line    int    `json:"line"`
		Message string `json:"message"`
	} `json:"diagnostics"`
}

func TestIntegrationPublishAndResolve(t *testing.T) {
	e := e2eServer(t)
	owner := e.person("dev@acropack.test", "Dev")
	ten := e.tenant(owner, "Acropack")
	tok := e.token(owner, ten)
	slug := ten.Slug

	// The dependency is published first, into the shared area by the admin.
	root := e.person("root@example.com", "Root")
	e.member(ten, root, "admin")
	adminTok := e.token(root, ten)
	std := treeFiles(t, "../../../packs/stroppy/std@v0")
	// Another test of the suite may have published std already: a version is
	// immutable, and it is there to stay.
	var shared packRelease
	first := e.req("POST", "/api/v1/admin/packs:publish", publishBody(t, "stroppy/std", std), adminTok)
	if first.Status == 200 {
		e.want(first, 200, &shared)
		require.True(t, shared.OK, "%+v", shared)
		require.Equal(t, "stroppy/std@"+stdVersion(t), shared.Address)
	} else {
		e.problem(first, 409, "conflict", "pack_already_published")
	}

	// A tenant's admin publishes the tenant package; std comes from the registry.
	var res packRelease
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, "acropack/x", xFiles(t)), tok), 200, &res)
	require.True(t, res.OK, "%+v", res)
	require.Equal(t, "acropack/x@0.1.0", res.Address)
	require.Len(t, res.Tests, 1) // the package's test case ran and passed

	// The version is immutable.
	e.problem(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, "acropack/x", xFiles(t)), tok), 409, "conflict")

	// The tenant sees the shared area and its own package; the release
	// carries the manifest, the test manifest, the files by hash.
	var list packList
	e.want(e.req("GET", "/api/v1/t/"+slug+"/packs", nil, tok), 200, &list)
	names := map[string]bool{}
	for _, p := range list.Data {
		names[p.Owner+"/"+p.Name] = true
		if p.Owner == "acropack" {
			require.Equal(t, "tenant", p.Scope)
			require.Equal(t, "0.1.0", p.Latest)
		}
	}
	require.True(t, names["stroppy/std"] && names["acropack/x"], "%v", names)
	var rel packRelease
	e.want(e.req("GET", "/api/v1/t/"+slug+"/packs/acropack/x/0.1.0", nil, tok), 200, &rel)
	require.Equal(t, stdVersion(t), rel.Manifest.Deps["stroppy/std@v0"])
	require.Len(t, rel.Tests, 1)
	require.Equal(t, "acropack/x@0.1.0/x.star", rel.Tests[0].Module)
	require.True(t, rel.Tests[0].Steps[0].Progress)
	require.Equal(t, "grid", rel.Tests[0].Pages["row"].Kind)
	for _, f := range rel.Files {
		require.Len(t, f.SHA256, 64)
	}
	require.Len(t, rel.Files, 5)

	// Resolve pins the closure by MVS: std at the package's minimum.
	var closure struct {
		Closure map[string]struct {
			Version string                             `json:"version"`
			Files   map[string]struct{ SHA256 string } `json:"files"`
		} `json:"closure"`
	}
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:resolve", map[string]any{"package": "acropack/x@v0"}, tok), 200, &closure)
	require.Equal(t, "0.1.0", closure.Closure["acropack/x@v0"].Version)
	require.Equal(t, stdVersion(t), closure.Closure["stroppy/std@v0"].Version)
	// The closure carries every file of the module it pins.
	require.Len(t, closure.Closure["stroppy/std@v0"].Files, len(std))
	for name, f := range closure.Closure["stroppy/std@v0"].Files {
		require.Contains(t, std, name)
		require.Len(t, f.SHA256, 64)
	}

	// The editor's doors: a version's contents, and a live check of the
	// files as held (nothing stored; the tests only when asked).
	var contents struct {
		Files map[string]struct {
			Content string `json:"content"`
		} `json:"files"`
	}
	e.want(e.req("GET", "/api/v1/t/"+slug+"/packs/acropack/x/0.1.0/files", nil, tok), 200, &contents)
	// The wire carries the bytes as base64 (contract: format byte).
	packStar, err := base64.StdEncoding.DecodeString(contents.Files["pack.star"].Content)
	require.NoError(t, err)
	require.Equal(t, xPack(t), string(packStar))

	checked := publishBody(t, "acropack/x", xFiles(t))
	delete(checked, "name")
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:check", checked, tok), 200, &res)
	require.True(t, res.OK, "%+v", res)
	require.Empty(t, res.Tests)
	checked["run_tests"] = true
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:check", checked, tok), 200, &res)
	require.True(t, res.OK, "%+v", res)
	// A broken file is refused by the checks, not by the door.
	brokenBody := publishBody(t, "acropack/x", brokenFiles(t))
	delete(brokenBody, "name")
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:check", brokenBody, tok), 200, &res)
	require.False(t, res.OK, "%+v", res)
	require.NotEmpty(t, res.Diagnostics)

	// A foreign tenant sees nothing of acropack's and cannot resolve it.
	other := e.person("other@other.test", "Other")
	otherTen := e.tenant(other, "Other")
	otherTok := e.token(other, otherTen)
	e.want(e.req("GET", "/api/v1/t/"+otherTen.Slug+"/packs", nil, otherTok), 200, &list)
	for _, p := range list.Data {
		require.NotEqual(t, "acropack", p.Owner)
	}
	e.problem(e.req("GET", "/api/v1/t/"+otherTen.Slug+"/packs/acropack/x", nil, otherTok), 404, "not_found")
	e.problem(e.req("POST", "/api/v1/t/"+otherTen.Slug+"/packs:resolve", map[string]any{"package": "acropack/x@v0"}, otherTok), 404, "not_found")
	// Tenant B cannot yank or republish tenant A's package, by name or
	// through its own door with A's owner: forbidden, never found.
	e.problem(e.req("POST", "/api/v1/t/"+otherTen.Slug+"/packs/acropack/x/0.1.0:yank", map[string]any{"reason": "nope"}, otherTok), 403, "forbidden")
	e.problem(e.req("POST", "/api/v1/t/"+otherTen.Slug+"/packs:publish", publishBody(t, "acropack/x", xFiles(t)), otherTok), 403, "forbidden")
	e.problem(e.req("GET", "/api/v1/t/"+otherTen.Slug+"/packs/acropack/x/0.1.0", nil, otherTok), 404, "not_found")
	// A tenant package published through the admin door is refused.
	e.problem(e.req("POST", "/api/v1/admin/packs:publish", publishBody(t, "acropack/x", xFiles(t)), adminTok), 403, "forbidden")
	// A non-admin cannot publish into the shared area, nor through the
	// tenant door with a stroppy/* name; neither can it yank there.
	e.problem(e.req("POST", "/api/v1/admin/packs:publish", publishBody(t, "stroppy/std", std), tok), 403, "forbidden")
	e.problem(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, "stroppy/std", std), tok), 403, "forbidden")
	e.problem(e.req("POST", "/api/v1/t/"+slug+"/packs/stroppy/std/"+stdVersion(t)+":yank", map[string]any{"reason": "nope"}, tok), 403, "forbidden")
	e.problem(e.req("POST", "/api/v1/t/"+slug+"/packs/stroppy/std/"+stdVersion(t)+":yank", map[string]any{"reason": "nope"}, adminTok), 403, "forbidden")

	// An rc publishes beside the release; @v0 resolves the release; the
	// named rc resolves when the preset names it.
	rc := xFiles(t)
	rc["pack.star"] = []byte(`pack(name = "acropack/x", version = "0.2.0-rc.1", abi = 1, deps = {"stroppy/std@v0": "` + stdVersion(t) + `"}, exports = ["x.star"], locales = "locales")`)
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, "acropack/x", rc), tok), 200, &res)
	require.True(t, res.OK, "%+v", res)
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:resolve", map[string]any{"package": "acropack/x@v0"}, tok), 200, &closure)
	require.Equal(t, "0.1.0", closure.Closure["acropack/x@v0"].Version)
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:resolve", map[string]any{"package": "acropack/x@v0", "deps": map[string]string{"acropack/x@v0": "0.2.0-rc.1"}}, tok), 200, &closure)
	require.Equal(t, "0.2.0-rc.1", closure.Closure["acropack/x@v0"].Version)

	// Yank the release: resolves move past it, the listing shows it yanked.
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs/acropack/x/0.1.0:yank", map[string]any{"reason": "broken stand"}, tok), 200, &rel)
	require.True(t, rel.Yanked)
	e.problem(e.req("POST", "/api/v1/t/"+slug+"/packs/acropack/x/0.1.0:yank", map[string]any{"reason": "again"}, tok), 409, "conflict")
	e.want(e.req("GET", "/api/v1/t/"+slug+"/packs/acropack/x", nil, tok), 200, &struct{ packPkg }{})
	e.want(e.req("GET", "/api/v1/t/"+slug+"/packs", nil, tok), 200, &list)
	for _, p := range list.Data {
		if p.Owner == "acropack" {
			require.Len(t, p.Versions, 2)
			require.True(t, p.Versions[0].Prerelease)
			require.Empty(t, p.Latest)
		}
	}
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:resolve", map[string]any{"package": "acropack/x@v0"}, tok), 404, &struct{}{})

	// A failing package is not stored, and the verdict names why.
	bad := xFiles(t)
	bad["x.star"] = []byte(`load("stroppy/std@v0/stroppy.star", "stroppy")
def stand(i, env):
    return [role("db", count = 1)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("Bad Key"))
x = test("x", inputs = [], stand = stand, run = run, steps = [step("Bad Key")])
`)
	bad["pack.star"] = []byte(`pack(name = "acropack/bad", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "` + stdVersion(t) + `"}, exports = ["x.star"], locales = "locales")`)
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, "acropack/bad", bad), tok), 200, &res)
	require.False(t, res.OK)
	found := false
	for _, d := range res.Diagnostics {
		if d.Code == "key_invalid" {
			found = true
			require.Equal(t, "x.star", d.File)
			require.Positive(t, d.Line)
		}
	}
	require.True(t, found, "%+v", res.Diagnostics)
	e.problem(e.req("GET", "/api/v1/t/"+slug+"/packs/acropack/bad", nil, tok), 404, "not_found")
}

func TestIntegrationPublishRunsTests(t *testing.T) {
	e := e2eServer(t)
	// A tenant package's owner is its tenant's slug.
	owner := e.person("dev@acropack3.test", "Dev Three")
	ten := e.tenant(owner, "Acropack Three")
	tok := e.token(owner, ten)
	slug := ten.Slug
	// std is already in the shared area (the first test published it), and
	// the shared area is every tenant's to resolve from.

	files := xFiles(t)
	files["pack.star"] = bytes.ReplaceAll(files["pack.star"], []byte(`"acropack/x"`), []byte(`"`+slug+`/x"`))
	files["x_test.star"] = []byte(`
load("@testing", "t")
load("x.star", "x")
def test_broken():
    t.eq(1, 2)
`)
	var res packRelease
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, slug+"/x", files), tok), 200, &res)
	require.False(t, res.OK)
	require.Contains(t, res.Error, "tests failed")
	codes := map[string]bool{}
	for _, d := range res.Diagnostics {
		codes[d.Code] = true
		require.Equal(t, "x_test.star", d.File)
	}
	require.True(t, codes["test_failed"], "%+v", res.Diagnostics)
	e.problem(e.req("GET", "/api/v1/t/"+slug+"/packs/"+slug+"/x", nil, tok), 404, "not_found")
}

// A pack run pins a closure by digest. The release names it, and the
// registry serves the whole document to the tenant and to the run's own
// token — a viewer service token of the tenant — and to nobody else.
func TestIntegrationPackClosureDocument(t *testing.T) {
	e := e2eServer(t)
	ctx := context.Background()
	// The stand is shared by the whole package: a tenant name is taken once.
	owner := e.person("dev@closuredoor.test", "Dev Closure")
	ten := e.tenant(owner, "Closure Door")
	tok := e.token(owner, ten)
	slug := ten.Slug

	// std comes from the shared area: published here unless another test of
	// the suite already did (a version is immutable and stays).
	root := e.person("root@example.com", "Root")
	e.member(ten, root, "admin")
	std := treeFiles(t, "../../../packs/stroppy/std@v0")
	first := e.req("POST", "/api/v1/admin/packs:publish", publishBody(t, "stroppy/std", std), e.token(root, ten))
	if first.Status == 200 {
		var shared packRelease
		e.want(first, 200, &shared)
		require.True(t, shared.OK, "%+v", shared)
	} else {
		e.problem(first, 409, "conflict", "pack_already_published")
	}

	files := xFiles(t)
	files["pack.star"] = bytes.ReplaceAll(files["pack.star"], []byte(`"acropack/x"`), []byte(`"`+slug+`/x"`))

	var res packRelease
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, slug+"/x", files), tok), 200, &res)
	require.True(t, res.OK, "%+v", res)

	// The release names its closure by digest.
	var release struct {
		ClosureSHA256 string `json:"closure_sha256"`
	}
	e.want(e.req("GET", "/api/v1/t/"+slug+"/packs/"+slug+"/x/0.1.0", nil, tok), 200, &release)
	require.True(t, strings.HasPrefix(release.ClosureSHA256, "sha256:"), release.ClosureSHA256)

	// The document, decoded as the interpreter decodes it, verifies: the
	// digest the release named, every file's hash.
	path := "/api/v1/t/" + slug + "/packs/closures/" + release.ClosureSHA256
	var document spec.Closure
	e.want(e.req("GET", path, nil, tok), 200, &document)
	digest, err := document.Digest()
	require.NoError(t, err)
	require.Equal(t, release.ClosureSHA256, digest)
	require.NoError(t, document.Verify())
	pkg, found := document.Modules[slug+"/x@v0"]
	require.True(t, found, "%v", document.Modules)
	require.Equal(t, "0.1.0", pkg.Version)
	require.NotEmpty(t, pkg.Files["x.star"].Content)

	// The run's token reads it: minted for the tenant, it sees what the
	// tenant sees. Another tenant's run token is no member of this tenant
	// (the tenant itself is not found), an unknown digest is not found, and
	// no token at all is unauthenticated.
	expires := time.Now().Add(time.Hour)
	run, err := e.app.services.Tokens.MintRun(ctx, ten.ID, slug, uuid.NewString(), expires)
	require.NoError(t, err)
	var again spec.Closure
	e.want(e.req("GET", path, nil, run.Secret), 200, &again)

	stranger := e.person("dev@elsewhere.test", "Elsewhere")
	other := e.tenant(stranger, "Elsewhere")
	foreign, err := e.app.services.Tokens.MintRun(ctx, other.ID, other.Slug, uuid.NewString(), expires)
	require.NoError(t, err)
	e.problem(e.req("GET", path, nil, foreign.Secret), 404, "not_found", "tenant_not_found")

	e.problem(e.req("GET", "/api/v1/t/"+slug+"/packs/closures/sha256:"+strings.Repeat("0", 64), nil, tok), 404, "not_found", "closure_not_found")
	e.problem(e.req("GET", path, nil, ""), 401, "unauthenticated")
}

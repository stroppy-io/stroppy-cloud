package resolve

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// fake is a Source over in-memory versions.
type fake map[string]map[string]map[string]string // module -> version -> files

func (f fake) Versions(_ context.Context, mod version.Module) ([]version.Version, error) {
	vs, ok := f[mod.String()]
	if !ok {
		return nil, ErrNotFound
	}
	out := make([]version.Version, 0, len(vs))
	for s := range vs {
		v, _ := version.Parse(s)
		out = append(out, v)
	}
	return out, nil
}

func (f fake) Files(_ context.Context, mod version.Module, v version.Version) (map[string]host.File, error) {
	vs, ok := f[mod.String()]
	if !ok {
		return nil, ErrNotFound
	}
	files, ok := vs[v.String()]
	if !ok {
		return nil, ErrNotFound
	}
	out := map[string]host.File{}
	for p, c := range files {
		f, err := host.NewFile(p, []byte(c))
		if err != nil {
			return nil, err
		}
		out[p] = f
	}
	return out, nil
}

func pack(name, ver string, deps string) string {
	return "pack(name = \"" + name + "\", version = \"" + ver + "\", abi = 1, deps = " + deps + ")"
}

const nodeps = "{}"

func TestResolveMVS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := fake{
		"stroppy/std@v0": {
			"0.12.0":      {"pack.star": pack("stroppy/std", "0.12.0", nodeps)},
			"0.13.0-rc.2": {"pack.star": pack("stroppy/std", "0.13.0-rc.2", nodeps)},
			"0.13.0":      {"pack.star": pack("stroppy/std", "0.13.0", nodeps)},
			"0.14.0":      {"pack.star": pack("stroppy/std", "0.14.0", nodeps)},
		},
		"stroppy/postgres@v0": {
			"0.6.0": {"pack.star": pack("stroppy/postgres", "0.6.0", `{"stroppy/std@v0": "0.13.0"}`)},
			"0.7.0": {"pack.star": pack("stroppy/postgres", "0.7.0", `{"stroppy/std@v0": "0.12.0"}`)},
		},
		"stroppy/extra@v0": {
			"1.0.0": {"pack.star": pack("stroppy/extra", "1.0.0", `{"stroppy/std@v0": "0.13.0-rc.2"}`)},
		},
	}
	tpcc, _ := version.ParseModule("stroppy/tpcc@v0")
	files := map[string]host.File{"pack.star": mustFile(t, "pack.star", []byte(pack("stroppy/tpcc", "0.4.0", `{"stroppy/std@v0": "0.12.0", "stroppy/postgres@v0": "0.6.0"}`)))}

	// The package asks std 0.12.0, postgres asks 0.13.0: the higher
	// minimum is selected, exactly (0.14.0 exists but nobody asked).
	r, err := Resolve(ctx, src, tpcc, files, nil)
	require.NoError(t, err)
	require.Equal(t, "0.13.0", r.Closure["stroppy/std@v0"].Version.String())
	require.Equal(t, "0.6.0", r.Closure["stroppy/postgres@v0"].Version.String())
	require.Equal(t, "0.4.0", r.Closure["stroppy/tpcc@v0"].Version.String())
	require.Len(t, r.Closure, 3)
	require.Equal(t, "0.12.0", r.Pack.Deps["stroppy/std@v0"])

	// A named pre-release is taken exactly.
	files["pack.star"] = mustFile(t, "pack.star", []byte(pack("stroppy/tpcc", "0.4.0", `{"stroppy/std@v0": "0.13.0-rc.2"}`)))
	r, err = Resolve(ctx, src, tpcc, files, nil)
	require.NoError(t, err)
	require.Equal(t, "0.13.0-rc.2", r.Closure["stroppy/std@v0"].Version.String())

	// A version nobody published is not found, not bumped to the next one.
	files["pack.star"] = mustFile(t, "pack.star", []byte(pack("stroppy/tpcc", "0.4.0", `{"stroppy/std@v0": "0.12.5"}`)))
	_, err = Resolve(ctx, src, tpcc, files, nil)
	require.ErrorIs(t, err, ErrNotFound)

	// Missing dependency: not found, named.
	files["pack.star"] = mustFile(t, "pack.star", []byte(pack("stroppy/tpcc", "0.4.0", `{"acme/nope@v0": "1.0.0"}`)))
	_, err = Resolve(ctx, src, tpcc, files, nil)
	require.ErrorIs(t, err, ErrNotFound)
	require.Contains(t, err.Error(), "acme/nope@v0")

	// The manifest must name the package.
	files["pack.star"] = mustFile(t, "pack.star", []byte(pack("stroppy/other", "0.4.0", nodeps)))
	_, err = Resolve(ctx, src, tpcc, files, nil)
	require.ErrorContains(t, err, "names stroppy/other")

	// No manifest.
	_, err = Resolve(ctx, src, tpcc, map[string]host.File{}, nil)
	require.ErrorContains(t, err, "no pack.star")
}

func TestDirSource(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(dir string, kv map[string]string) {
		t.Helper()
		full := filepath.Join(root, dir)
		require.NoError(t, os.MkdirAll(full, 0o755))
		for p, c := range kv {
			f := filepath.Join(full, p)
			require.NoError(t, os.MkdirAll(filepath.Dir(f), 0o755))
			require.NoError(t, os.WriteFile(f, []byte(c), 0o644))
		}
	}
	write("stroppy/std@v0", map[string]string{
		"pack.star": pack("stroppy/std", "0.12.0", nodeps), "stroppy.star": "x = 1", ".hidden/x": "y", "sub/.skip": "z", "sub/a.star": "z = 1",
		// The fixtures of a package's tests are not its module: a closure
		// travels as one result of the run's activity, and golden reports
		// made one of 33 MB where the engine takes two.
		"testdata/golden.json": "{}", "sub/testdata/nested.json": "{}",
	})
	write("acme/tpcc@v0", map[string]string{"pack.star": pack("acme/tpcc", "0.4.0-rc.1", `{"stroppy/std@v0": "0.12.0"}`), "tpcc.star": "y = 2"})
	src := DirSource{Root: root}
	ctx := context.Background()
	std, _ := version.ParseModule("stroppy/std@v0")
	files, err := src.Files(ctx, std, version.Version{})
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"pack.star": true, "stroppy.star": true, "sub/a.star": true}, keys(files))
	vs, err := src.Versions(ctx, std)
	require.NoError(t, err)
	require.Equal(t, "0.12.0", vs[0].String())
	missing, _ := version.ParseModule("acme/nope@v0")
	_, err = src.Versions(ctx, missing)
	require.ErrorIs(t, err, ErrNotFound)
	tpcc, _ := version.ParseModule("acme/tpcc@v0")
	tpccFiles, err := src.Files(ctx, tpcc, version.Version{})
	require.NoError(t, err)
	r, err := Resolve(ctx, src, tpcc, tpccFiles, nil)
	require.NoError(t, err)
	require.Equal(t, "0.4.0-rc.1", r.Closure["acme/tpcc@v0"].Version.String())
	require.Equal(t, "0.12.0", r.Closure["stroppy/std@v0"].Version.String())
	require.Len(t, r.Closure["stroppy/std@v0"].Files, 3)
}

// ReadDir is the reader of a package's tests: it keeps the fixtures they
// read (t.golden, t.fake_ctx), where the module's reader leaves them out.
func TestReadDirKeepsFixtures(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "testdata"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "sub", "testdata"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "testdatax"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "testdata", "golden.json"), []byte("{}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "sub", "testdata", "drop.json"), []byte("{}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "sub", "keep.json"), []byte("{}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "testdatax", "keep.json"), []byte("{}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "pack.star"), []byte("pack()"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".hidden"), []byte("x"), 0o644))

	files, err := ReadDir(root)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{
		"pack.star": true, "testdata/golden.json": true, "sub/testdata/drop.json": true, "sub/keep.json": true, "testdatax/keep.json": true,
	}, keys(files))

	// The module leaves out a testdata tree at any depth, and only that name.
	stored := map[string]bool{"pack.star": true, "sub/keep.json": true, "testdatax/keep.json": true}
	module, err := ReadModule(root)
	require.NoError(t, err)
	require.Equal(t, stored, keys(module))

	// ModuleFiles is the same rule over files a client already holds.
	require.Equal(t, stored, keys(host.ModuleFiles(files)))
}

func mustFile(tb testing.TB, path string, content []byte) host.File {
	tb.Helper()

	file, err := host.NewFile(path, content)
	require.NoError(tb, err)

	return file
}

func keys(m map[string]host.File) map[string]bool {
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

func BenchmarkResolve(b *testing.B) {
	ctx := context.Background()
	src := fake{
		"stroppy/std@v0":      {"0.12.0": {"pack.star": pack("stroppy/std", "0.12.0", nodeps)}},
		"stroppy/postgres@v0": {"0.6.0": {"pack.star": pack("stroppy/postgres", "0.6.0", `{"stroppy/std@v0": "0.12.0"}`)}},
	}
	tpcc, _ := version.ParseModule("stroppy/tpcc@v0")
	files := map[string]host.File{"pack.star": mustFile(b, "pack.star", []byte(pack("stroppy/tpcc", "0.4.0", `{"stroppy/std@v0": "0.12.0", "stroppy/postgres@v0": "0.6.0"}`)))}
	for b.Loop() {
		if _, err := Resolve(ctx, src, tpcc, files, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func test(name, ver, loads string) string {
	return loads + "\ntest(\"" + name + "\", \"" + ver + "\")"
}

// A test names lines alone: it takes the newest release of each, a
// pre-release only where a line has no release, and its manifest answers
// what was pinned, a package's higher minimum included.
func TestResolveTestTakesTheNewest(t *testing.T) {
	t.Parallel()

	src := fake{
		"stroppy/std@v1": {
			"1.0.0":      {"pack.star": pack("stroppy/std", "1.0.0", nodeps)},
			"1.2.0":      {"pack.star": pack("stroppy/std", "1.2.0", nodeps)},
			"1.3.0-rc.1": {"pack.star": pack("stroppy/std", "1.3.0-rc.1", nodeps)},
		},
		"stroppy/draft@v0": {
			"0.1.0-rc.1": {"pack.star": pack("stroppy/draft", "0.1.0-rc.1", nodeps)},
			"0.1.0-rc.2": {"pack.star": pack("stroppy/draft", "0.1.0-rc.2", nodeps)},
		},
		"stroppy/ahead@v1": {
			"1.0.0": {"pack.star": pack("stroppy/ahead", "1.0.0", `{"stroppy/std@v1": "1.3.0-rc.1"}`)},
		},
		"stroppy/other@v1": {"1.0.0": {"test.star": test("stroppy/other", "1.0.0", "")}},
	}
	name, _ := version.ParseModule("acme/shop@v2")
	resolved := func(loads string) (*Result, error) {
		files := map[string]host.File{"test.star": mustFile(t, "test.star", []byte(test("acme/shop", "2.1.0", loads)))}

		return Resolve(t.Context(), src, name, files, nil)
	}

	result, err := resolved(`load("stroppy/std@v1", "to")` + "\n" + `load("stroppy/draft@v0/part.star", "x")`)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"stroppy/std@v1": "1.2.0", "stroppy/draft@v0": "0.1.0-rc.2"}, result.Pack.Deps)

	result, err = resolved(`load("stroppy/std@v1", "to")` + "\n" + `load("stroppy/ahead@v1", "x")`)
	require.NoError(t, err)
	require.Equal(t, "1.3.0-rc.1", result.Pack.Deps["stroppy/std@v1"])

	_, err = resolved(`load("stroppy/other@v1", "x")`)
	require.ErrorIs(t, err, errLoadsTest)

	_, err = resolved(`load("stroppy/gone@v1", "x")`)
	require.ErrorIs(t, err, ErrNotFound)
}

// Package resolve builds the pinned closure of a package or a test: minimal
// version selection over a source of versions, releases only unless a
// pre-release is named, every file by sha256. The registry (server) and
// the working tree (CLI) are two sources behind one algorithm.
package resolve

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Source is where versions and their files come from. A source scoped to
// a tenant answers "not found" for anything the tenant cannot see:
// isolation lives here, on every resolve.
type Source interface {
	// Versions lists the publishable versions of a module's major line.
	Versions(ctx context.Context, mod version.Module) ([]version.Version, error)
	// Files returns a version's files by path.
	Files(ctx context.Context, mod version.Module, v version.Version) (map[string]host.File, error)
}

// Errors of a resolve.
var (
	// ErrNotFound is a module or version the source does not have.
	ErrNotFound    = errors.New("not found")
	errPackNames   = errors.New("the manifest names")
	errPackVersion = errors.New("the manifest's version")
	errLoadsTest   = errors.New("is a test: a test is built of packages, not of other tests")
)

// Result is a resolved module: its closure and its manifest.
type Result struct {
	Closure host.Closure
	Pack    *abi.Manifest
}

// Resolve pins the module (its own files) and every dependency. A test names
// lines alone and takes the newest release of each; a package names minimal
// versions, and the closure is selected by MVS:
// of all minimums asked for a module, the highest is selected, exactly;
// a pre-release is a minimum only when it is the named one. Dependencies of dependencies are
// read from their pack.star, so the closure is complete and fixed.
func Resolve(
	ctx context.Context, src Source, pkg version.Module, files map[string]host.File, extra map[string]string,
) (*Result, error) {
	manifest, err := host.ReadManifest(ctx, files)
	if err != nil {
		return nil, err
	}

	ver, err := checkManifest(manifest, pkg)
	if err != nil {
		return nil, err
	}

	if manifest.Kind == abi.KindTest {
		if err := takeNewest(ctx, src, manifest.Deps); err != nil {
			return nil, err
		}
	}

	closure := host.Closure{}
	closure.Put(pkg, ver, files)

	minimums := map[string]string{}
	for mod, minimum := range manifest.Deps {
		minimums[mod] = minimum
	}

	raise(minimums, extra)

	if err := pinAll(ctx, src, minimums, closure); err != nil {
		return nil, err
	}

	// A package may ask a higher version of another than the newest a test
	// took: the manifest names what the closure pins.
	if manifest.Kind == abi.KindTest {
		for mod := range manifest.Deps {
			manifest.Deps[mod] = closure[mod].Version.String()
		}
	}

	return &Result{Closure: closure, Pack: manifest}, nil
}

// takeNewest gives every line of a test's packages its newest version: a
// release when the line has one, else its newest pre-release.
func takeNewest(ctx context.Context, src Source, deps map[string]string) error {
	for _, name := range sortedKeys(deps) {
		mod, err := version.ParseModule(name)
		if err != nil {
			return err
		}

		versions, err := src.Versions(ctx, mod)
		if err != nil {
			return fmt.Errorf("%s: %w", mod, err)
		}

		if len(versions) == 0 {
			return fmt.Errorf("%s: %w", mod, ErrNotFound)
		}

		deps[name] = slices.MaxFunc(versions, func(one, other version.Version) int {
			if one.IsRelease() != other.IsRelease() {
				if one.IsRelease() {
					return 1
				}

				return -1
			}

			return one.Compare(other)
		}).String()
	}

	return nil
}

// checkManifest requires pack.star to name the package and its major
// line, and returns its version.
func checkManifest(manifest *abi.Manifest, pkg version.Module) (version.Version, error) {
	if manifest.Name != pkg.Path() {
		return version.Version{}, fmt.Errorf("%w %s, the package is %s", errPackNames, manifest.Name, pkg.Path())
	}

	ver, err := version.Parse(manifest.Version)
	if err != nil {
		return version.Version{}, err
	}

	if ver.Major != pkg.Major {
		return version.Version{}, fmt.Errorf("%w %s is not %s's major line", errPackVersion, manifest.Version, pkg)
	}

	return ver, nil
}

// raise lifts every minimum of extra into minimums: the higher of the two
// stays.
func raise(minimums, extra map[string]string) {
	for mod, minimum := range extra {
		if cur, ok := minimums[mod]; !ok || less(cur, minimum) {
			minimums[mod] = minimum
		}
	}
}

// pinAll pins every module of the minimums and, repeatedly, of the
// dependencies their pack.star files declare, until nothing changes.
func pinAll(ctx context.Context, src Source, minimums map[string]string, closure host.Closure) error {
	pinned := map[string]version.Version{}

	for {
		changed := false

		for _, name := range sortedKeys(minimums) {
			mod, err := version.ParseModule(name)
			if err != nil {
				return fmt.Errorf("deps: %w", err)
			}

			sel, err := pick(ctx, src, mod, minimums[name])
			if err != nil {
				return err
			}

			if prev, ok := pinned[name]; ok && prev == sel {
				continue
			}

			pinned[name] = sel
			changed = true

			if err := pin(ctx, src, mod, sel, closure, minimums); err != nil {
				return err
			}
		}

		if !changed {
			return nil
		}
	}
}

// pin adds a module's version to the closure and raises the minimums by
// the dependencies its pack.star declares.
func pin(
	ctx context.Context, src Source, mod version.Module, sel version.Version,
	closure host.Closure, minimums map[string]string,
) error {
	depFiles, err := src.Files(ctx, mod, sel)
	if err != nil {
		return fmt.Errorf("%s@%s: %w", mod, sel, err)
	}

	closure.Put(mod, sel, depFiles)

	depManifest, err := host.ReadManifest(ctx, depFiles)
	if err != nil {
		return fmt.Errorf("%s@%s: %w", mod, sel, err)
	}

	if depManifest.Name != mod.Path() {
		return fmt.Errorf("%s: %w %s", mod, errPackNames, depManifest.Name)
	}

	if depManifest.Kind == abi.KindTest {
		return fmt.Errorf("%s %w", mod, errLoadsTest)
	}

	raise(minimums, depManifest.Deps)

	return nil
}

// sortedKeys are a map's keys in order, so the walk is deterministic.
func sortedKeys(minimums map[string]string) []string {
	out := make([]string, 0, len(minimums))
	for name := range minimums {
		out = append(out, name)
	}

	sort.Strings(out)

	return out
}

// less reports whether version a is below b.
func less(a, b string) bool {
	va, err1 := version.Parse(a)
	vb, err2 := version.Parse(b)

	return err1 == nil && err2 == nil && va.Less(vb)
}

// pick selects a module's version for a minimum. MVS takes the maximum
// of all minimums asked for a module (the caller computes it), so the
// selected version is exactly that one; a pre-release is a minimum only
// when it is the named one.
func pick(ctx context.Context, src Source, mod version.Module, minimum string) (version.Version, error) {
	want, err := version.Parse(minimum)
	if err != nil {
		return version.Version{}, fmt.Errorf("%s: %w", mod, err)
	}

	versions, err := src.Versions(ctx, mod)
	if err != nil {
		return version.Version{}, fmt.Errorf("%s: %w", mod, err)
	}

	for _, v := range versions {
		if v == want {
			return v, nil
		}
	}

	return version.Version{}, fmt.Errorf("%s@%s: %w", mod, want, ErrNotFound)
}

// DirSource reads packages from a working tree laid out as
// <root>/<owner>/<name>@v<N>/ with pack.star at the top: one version per
// module line, the one its pack.star declares.
type DirSource struct {
	Root string
}

func (d DirSource) dir(mod version.Module) string {
	return filepath.Join(d.Root, filepath.FromSlash(fmt.Sprintf("%s@v%d", mod.Path(), mod.Major)))
}

// Versions lists the tree's version of the module.
func (d DirSource) Versions(ctx context.Context, mod version.Module) ([]version.Version, error) {
	files, err := d.Files(ctx, mod, version.Version{})
	if err != nil {
		return nil, err
	}

	m, err := host.ReadManifest(ctx, files)
	if err != nil {
		return nil, err
	}

	v, err := version.Parse(m.Version)
	if err != nil {
		return nil, err
	}

	return []version.Version{v}, nil
}

// Files returns the module's tree; a tree holds one version, so v is the
// one Versions reported and is not checked again.
func (d DirSource) Files(_ context.Context, mod version.Module, _ version.Version) (map[string]host.File, error) {
	if _, err := os.Stat(filepath.Join(d.dir(mod), host.PackFile)); err != nil {
		return nil, fmt.Errorf("%s: %w", mod, ErrNotFound)
	}

	return ReadModule(d.dir(mod))
}

// ReadDir reads every file under dir (recursively) keyed by slash path,
// skipping hidden files and directories. It is the reader of a package's
// tests, which read their fixtures under testdata. The tree is read through
// an os.Root, so a symlink cannot lead outside it.
func ReadDir(dir string) (map[string]host.File, error) {
	return readDir(dir, false)
}

// ReadModule reads the files a module is made of: ReadDir without a
// fixtures tree.
func ReadModule(dir string) (map[string]host.File, error) {
	return readDir(dir, true)
}

func readDir(dir string, module bool) (map[string]host.File, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open package tree %s: %w", dir, err)
	}
	defer root.Close()

	out := map[string]host.File{}

	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}

		if entry.IsDir() {
			if name != "." && (strings.HasPrefix(entry.Name(), ".") || module && entry.Name() == host.FixturesDir) {
				return fs.SkipDir
			}

			return nil
		}

		if strings.HasPrefix(entry.Name(), ".") {
			return nil
		}

		rel, err := filepath.Rel(".", name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}

		content, err := root.ReadFile(rel)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}

		f, err := host.NewFile(filepath.ToSlash(rel), content)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}

		out[string(f.Path)] = f

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read package tree %s: %w", dir, err)
	}

	return out, nil
}

// Dir resolves the package or the test of a directory over the packages of
// source; the answer names its major line.
func Dir(ctx context.Context, source Source, dir string) (version.Module, *Result, error) {
	files, err := ReadDir(dir)
	if err != nil {
		return version.Module{}, nil, err
	}

	manifest, err := host.ReadManifest(ctx, files)
	if err != nil {
		return version.Module{}, nil, fmt.Errorf("%s: %w", dir, err)
	}

	ver, err := version.Parse(manifest.Version)
	if err != nil {
		return version.Module{}, nil, err
	}

	module, err := version.ParseModule(fmt.Sprintf("%s@v%d", manifest.Name, ver.Major))
	if err != nil {
		return version.Module{}, nil, err
	}

	result, err := Resolve(ctx, source, module, files, nil)
	if err != nil {
		return version.Module{}, nil, err
	}

	return module, result, nil
}

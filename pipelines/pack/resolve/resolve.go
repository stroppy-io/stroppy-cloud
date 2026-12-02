// Package resolve builds the pinned closure of a package: minimal version
// selection over a source of versions, releases only unless a
// pre-release is named, every file by sha256. The registry (server) and
// the working tree (CLI) are two sources behind one algorithm.
package resolve

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

// ErrNotFound is a module or version the source does not have.
var ErrNotFound = fmt.Errorf("not found")

// Result is a resolved package: its closure and its manifest.
type Result struct {
	Closure host.Closure
	Pack    *abi.Manifest
}

// Resolve pins the package (its own files) and every dependency by MVS:
// of all minimums asked for a module, the highest is selected, exactly;
// a pre-release is a minimum only when it is the named one. Dependencies of dependencies are
// read from their pack.star, so the closure is complete and fixed.
func Resolve(ctx context.Context, src Source, pkg version.Module, files map[string]host.File, extra map[string]string) (*Result, error) {
	m, err := host.ReadManifest(files)
	if err != nil {
		return nil, err
	}
	if m.Name != pkg.Path() {
		return nil, fmt.Errorf("pack.star names %s, the package is %s", m.Name, pkg.Path())
	}
	v, err := version.Parse(m.Version)
	if err != nil {
		return nil, err
	}
	if v.Major != pkg.Major {
		return nil, fmt.Errorf("pack.star version %s is not %s's major line", m.Version, pkg)
	}
	c := host.Closure{}
	c.Put(pkg, v, files)
	minimums := map[string]string{}
	for mod, minimum := range m.Deps {
		minimums[mod] = minimum
	}
	for mod, minimum := range extra {
		if cur, ok := minimums[mod]; !ok || less(cur, minimum) {
			minimums[mod] = minimum
		}
	}
	pinned := map[string]version.Version{}
	for {
		changed := false
		names := make([]string, 0, len(minimums))
		for name := range minimums {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			mod, err := version.ParseModule(name)
			if err != nil {
				return nil, fmt.Errorf("deps: %w", err)
			}
			sel, err := pick(ctx, src, mod, minimums[name])
			if err != nil {
				return nil, err
			}
			if prev, ok := pinned[name]; ok && prev == sel {
				continue
			}
			pinned[name] = sel
			changed = true
			files, err := src.Files(ctx, mod, sel)
			if err != nil {
				return nil, fmt.Errorf("%s@%s: %w", mod, sel, err)
			}
			c.Put(mod, sel, files)
			dm, err := host.ReadManifest(files)
			if err != nil {
				return nil, fmt.Errorf("%s@%s: %w", mod, sel, err)
			}
			if dm.Name != mod.Path() {
				return nil, fmt.Errorf("%s: pack.star names %s", mod, dm.Name)
			}
			for dep, depMin := range dm.Deps {
				if cur, ok := minimums[dep]; !ok || less(cur, depMin) {
					minimums[dep] = depMin
				}
			}
		}
		if !changed {
			break
		}
	}
	return &Result{Closure: c, Pack: m}, nil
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
	m, err := host.ReadManifest(files)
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
	return ReadDir(d.dir(mod))
}

// ReadDir reads every file under dir (recursively) keyed by slash path,
// skipping hidden files and directories. The tree is read through an
// os.Root, so a symlink cannot lead outside it.
func ReadDir(dir string) (map[string]host.File, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	out := map[string]host.File{}
	err = fs.WalkDir(root.FS(), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if strings.HasPrefix(e.Name(), ".") && p != "." {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(e.Name(), ".") {
			return nil
		}
		rel, err := filepath.Rel(".", p)
		if err != nil {
			return err
		}
		content, err := root.ReadFile(rel)
		if err != nil {
			return err
		}
		f, err := host.NewFile(filepath.ToSlash(rel), content)
		if err != nil {
			return err
		}
		out[string(f.Path)] = f
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

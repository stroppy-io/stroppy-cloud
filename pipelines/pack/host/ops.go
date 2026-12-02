package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/path"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/testing"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Operations the executor runs. Evaluate is the publish-time and
// launch-time pass: the manifest, every test's manifest and form, the
// stand on reference inputs, and the publication checks. TestPackage runs
// the *_test.star files with @testing.

// PackFile is the manifest's file name.
const PackFile = "pack.star"

// EvalResult is what Evaluate found.
type EvalResult struct {
	Pack        *abi.Manifest
	Tests       []*abi.TestManifest
	Stands      map[string]map[string]any `json:"stands,omitempty"`
	Diagnostics []check.Diagnostic
}

// Evaluate runs the package of the closure from pack.star.
func (h *Host) Evaluate(closure Closure, pkg version.Module) (*EvalResult, error) {
	h.reset()
	if err := validateClosure(closure); err != nil {
		return nil, err
	}
	res := &EvalResult{Stands: map[string]map[string]any{}}
	packBuiltin, err := builtins.Module(h.Reg, decl.Impls(), abi.ModPack)
	if err != nil {
		return nil, err
	}
	thread, stop, err := h.thread(PackFile, closure, starlark.StringDict{"pack": packBuiltin["pack"]})
	if err != nil {
		return nil, err
	}
	defer stop()
	var m *abi.Manifest
	defer decl.WithManifest(thread, &m)()
	if _, err := h.execFile(thread, closure, pkg, PackFile, nil); err != nil {
		res.Diagnostics = append(res.Diagnostics, errorDiagnostic(err))
		return res, nil
	}
	if m == nil {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Message: fmt.Sprintf("%s does not call pack(...)", PackFile)})
		return res, nil
	}
	h.manifest = m
	if err := m.Check(); err != nil {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Line: m.Pos.Line, Col: m.Pos.Col, Message: err.Error()})
		return res, nil
	}
	if m.Name != pkg.Path() {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Line: m.Pos.Line, Col: m.Pos.Col, Message: fmt.Sprintf("pack name %q is not the package %s", m.Name, pkg.Path())})
		return res, nil
	}
	res.Pack = m
	mod := closure[pkg.String()]
	if mod == nil || mod.Version.String() != m.Version {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Line: m.Pos.Line, Col: m.Pos.Col, Message: "the manifest's version differs from the closure's"})
		return res, nil
	}
	locales, diags := readLocales(m, mod.Files)
	res.Diagnostics = append(res.Diagnostics, diags...)
	sources := starlarkSources(mod.Files)
	var tests []*abi.Test
	for _, name := range m.Exports {
		if _, err := path.ParsePath(name); err != nil {
			res.Diagnostics = append(res.Diagnostics, check.Diagnostic{Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Message: fmt.Sprintf("exports: %v", err)})
			continue
		}
		thread, stop, err := h.thread(name, closure, nil)
		if err != nil {
			return nil, err
		}
		g, err := h.execFile(thread, closure, pkg, name, nil)
		stop()
		if err != nil {
			res.Diagnostics = append(res.Diagnostics, errorDiagnostic(err))
			continue
		}
		for _, global := range sortedKeys(g) {
			if t, ok := decl.TestOf(g[global]); ok {
				t.Pack = m
				t.Module = pkg.Path() + "@" + m.Version + "/" + name
				tests = append(tests, t)
			}
		}
	}
	for _, t := range tests {
		thread.SetLocal(currentModuleKey, pkg.String())
		thread.SetLocal(currentFileKey, filepath.Base(t.Module))
		h.evalTest(thread, t, sources, locales, res)
	}
	res.Diagnostics = check.Sort(res.Diagnostics)
	return res, nil
}

// evalTest prepares one test: form, manifest, stand on reference inputs,
// expected durations, publication checks.
func (h *Host) evalTest(thread *starlark.Thread, t *abi.Test, sources map[string]string, locales map[string]map[string]string, res *EvalResult) {
	fail := func(err error) {
		res.Diagnostics = append(res.Diagnostics, errorDiagnostic(err))
	}
	if err := decl.BuildSchema(t); err != nil {
		fail(err)
		return
	}
	def, err := decl.Defaults(t)
	if err != nil {
		fail(err)
		return
	}
	baked, vr, err := decl.Validate(t, def)
	if err != nil {
		fail(err)
		return
	}
	if len(vr.GetErrors()) > 0 {
		e := vr.GetErrors()[0]
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{Severity: check.SevError, Code: check.CodeEvalFailed, File: t.Pos.File, Line: t.Pos.Line, Col: t.Pos.Col, Message: fmt.Sprintf("defaults do not validate: %s at %s", e.GetMessage(), e.GetPath())})
		return
	}
	rec, err := decl.Record(baked)
	if err != nil {
		fail(err)
		return
	}
	i := builtins.NewObject(abi.TI, "", rec, nil, nil, abi.Position{})
	var stand *abi.Stand
	if t.Stand != nil {
		env, err := decl.Env("yandex", "default", "ru-central1", nil)
		if err != nil {
			fail(err)
			return
		}
		decls, err := starlark.Call(thread, t.Stand, starlark.Tuple{i, env}, nil)
		if err != nil {
			fail(err)
			return
		}
		if stand, err = decl.StandOf(decls); err != nil {
			fail(err)
			return
		}
		res.Stands[t.Key] = decl.StandPlain(stand, nil)
	}
	for _, s := range t.Steps {
		if s.Expected == nil || builtins.IsNone(s.Expected) {
			continue
		}
		if _, isDur := builtins.AsDuration(s.Expected); isDur {
			continue
		}
		v, err := starlark.Call(thread, s.Expected, starlark.Tuple{i}, nil)
		if err != nil {
			fail(fmt.Errorf("step %q expected: %w", s.Key, err))
			return
		}
		if _, ok := builtins.AsDuration(v); !ok {
			res.Diagnostics = append(res.Diagnostics, check.Diagnostic{Severity: check.SevError, Code: check.CodeEvalFailed, File: s.Pos.File, Line: s.Pos.Line, Col: s.Pos.Col, Message: fmt.Sprintf("step %q: expected returns %s, want duration", s.Key, v.Type()), Params: map[string]string{"step": s.Key}})
			return
		}
	}
	diags := check.Run(check.Input{Test: t, Sources: sources, Locales: locales, Stand: stand, PreRelease: t.Pack.PreRelease()})
	res.Diagnostics = append(res.Diagnostics, diags...)
	manifest, err := decl.ManifestOf(t)
	if err != nil {
		fail(err)
		return
	}
	res.Tests = append(res.Tests, manifest)
}

func sortedKeys(d starlark.StringDict) []string {
	out := make([]string, 0, len(d))
	for k := range d {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// starlarkSources picks the package's Starlark files for the AST checks.
func starlarkSources(files map[string]File) map[string]string {
	out := map[string]string{}
	for path, f := range files {
		if strings.HasSuffix(path, ".star") {
			out[path] = string(f.Content)
		}
	}
	return out
}

// readLocales parses the package's locales/<lang>.json files.
func readLocales(m *abi.Manifest, files map[string]File) (map[string]map[string]string, []check.Diagnostic) {
	out := map[string]map[string]string{}
	if m.Locales == "" {
		return out, nil
	}
	var diags []check.Diagnostic
	for path, f := range files {
		rel, ok := strings.CutPrefix(path, m.Locales+"/")
		if !ok || !strings.HasSuffix(rel, ".json") {
			continue
		}
		lang := strings.TrimSuffix(rel, ".json")
		texts := map[string]string{}
		if err := json.Unmarshal(f.Content, &texts); err != nil {
			diags = append(diags, check.Diagnostic{Severity: check.SevError, Code: check.CodeLocaleInvalid, File: path, Message: err.Error()})
			continue
		}
		out[lang] = texts
	}
	for _, lang := range []string{"en", "ru"} {
		if out[lang] == nil {
			diags = append(diags, check.Diagnostic{Severity: check.SevError, Code: check.CodeLocaleInvalid, File: m.Locales + "/" + lang + ".json", Message: "missing locale"})
		}
	}
	return out, diags
}

// TestCase is one test_* function of one *_test.star.
type TestCase struct {
	File   string `json:"file"`
	Name   string `json:"name"`
	Line   int    `json:"line"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// TestResult is what TestPackage found.
type TestResult struct {
	Tests       []TestCase         `json:"tests"`
	Diagnostics []check.Diagnostic `json:"diagnostics,omitempty"`
}

// TestPackage runs every *_test.star of the package with @testing. Root
// is where golden files live (the package's directory); empty writes the
// package's files to a temporary directory.
func (h *Host) TestPackage(closure Closure, pkg version.Module, root string) (*TestResult, error) {
	h.reset()
	if err := validateClosure(closure); err != nil {
		return nil, err
	}
	mod := closure[pkg.String()]
	if mod == nil {
		return nil, fmt.Errorf("module %s not found in the closure", pkg)
	}
	res := &TestResult{}
	// The manifest first: the tests the test files load take their pack
	// from it.
	if eval, err := h.Evaluate(closure, pkg); err != nil {
		return nil, err
	} else if eval.Pack != nil {
		h.manifest = eval.Pack
		h.cache = map[string]starlark.StringDict{}
	} else {
		res.Diagnostics = append(res.Diagnostics, eval.Diagnostics...)
		return res, nil
	}
	cleanup := func() {}
	if root == "" {
		dir, err := os.MkdirTemp("", "pack-test-*")
		if err != nil {
			return nil, err
		}
		cleanup = func() { _ = os.RemoveAll(dir) }
		for name, f := range mod.Files {
			// The path is validated (path.ParsePath on decoding) and
			// checked again here: the file must land under the package
			// directory.
			full, err := path.Path(name).Under(dir)
			if err != nil {
				cleanup()
				return nil, err
			}
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				cleanup()
				return nil, err
			}
			if err := os.WriteFile(full, f.Content, 0o600); err != nil {
				cleanup()
				return nil, err
			}
		}
		root = dir
	}
	defer cleanup()
	tm, err := builtins.Module(h.Reg, testing.Impls(), abi.ModTesting)
	if err != nil {
		return nil, err
	}
	for _, file := range sortedPaths(mod.Files) {
		if !strings.HasSuffix(file, "_test.star") {
			continue
		}
		thread, stop, err := h.thread(file, closure, tm)
		if err != nil {
			return nil, err
		}
		restore := testing.WithRoot(thread, root)
		g, err := h.execFile(thread, closure, pkg, file, nil)
		if err != nil {
			restore()
			stop()
			res.Diagnostics = append(res.Diagnostics, errorDiagnostic(err))
			continue
		}
		for _, name := range sortedKeys(g) {
			fn, ok := g[name].(*starlark.Function)
			if !ok || !strings.HasPrefix(name, "test_") {
				continue
			}
			res.Tests = append(res.Tests, h.runCase(thread, file, name, fn))
		}
		stop()
	}
	return res, nil
}

func (h *Host) runCase(thread *starlark.Thread, file, name string, fn *starlark.Function) TestCase {
	tc := TestCase{File: file, Name: name, Line: int(fn.Position().Line)}
	_, err := starlark.Call(thread, fn, nil, nil)
	if err != nil {
		tc.Error = err.Error()
		var ee *starlark.EvalError
		if errors.As(err, &ee) {
			tc.Detail = ee.Backtrace()
		}
		return tc
	}
	tc.OK = true
	return tc
}

func sortedPaths(files map[string]File) []string {
	out := make([]string, 0, len(files))
	for p := range files {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

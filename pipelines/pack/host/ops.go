package host

import (
	"context"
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

// The reference launch profile the stand is evaluated on.
const (
	referenceProvider = "yandex"
	referenceProfile  = "default"
	referenceRegion   = "ru-central1"
)

// EvalResult is what Evaluate found.
type EvalResult struct {
	Pack        *abi.Manifest             `json:"pack,omitempty"`
	Tests       []*abi.TestManifest       `json:"tests,omitempty"`
	Stands      map[string]map[string]any `json:"stands,omitempty"`
	Diagnostics []check.Diagnostic        `json:"diagnostics,omitempty"`
}

// fail is a diagnostic of an evaluation error at its position.
func (res *EvalResult) fail(err error) {
	res.Diagnostics = append(res.Diagnostics, errorDiagnostic(err))
}

// Evaluate runs the package of the closure from pack.star.
func (h *Host) Evaluate(ctx context.Context, closure Closure, pkg version.Module) (*EvalResult, error) {
	h.reset()

	if err := validateClosure(closure); err != nil {
		return nil, err
	}

	res := &EvalResult{Stands: map[string]map[string]any{}}

	manifest, ok := h.evalPack(ctx, closure, pkg, res)
	if !ok {
		return res, nil
	}

	res.Pack = manifest

	mod := closure[pkg.String()]
	if mod == nil || mod.Version.String() != manifest.Version {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Line: manifest.Pos.Line, Col: manifest.Pos.Col,
			Message: "the manifest's version differs from the closure's",
		})

		return res, nil
	}

	locales, diags := readLocales(manifest, mod.Files)
	res.Diagnostics = append(res.Diagnostics, diags...)

	sources := starlarkSources(mod.Files)

	tests, thread, err := h.evalExports(ctx, closure, pkg, manifest, res)
	if err != nil {
		return nil, err
	}

	for _, test := range tests {
		thread.SetLocal(currentModuleKey, pkg.String())
		thread.SetLocal(currentFileKey, filepath.Base(test.Module))
		h.evalTest(ctx, thread, test, sources, locales, res)
	}

	res.Diagnostics = check.Sort(res.Diagnostics)

	return res, nil
}

// evalPack runs pack.star and checks the manifest against the package;
// ok is false when the diagnostics already say why.
func (h *Host) evalPack(
	ctx context.Context, closure Closure, pkg version.Module, res *EvalResult,
) (*abi.Manifest, bool) {
	packBuiltin, err := builtins.Module(h.Reg, decl.Impls(), abi.ModPack)
	if err != nil {
		res.fail(err)

		return nil, false
	}

	thread, stop, err := h.thread(ctx, PackFile, closure, starlark.StringDict{"pack": packBuiltin["pack"]})
	if err != nil {
		res.fail(err)

		return nil, false
	}
	defer stop()

	var manifest *abi.Manifest
	defer decl.WithManifest(thread, &manifest)()

	if _, err := h.execFile(thread, closure, pkg, PackFile, nil); err != nil {
		res.fail(err)

		return nil, false
	}

	if manifest == nil {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Message: PackFile + " does not call pack(...)",
		})

		return nil, false
	}

	if !checkManifest(manifest, pkg, res) {
		return nil, false
	}

	h.manifest = manifest

	return manifest, true
}

// checkManifest requires the manifest to be valid and to name the package.
func checkManifest(manifest *abi.Manifest, pkg version.Module, res *EvalResult) bool {
	if err := manifest.Check(); err != nil {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Line: manifest.Pos.Line, Col: manifest.Pos.Col,
			Message: err.Error(),
		})

		return false
	}

	if manifest.Name != pkg.Path() {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Line: manifest.Pos.Line, Col: manifest.Pos.Col,
			Message: fmt.Sprintf("pack name %q is not the package %s", manifest.Name, pkg.Path()),
		})

		return false
	}

	return true
}

// evalExports runs every exported file and collects the tests they export;
// the thread is the last file's, for evaluating the tests.
func (h *Host) evalExports(
	ctx context.Context, closure Closure, pkg version.Module, manifest *abi.Manifest, res *EvalResult,
) ([]*abi.Test, *starlark.Thread, error) {
	var (
		tests  []*abi.Test
		thread *starlark.Thread
	)

	for _, name := range manifest.Exports {
		if _, err := path.ParsePath(name); err != nil {
			res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
				Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile, Message: fmt.Sprintf("exports: %v", err),
			})

			continue
		}

		fileThread, stop, err := h.thread(ctx, name, closure, nil)
		if err != nil {
			return nil, nil, err
		}

		globals, err := h.execFile(fileThread, closure, pkg, name, nil)

		stop()

		if err != nil {
			res.fail(err)

			continue
		}

		thread = fileThread

		for _, global := range sortedKeys(globals) {
			if test, isTest := decl.TestOf(globals[global]); isTest {
				test.Pack = manifest
				test.Module = pkg.Path() + "@" + manifest.Version + "/" + name
				tests = append(tests, test)
			}
		}
	}

	return tests, thread, nil
}

// evalTest prepares one test: form, manifest, stand on reference inputs,
// expected durations, publication checks (the LogsQL ones ask VictoriaLogs
// under ctx).
func (h *Host) evalTest(
	ctx context.Context, thread *starlark.Thread, test *abi.Test, sources map[string]string,
	locales map[string]map[string]string, res *EvalResult,
) {
	inputs, ok := h.formOf(test, res)
	if !ok {
		// A required input is filled in at launch; the form's defaults and
		// the stand on them are checked when the inputs are known. The
		// static checks still run.
		if decl.HasRequired(test) {
			diags := check.Run(ctx, check.Input{
				Test: test, Sources: sources, Locales: locales, Stand: nil, PreRelease: test.Pack.PreRelease(),
				LogsQL: h.LogsQL,
			})
			res.Diagnostics = append(res.Diagnostics, diags...)
			h.declare(test, res)
		}

		return
	}

	stand := h.standOf(thread, test, inputs, res)
	if !h.checkExpected(thread, test, inputs, res) {
		return
	}

	diags := check.Run(ctx, check.Input{
		Test: test, Sources: sources, Locales: locales, Stand: stand, PreRelease: test.Pack.PreRelease(),
		LogsQL: h.LogsQL,
	})
	res.Diagnostics = append(res.Diagnostics, diags...)

	h.declare(test, res)
}

// declare completes every test a file exports: its pack (from the
// manifest), its address and its form.
func (h *Host) declare(test *abi.Test, res *EvalResult) {
	manifest, err := decl.ManifestOf(test)
	if err != nil {
		res.fail(err)

		return
	}

	res.Tests = append(res.Tests, manifest)
}

// formOf builds the test's form and validates its defaults; the result is
// the i record on the defaults. ok is false when the defaults do not
// validate (the diagnostic says why).
func (h *Host) formOf(test *abi.Test, res *EvalResult) (starlark.Value, bool) {
	if decl.HasRequired(test) {
		return nil, false
	}

	if err := decl.BuildSchema(test); err != nil {
		res.fail(err)

		return nil, false
	}

	def, err := decl.Defaults(test)
	if err != nil {
		res.fail(err)

		return nil, false
	}

	baked, validation, err := decl.Validate(test, def)
	if err != nil {
		res.fail(err)

		return nil, false
	}

	if len(validation.GetErrors()) > 0 {
		e := validation.GetErrors()[0]
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: test.Pos.File, Line: test.Pos.Line, Col: test.Pos.Col,
			Message: fmt.Sprintf("defaults do not validate: %s at %s", e.GetMessage(), e.GetPath()),
		})

		return nil, false
	}

	rec, err := decl.Record(baked)
	if err != nil {
		res.fail(err)

		return nil, false
	}

	return builtins.NewObject(abi.TInputs, "", rec, nil, nil, abi.Position{}), true
}

// standOf evaluates stand(i, env) on the reference profile and records
// the stand's plain form; nil when the test declares no stand or the
// evaluation failed (the diagnostic says why).
func (h *Host) standOf(thread *starlark.Thread, test *abi.Test, inputs starlark.Value, res *EvalResult) *abi.Stand {
	if test.Stand == nil {
		return nil
	}

	env, err := decl.Env(referenceProvider, referenceProfile, referenceRegion, nil)
	if err != nil {
		res.fail(err)

		return nil
	}

	decls, err := starlark.Call(thread, test.Stand, starlark.Tuple{inputs, env}, nil)
	if err != nil {
		res.fail(err)

		return nil
	}

	stand, err := decl.StandOf(decls)
	if err != nil {
		res.fail(err)

		return nil
	}

	res.Stands[test.Key] = decl.StandPlain(stand, nil)

	return stand
}

// checkExpected evaluates every step's expected duration function; false
// when one does not return a duration.
func (h *Host) checkExpected(thread *starlark.Thread, test *abi.Test, inputs starlark.Value, res *EvalResult) bool {
	for _, step := range test.Steps {
		if step.Expected == nil || builtins.IsNone(step.Expected) {
			continue
		}

		if _, isDur := builtins.AsDuration(step.Expected); isDur {
			continue
		}

		value, err := starlark.Call(thread, step.Expected, starlark.Tuple{inputs}, nil)
		if err != nil {
			res.fail(fmt.Errorf("step %q expected: %w", step.Key, err))

			return false
		}

		if _, isDur := builtins.AsDuration(value); !isDur {
			res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
				Severity: check.SevError, Code: check.CodeEvalFailed, File: step.Pos.File, Line: step.Pos.Line, Col: step.Pos.Col,
				Message: fmt.Sprintf("step %q: expected returns %s, want duration", step.Key, value.Type()),
				Params:  map[string]string{"step": step.Key},
			})

			return false
		}
	}

	return true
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

	for name, file := range files {
		if strings.HasSuffix(name, ".star") {
			out[name] = string(file.Content)
		}
	}

	return out
}

// readLocales parses the package's locales/<lang>.json files.
func readLocales(mod *abi.Manifest, files map[string]File) (map[string]map[string]string, []check.Diagnostic) {
	out := map[string]map[string]string{}
	if mod.Locales == "" {
		return out, nil
	}

	var diags []check.Diagnostic

	for name, file := range files {
		rel, ok := strings.CutPrefix(name, mod.Locales+"/")
		if !ok || !strings.HasSuffix(rel, ".json") {
			continue
		}

		lang := strings.TrimSuffix(rel, ".json")

		texts := map[string]string{}
		if err := json.Unmarshal(file.Content, &texts); err != nil {
			diags = append(diags, check.Diagnostic{
				Severity: check.SevError, Code: check.CodeLocaleInvalid, File: name, Message: err.Error(),
			})

			continue
		}

		out[lang] = texts
	}

	for _, lang := range []string{"en", "ru"} {
		if out[lang] == nil {
			diags = append(diags, check.Diagnostic{
				Severity: check.SevError, Code: check.CodeLocaleInvalid,
				File: mod.Locales + "/" + lang + ".json", Message: "missing locale",
			})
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
func (h *Host) TestPackage(ctx context.Context, closure Closure, pkg version.Module, root string) (*TestResult, error) {
	h.reset()

	if err := validateClosure(closure); err != nil {
		return nil, err
	}

	mod := closure[pkg.String()]
	if mod == nil {
		return nil, fmt.Errorf("module %s: %w", pkg, errModuleNotInClosure)
	}

	res := &TestResult{}
	// The manifest first: the tests the test files load take their pack
	// from it.
	eval, err := h.Evaluate(ctx, closure, pkg)
	if err != nil {
		return nil, err
	}

	if eval.Pack == nil {
		res.Diagnostics = append(res.Diagnostics, eval.Diagnostics...)

		return res, nil
	}

	h.manifest = eval.Pack
	h.cache = map[string]starlark.StringDict{}

	if root == "" {
		dir, cleanup, err := materialize(mod)
		if err != nil {
			return nil, err
		}

		defer cleanup()

		root = dir
	}

	return h.runTestFiles(ctx, closure, pkg, mod, root, res)
}

// materialize writes the package's files into a fresh directory; the
// function removes it.
func materialize(mod *Module) (string, func(), error) {
	dir, err := os.MkdirTemp("", "pack-test-*")
	if err != nil {
		return "", nil, fmt.Errorf("pack test: temp dir: %w", err)
	}

	cleanup := func() { _ = os.RemoveAll(dir) }

	for name, file := range mod.Files {
		// The path is validated (path.ParsePath on decoding) and
		// checked again here: the file must land under the package
		// directory.
		full, err := path.Path(name).Under(dir)
		if err != nil {
			cleanup()

			return "", nil, err
		}

		if err := os.MkdirAll(filepath.Dir(full), dirPerm); err != nil {
			cleanup()

			return "", nil, fmt.Errorf("pack test: %s: %w", name, err)
		}

		if err := os.WriteFile(full, file.Content, filePerm); err != nil {
			cleanup()

			return "", nil, fmt.Errorf("pack test: %s: %w", name, err)
		}
	}

	return dir, cleanup, nil
}

// runTestFiles runs every *_test.star of the package: each test_*
// function of a file is one case.
func (h *Host) runTestFiles(
	ctx context.Context, closure Closure, pkg version.Module, mod *Module, root string, res *TestResult,
) (*TestResult, error) {
	module, err := builtins.Module(h.Reg, testing.Impls(), abi.ModTesting)
	if err != nil {
		return nil, err
	}

	for _, file := range sortedPaths(mod.Files) {
		if !strings.HasSuffix(file, "_test.star") {
			continue
		}

		thread, stop, err := h.thread(ctx, file, closure, module)
		if err != nil {
			return nil, err
		}

		restore := testing.WithRoot(thread, root)

		globals, err := h.execFile(thread, closure, pkg, file, nil)
		if err != nil {
			restore()
			stop()

			res.Diagnostics = append(res.Diagnostics, errorDiagnostic(err))

			continue
		}

		for _, name := range sortedKeys(globals) {
			fn, isFn := globals[name].(*starlark.Function)
			if isFn && strings.HasPrefix(name, "test_") {
				res.Tests = append(res.Tests, h.runCase(thread, file, name, fn))
			}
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

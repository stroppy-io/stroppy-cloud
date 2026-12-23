package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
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
// launch-time pass: the manifest, a test's form, its stand on reference
// inputs, and the publication checks. TestPackage runs the *_test.star files
// with @testing.

// The reference launch profile the stand is evaluated on.
const (
	referenceProvider = "yandex"
	referenceProfile  = "default"
	referenceRegion   = "ru-central1"
)

// EvalResult is what Evaluate found: of a package its manifest, of a test
// also the test and its stand on the reference inputs.
type EvalResult struct {
	Pack        *abi.Manifest      `json:"pack,omitempty"`
	Test        *abi.TestManifest  `json:"test,omitempty"`
	Stand       map[string]any     `json:"stand,omitempty"`
	Diagnostics []check.Diagnostic `json:"diagnostics,omitempty"`
	// refused is the stand function's `fail` in its own words, the package
	// refusing the launch; a run's load answers it alone.
	refused string
}

// fail is a diagnostic of an evaluation error at its position.
func (res *EvalResult) fail(err error) {
	res.Diagnostics = append(res.Diagnostics, errorDiagnostic(err))
}

// Evaluate runs a module of the closure: a package from pack.star, every
// file of it; a test from test.star, with the publication checks.
func (h *Host) Evaluate(ctx context.Context, closure Closure, pkg version.Module) (*EvalResult, error) {
	h.reset()

	if err := validateClosure(closure); err != nil {
		return nil, err
	}

	res := &EvalResult{Diagnostics: ClosureSize(closure, pkg)}

	manifest, ok := h.open(ctx, closure, pkg, res)
	if !ok {
		return res, nil
	}

	locales, diags := readLocales(manifest, closure[pkg.String()].Files)
	res.Diagnostics = append(res.Diagnostics, diags...)

	if manifest.Kind == abi.KindPackage {
		return res, h.evalFiles(ctx, closure, pkg, res)
	}

	test, thread, err := h.evalTest(ctx, closure, pkg, manifest, res)
	if err != nil || test == nil {
		return res, err
	}

	res.Diagnostics = append(res.Diagnostics, check.Run(ctx, check.Input{
		Test: test, Sources: starlarkSources(closure[pkg.String()].Files),
		Locales: h.closureTexts(ctx, closure, pkg, locales),
		Stand:   h.prepareTest(thread, test, res), PreRelease: manifest.PreRelease(), LogsQL: h.LogsQL,
		OwnerWords: h.places(ctx, closure, pkg, manifest),
	})...)
	res.Diagnostics = check.Sort(res.Diagnostics)

	return res, nil
}

// rootFile is the manifest file of the module under evaluation.
func rootFile(closure Closure, pkg version.Module) string {
	if mod, found := closure.Get(pkg.String()); found {
		return ManifestFile(mod.Files)
	}

	return PackFile
}

// open reads the module's manifest; ok is false when the diagnostics
// already say why it cannot be evaluated.
func (h *Host) open(ctx context.Context, closure Closure, pkg version.Module, res *EvalResult) (*abi.Manifest, bool) {
	manifest, ok := h.manifestOf(ctx, closure, pkg, res)
	if !ok {
		return nil, false
	}

	res.Pack = manifest

	mod := closure[pkg.String()]
	if mod.Version.String() != manifest.Version {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: ManifestFile(mod.Files),
			Line: manifest.Pos.Line, Col: manifest.Pos.Col, Message: "the manifest's version differs from the closure's",
		})

		return nil, false
	}

	return manifest, true
}

// manifestOf is the manifest of a module of the closure: a test's packages
// at the versions the closure pins.
func (h *Host) manifestOf(
	ctx context.Context, closure Closure, pkg version.Module, res *EvalResult,
) (*abi.Manifest, bool) {
	mod, found := closure.Get(pkg.String())
	if !found {
		res.fail(fmt.Errorf("module %s: %w", pkg, errModuleNotInClosure))

		return nil, false
	}

	if ManifestFile(mod.Files) == PackFile {
		return h.evalPack(ctx, closure, pkg, res)
	}

	manifest, err := ReadManifest(ctx, mod.Files)
	if err != nil {
		diag := errorDiagnostic(err)
		if diag.File == "" {
			diag.File = TestFile
		}

		res.Diagnostics = append(res.Diagnostics, diag)

		return nil, false
	}

	for dep := range manifest.Deps {
		if pinned, isPinned := closure.Get(dep); isPinned {
			manifest.Deps[dep] = pinned.Version.String()
		}
	}

	return manifest, checkManifest(manifest, pkg, res)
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

	return manifest, true
}

// places gives the words of every package of the closure by its place
// (owner/name@version): the package's own as it wrote them, and each
// dependency's.
func (h *Host) places(
	ctx context.Context, closure Closure, pkg version.Module, manifest *abi.Manifest,
) func(string) map[string]map[string]string {
	cache := map[string]map[string]map[string]string{}
	if mod := closure[pkg.String()]; mod != nil {
		cache[placeOf(pkg, mod.Version.String())], _ = readLocales(manifest, mod.Files)
	}

	return func(asked string) map[string]map[string]string {
		if words, known := cache[asked]; known {
			return words
		}

		cache[asked] = nil

		for _, addr := range slices.Sorted(maps.Keys(closure)) {
			dep, err := version.ParseModule(addr)
			if err != nil || placeOf(dep, closure[addr].Version.String()) != asked {
				continue
			}

			if theirs, ok := h.manifestOf(ctx, closure, dep, &EvalResult{}); ok {
				cache[asked], _ = readLocales(theirs, closure[addr].Files)
			}

			break
		}

		return cache[asked]
	}
}

// placeOf is where a package's version lives: owner/name@version.
func placeOf(pkg version.Module, ver string) string {
	return pkg.Path() + "@" + ver
}

// closureTexts are the package's texts over its dependencies': a text the
// package lacks comes from the first dependency, by address, that has it.
// A dependency's own locales were checked when it was published.
func (h *Host) closureTexts(
	ctx context.Context, closure Closure, pkg version.Module, own map[string]map[string]string,
) map[string]map[string]string {
	for _, addr := range slices.Sorted(maps.Keys(closure)) {
		dep, err := version.ParseModule(addr)
		if err != nil || dep == pkg {
			continue
		}

		manifest, ok := h.manifestOf(ctx, closure, dep, &EvalResult{})
		if !ok {
			continue
		}

		texts, _ := readLocales(manifest, closure[addr].Files)
		for lang, theirs := range texts {
			if own[lang] == nil {
				continue
			}

			for key, text := range theirs {
				if _, has := own[lang][key]; !has {
					own[lang][key] = text
				}
			}
		}
	}

	return own
}

// checkManifest requires the manifest to be valid and to name the package.
func checkManifest(manifest *abi.Manifest, pkg version.Module, res *EvalResult) bool {
	file := PackFile
	if manifest.Kind == abi.KindTest {
		file = TestFile
	}

	if err := manifest.Check(); err != nil {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: file, Line: manifest.Pos.Line, Col: manifest.Pos.Col,
			Message: err.Error(),
		})

		return false
	}

	if manifest.Name != pkg.Path() {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: file, Line: manifest.Pos.Line, Col: manifest.Pos.Col,
			Message: fmt.Sprintf("the name %q is not %s", manifest.Name, pkg.Path()),
		})

		return false
	}

	return true
}

// evalFiles runs every file of a package but its tests: a name that does not
// evaluate is told at publish, not by the test that loads it.
func (h *Host) evalFiles(ctx context.Context, closure Closure, pkg version.Module, res *EvalResult) error {
	files := closure[pkg.String()].Files

	if _, found := files[pkg.Face()]; !found {
		res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: PackFile,
			Message: fmt.Sprintf("no %s: a load of %s opens the file named after the package", pkg.Face(), pkg),
		})
	}

	for _, name := range sortedPaths(files) {
		if name == PackFile || !strings.HasSuffix(name, starSuffix) || strings.HasSuffix(name, testSuffix) {
			continue
		}

		thread, stop, err := h.thread(ctx, name, closure, nil)
		if err != nil {
			return err
		}

		if _, err := h.loadFile(thread, closure, pkg.String()+"/"+name); err != nil {
			res.fail(err)
		}

		stop()
	}

	return nil
}

// evalTest runs test.star; the test is nil when the diagnostics say why it
// did not evaluate.
func (h *Host) evalTest(
	ctx context.Context, closure Closure, pkg version.Module, manifest *abi.Manifest, res *EvalResult,
) (*abi.Test, *starlark.Thread, error) {
	thread, stop, err := h.thread(ctx, TestFile, closure, nil)
	if err != nil {
		return nil, nil, err
	}
	defer stop()

	globals, err := h.execFile(thread, closure, pkg, TestFile, nil)
	if err != nil {
		res.fail(err)

		return nil, nil, nil
	}

	for _, name := range sortedKeys(globals) {
		if test, isTest := decl.TestOf(globals[name]); isTest {
			test.Pack = manifest

			return test, thread, nil
		}
	}

	res.Diagnostics = append(res.Diagnostics, check.Diagnostic{
		Severity: check.SevError, Code: check.CodeEvalFailed, File: TestFile, Line: manifest.Pos.Line, Col: manifest.Pos.Col,
		Message: "bind the test to a name: its *_test.star load it by that name",
	})

	return nil, nil, nil
}

// prepareTest readies one test for the checks: its form, its stand on the
// reference inputs and its expected durations. The stand is nil when the
// test declares none, has a required input or failed to evaluate (the
// diagnostic says why); such a test is declared when it has a required
// input, and the static checks still run.
func (h *Host) prepareTest(thread *starlark.Thread, test *abi.Test, res *EvalResult) *abi.Stand {
	inputs, ok := h.formOf(test, res)
	if !ok {
		// A required input is filled in at launch; the form's defaults and
		// the stand on them are checked when the inputs are known.
		if decl.HasRequired(test) {
			h.declare(test, res)
		}

		return nil
	}

	stand := h.standOf(thread, test, inputs, res)
	if !h.checkExpected(thread, test, inputs, res) {
		return nil
	}

	h.declare(test, res)

	return stand
}

// declare projects the test to its plain manifest.
func (h *Host) declare(test *abi.Test, res *EvalResult) {
	manifest, err := decl.ManifestOf(test)
	if err != nil {
		res.fail(err)

		return
	}

	res.Test = manifest
}

// formOf builds the test's form and validates its defaults; the result is
// the i record on the defaults. ok is false when the defaults do not
// validate (the diagnostic says why).
func (h *Host) formOf(test *abi.Test, res *EvalResult) (starlark.Value, bool) {
	if decl.HasRequired(test) {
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

	rec, err := decl.Record(test, baked)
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

	env, err := decl.Env(referenceProvider, referenceProfile, referenceRegion, "", nil, nil)
	if err != nil {
		res.fail(err)

		return nil
	}

	decls, err := starlark.Call(thread, test.Stand, starlark.Tuple{inputs, env}, nil)
	if err != nil {
		res.fail(err)
		res.refused = refusalOf(err)

		return nil
	}

	stand, err := decl.StandOf(decls)
	if err != nil {
		res.fail(err)

		return nil
	}

	res.Stand = decl.StandPlain(stand, nil)

	return stand
}

// failPrefix is how Starlark's fail words its error.
const failPrefix = "fail: "

// refusalOf is what a `fail` says, "" for any other evaluation error.
func refusalOf(err error) string {
	var evalErr *starlark.EvalError
	if errors.As(err, &evalErr) && strings.HasPrefix(evalErr.Msg, failPrefix) {
		return strings.TrimPrefix(evalErr.Msg, failPrefix)
	}

	return ""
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
		if strings.HasSuffix(name, starSuffix) {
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

	for _, lang := range check.Languages() {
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
	// DurationMS is how long the case ran, by the host's clock.
	DurationMS int64 `json:"duration_ms"`
}

// selectorSeparator joins a file and a case name in a selector.
const selectorSeparator = "::"

// Selection names the test cases a run executes: a whole *_test.star
// ("x_test.star") or one case of it ("x_test.star::test_name"). Empty runs
// every case of the package.
type Selection []string

// file reports whether any case of a test file is selected.
func (s Selection) file(name string) bool {
	if len(s) == 0 {
		return true
	}

	for _, selector := range s {
		file, _, _ := strings.Cut(selector, selectorSeparator)
		if file == name {
			return true
		}
	}

	return false
}

// has reports whether a case is selected.
func (s Selection) has(file, name string) bool {
	if len(s) == 0 {
		return true
	}

	for _, selector := range s {
		if selector == file || selector == file+selectorSeparator+name {
			return true
		}
	}

	return false
}

// TestResult is what TestPackage found.
type TestResult struct {
	Tests       []TestCase         `json:"tests"`
	Diagnostics []check.Diagnostic `json:"diagnostics,omitempty"`
}

// TestPackage runs the selected cases of the package's *_test.star with
// @testing (every case when the selection is empty). Root is where golden
// files live (the package's directory); empty writes the package's files
// to a temporary directory.
func (h *Host) TestPackage(
	ctx context.Context, closure Closure, pkg version.Module, root string, selection Selection,
) (*TestResult, error) {
	h.reset()

	if err := validateClosure(closure); err != nil {
		return nil, err
	}

	mod := closure[pkg.String()]
	if mod == nil {
		return nil, fmt.Errorf("module %s: %w", pkg, errModuleNotInClosure)
	}

	res := &TestResult{}
	// A module that does not open has no cases to run.
	eval, err := h.Evaluate(ctx, closure, pkg)
	if err != nil {
		return nil, err
	}

	if eval.Pack == nil {
		res.Diagnostics = append(res.Diagnostics, eval.Diagnostics...)

		return res, nil
	}

	h.cache = map[string]starlark.StringDict{}

	if root == "" {
		dir, cleanup, err := materialize(mod)
		if err != nil {
			return nil, err
		}

		defer cleanup()

		root = dir
	}

	return h.runTestFiles(ctx, closure, pkg, mod, root, selection, res)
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
	ctx context.Context, closure Closure, pkg version.Module, mod *Module, root string,
	selection Selection, res *TestResult,
) (*TestResult, error) {
	module, err := builtins.Module(h.Reg, testing.Impls(), abi.ModTesting)
	if err != nil {
		return nil, err
	}

	for _, file := range sortedPaths(mod.Files) {
		if !strings.HasSuffix(file, testSuffix) || !selection.file(file) {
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
			if isFn && strings.HasPrefix(name, "test_") && selection.has(file, name) {
				res.Tests = append(res.Tests, h.runCase(thread, file, name, fn))
			}
		}

		stop()
	}

	return res, nil
}

func (h *Host) runCase(thread *starlark.Thread, file, name string, fn *starlark.Function) TestCase {
	tc := TestCase{File: file, Name: name, Line: int(fn.Position().Line)}

	start := h.Clock()
	_, err := starlark.Call(thread, fn, nil, nil)
	tc.DurationMS = h.Clock().Sub(start).Milliseconds()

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

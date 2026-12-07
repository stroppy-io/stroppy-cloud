// Package host is the Starlark host: it evaluates a package from a pinned
// closure (owner/name@vN -> version + files by sha256), loads modules only
// from that closure (tenant isolation is the resolver's: what is not in
// the closure does not exist), and bounds every evaluation (steps, time,
// output). The server runs these operations in the executor process
// (pack/exec); the CLI and tests may run them in-process.
package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	stdpath "path"
	"regexp"
	"strings"
	"time"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/path"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/testing"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The defaults: the executor's and the CLI's limits, and the tighter ones
// pack.star alone is read with (a manifest is a small file).
const (
	defaultSteps  = 50_000_000
	defaultWindow = 60 * time.Second
	defaultOutput = 8 << 20

	manifestSteps  = 100_000
	manifestWindow = 10 * time.Second
)

// Modes of the files a package is materialized with.
const (
	dirPerm  = 0o750
	filePerm = 0o600
)

// Errors of loading and evaluating a package.
var (
	errRelativeLoad        = errors.New("relative loads need a module file")
	errUnknownModule       = errors.New("unknown module")
	errUnknownProvider     = errors.New("unknown provider module")
	errModuleNotInClosure  = errors.New("not found in the closure")
	errNoSuchFile          = errors.New("no such file in")
	errNoSuchFileInPackage = errors.New("no such file in the package")
	errCycle               = errors.New("cycle")
	errNoFile              = errors.New("no")
	errNoPackCall          = errors.New("does not call pack(...)")
)

// Limits bound one evaluation.
type Limits struct {
	// MaxSteps is the Starlark step budget (thread.SetMaxExecutionSteps).
	MaxSteps uint64 `json:"max_steps"`
	// Timeout cancels the evaluation after this long.
	Timeout time.Duration `json:"timeout"`
	// MaxOutputBytes caps a result's JSON encoding.
	MaxOutputBytes int `json:"max_output_bytes"`
}

// DefaultLimits are the limits of the executor and the CLI.
func DefaultLimits() Limits {
	return Limits{MaxSteps: defaultSteps, Timeout: defaultWindow, MaxOutputBytes: defaultOutput}
}

// File is one file of a module in a closure.
type File struct {
	Path    path.Path `json:"path"`
	SHA256  string    `json:"sha256"`
	Content []byte    `json:"content"`
}

// Module is a pinned module: exact version and every file by hash.
type Module struct {
	Version version.Version `json:"version"`
	Files   map[string]File `json:"files"`
}

// Closure is the pinned set: owner/name@vN -> module.
type Closure map[string]*Module

// Get returns a module by its address owner/name@vN.
func (c Closure) Get(addr string) (*Module, bool) {
	mod, found := c[addr]

	return mod, found
}

// Put adds or replaces a module (the package under test joins its deps).
func (c Closure) Put(mod version.Module, v version.Version, files map[string]File) {
	c[mod.String()] = &Module{Version: v, Files: files}
}

// Provider is the Go side of a @provider/<name> module (1.4): its ABI
// module and the bodies of its builtins.
type Provider struct {
	Module *abi.Module
	Impls  builtins.Impls
	// Platform is the provider's machine family for a memory profile of the
	// ladder (design §10.1): what a nominal class is ordered as.
	Platform func(mem string) (string, error)
}

// Host evaluates packages from one closure with one ABI.
type Host struct {
	Reg       *abi.Registry
	Providers map[string]Provider
	Limits    Limits
	// LogsQL validates the LogsQL expressions of the publication checks
	// (nil: no VictoriaLogs, every logs query is reported as unchecked).
	LogsQL check.LogsQL
	// Ctx holds the acting bodies of @ctx (the pipeline interpreter's); nil
	// leaves them unbound, as in the editor and the publication checks: a
	// call from a loaded run then refuses.
	Ctx builtins.Impls
	// Clock times the test cases; New sets the wall clock, a test its own.
	Clock func() time.Time
	// manifest is the package's pack(...) once its pack.star ran: tests
	// loaded later (a *_test.star loading its package) take their pack
	// from it.
	manifest *abi.Manifest
	cache    map[string]starlark.StringDict
	loading  map[string]bool
}

// New builds a host over the ABI with the given providers, limits and
// LogsQL validator. A Host runs one operation at a time; Evaluate and
// TestPackage reset its module cache.
func New(providers map[string]Provider, limits Limits, logs check.LogsQL) *Host {
	if providers == nil {
		providers = map[string]Provider{}
	}

	return &Host{
		Reg: abi.NewRegistry(abi.Modules(), providerModules(providers)), Providers: providers,
		Limits: limits, LogsQL: logs, Clock: time.Now,
		cache: map[string]starlark.StringDict{}, loading: map[string]bool{},
	}
}

func providerModules(p map[string]Provider) map[string]*abi.Module {
	out := make(map[string]*abi.Module, len(p))
	for name, prov := range p {
		out[name] = prov.Module
	}

	return out
}

// thread prepares a thread with the loader, the predeclared bindings and
// the limits; the Starlark thread is canceled when ctx ends, and the
// returned function stops both that hook and the timeout watchdog.
func (reader *Host) thread(
	ctx context.Context, name string, closure Closure, extra starlark.StringDict,
) (*starlark.Thread, func(), error) {
	pre := builtins.Predeclared()

	mods, err := builtins.Modules(reader.Reg, decl.Impls(), abi.ModTest, abi.ModStand, abi.ModSource, abi.ModUI)
	if err != nil {
		return nil, nil, err
	}

	for k, v := range mods {
		pre[k] = v
	}

	for k, v := range extra {
		pre[k] = v
	}

	thread := &starlark.Thread{Name: name, Load: reader.loader(closure)}
	thread.SetLocal(predeclaredKey, pre)

	if reader.Limits.MaxSteps > 0 {
		thread.SetMaxExecutionSteps(reader.Limits.MaxSteps)
	}

	stop := func() {}

	if ctx != nil {
		stopCancel := context.AfterFunc(ctx, func() { thread.Cancel(ctx.Err().Error()) })
		stop = func() { stopCancel() }
	}

	if reader.Limits.Timeout > 0 {
		timer := time.AfterFunc(reader.Limits.Timeout, func() {
			thread.Cancel(fmt.Sprintf("evaluation exceeded %s", reader.Limits.Timeout))
		})
		previous := stop
		stop = func() {
			timer.Stop()
			previous()
		}
	}

	return thread, stop, nil
}

const predeclaredKey = "pack.host.predeclared"

// loader resolves every load(): a package path owner/name@vN/path.star
// from the closure, a relative path inside the current module, or a
// builtin module (@test, @provider/<name>).
func (reader *Host) loader(closure Closure) func(*starlark.Thread, string) (starlark.StringDict, error) {
	return func(thread *starlark.Thread, module string) (starlark.StringDict, error) {
		switch {
		case strings.HasPrefix(module, "@"):
			return reader.builtin(module)
		case strings.Contains(module, "@"):
			return reader.loadFile(thread, closure, module)
		default:
			// Relative to the file being loaded: the loader tracks the
			// current module in the thread.
			cur := currentModule(thread)
			if cur == "" {
				return nil, fmt.Errorf("load %q: %w", module, errRelativeLoad)
			}

			return reader.loadFile(thread, closure, cur+"/"+module)
		}
	}
}

const currentModuleKey = "pack.host.module"

// builtin returns a builtin module by its load name.
func (reader *Host) builtin(module string) (starlark.StringDict, error) {
	if _, found := reader.Reg.Module(module); !found {
		return nil, fmt.Errorf("%w %q", errUnknownModule, module)
	}

	var impls builtins.Impls

	switch prefix, isProvider := strings.CutPrefix(module, abi.ProviderPrefix); {
	case isProvider:
		prov, found := reader.Providers[prefix]
		if !found {
			return nil, fmt.Errorf("%w %q", errUnknownProvider, module)
		}

		impls = prov.Impls
	case module == abi.ModCtx:
		impls = reader.Ctx
	case module == abi.ModTesting:
		impls = testing.Impls()
	default:
		impls = decl.Impls()
	}

	return builtins.Module(reader.Reg, impls, module)
}

// loadFile loads owner/name@vN/path.star from the closure.
func (reader *Host) loadFile(thread *starlark.Thread, closure Closure, addr string) (starlark.StringDict, error) {
	mod, file, err := version.ParseAddress(addr)
	if err != nil {
		return nil, fmt.Errorf("load %q: %w", addr, err)
	}

	pinned, found := closure.Get(mod.String())
	if !found {
		return nil, fmt.Errorf("load %q: %w", addr, errModuleNotInClosure)
	}

	source, found := pinned.Files[file]
	if !found {
		return nil, fmt.Errorf("load %q: %w %s", addr, errNoSuchFile, mod)
	}

	key := mod.String() + "/" + file
	if cached, hit := reader.cache[key]; hit {
		return cached, nil
	}

	if reader.loading[key] {
		return nil, fmt.Errorf("load %q: %w", addr, errCycle)
	}

	reader.loading[key] = true
	defer delete(reader.loading, key)

	pre := copyDict(thread.Local(predeclaredKey))
	// Relative loads inside the file resolve against this module; the
	// caller's module is restored on return.
	prevMod, prevFile := thread.Local(currentModuleKey), thread.Local(currentFileKey)
	defer func() {
		thread.SetLocal(currentModuleKey, prevMod)
		thread.SetLocal(currentFileKey, prevFile)
	}()

	thread.SetLocal(currentModuleKey, mod.String())
	thread.SetLocal(currentFileKey, file)

	name := mod.Owner + "/" + mod.Name + "@" + pinned.Version.String() + "/" + file

	globals, err := starlark.ExecFileOptions(dialect(), thread, name, source.Content, pre)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	globals.Freeze()

	if err := reader.finalize(globals, mod, file); err != nil {
		return nil, err
	}

	reader.cache[key] = globals

	return globals, nil
}

const currentFileKey = "pack.host.file"

// execFile runs one file of a module with the thread's predeclared bindings.
func (reader *Host) execFile(
	thread *starlark.Thread, closure Closure, mod version.Module, file string, extra starlark.StringDict,
) (starlark.StringDict, error) {
	pinned, found := closure.Get(mod.String())
	if !found {
		return nil, fmt.Errorf("module %s: %w", mod, errModuleNotInClosure)
	}

	source, found := pinned.Files[file]
	if !found {
		return nil, fmt.Errorf("%s/%s: %w", mod, file, errNoSuchFileInPackage)
	}

	pre := copyDict(thread.Local(predeclaredKey))
	for k, v := range extra {
		pre[k] = v
	}

	thread.SetLocal(currentModuleKey, mod.String())
	thread.SetLocal(currentFileKey, file)

	// Under its place in the closure, like every loaded file.
	name := mod.Owner + "/" + mod.Name + "@" + pinned.Version.String() + "/" + file

	globals, err := starlark.ExecFileOptions(dialect(), thread, name, source.Content, pre)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	if err := reader.finalize(globals, mod, file); err != nil {
		return nil, err
	}

	return globals, nil
}

// finalize completes every test a file exports: its pack (from the
// manifest), its address and its form.
func (reader *Host) finalize(globals starlark.StringDict, mod version.Module, file string) error {
	if reader.manifest == nil {
		return nil
	}

	for _, v := range globals {
		test, found := decl.TestOf(v)
		if !found || test.Pack != nil {
			continue
		}

		test.Pack = reader.manifest

		test.Module = mod.Path() + "@" + reader.manifest.Version + "/" + file
		if err := decl.BuildSchema(test); err != nil {
			return err
		}
	}

	return nil
}

// currentModule is the module of the file being loaded.
func currentModule(thread *starlark.Thread) string {
	if s, found := thread.Local(currentModuleKey).(string); found {
		return s
	}

	return ""
}

// reset clears the module cache for a new operation.
func (reader *Host) reset() {
	reader.cache = map[string]starlark.StringDict{}
	reader.loading = map[string]bool{}
	reader.manifest = nil
}

// dialect is the Starlark every package file is written in: sets, while
// loops and top-level control flow on, global reassignment off.
func dialect() *syntax.FileOptions {
	return &syntax.FileOptions{Set: true, While: true, TopLevelControl: true}
}

// copyDict copies the thread's predeclared bindings (any) so a file's
// extras do not leak into the next.
func copyDict(v any) starlark.StringDict {
	out := starlark.StringDict{}

	if diag, found := v.(starlark.StringDict); found {
		for k, x := range diag {
			out[k] = x
		}
	}

	return out
}

// NewFile hashes content into a closure file; the path must be a valid
// package path (path.ParsePath), which is what keeps a closure inside its
// directory.
func NewFile(name string, content []byte) (File, error) {
	parsed, err := path.ParsePath(name)
	if err != nil {
		return File{}, err
	}

	sum := sha256.Sum256(content)

	return File{Path: parsed, SHA256: hex.EncodeToString(sum[:]), Content: content}, nil
}

// validateClosure checks every path of every module before an operation
// touches the files.
func validateClosure(c Closure) error {
	for addr, mod := range c {
		for name, file := range mod.Files {
			if _, err := path.ParsePath(name); err != nil {
				return fmt.Errorf("%s: %w", addr, err)
			}

			if file.Path != "" && string(file.Path) != name {
				return fmt.Errorf("%s: %q: file %q: %w", addr, name, file.Path, path.ErrPath)
			}
		}
	}

	return nil
}

// ReadManifest evaluates a package's pack.star alone and returns its
// manifest: the resolver needs the dependencies before anything else
// can run.
func ReadManifest(ctx context.Context, files map[string]File) (*abi.Manifest, error) {
	source, found := files[PackFile]
	if !found {
		return nil, fmt.Errorf("%w %s", errNoFile, PackFile)
	}

	reader := New(nil, Limits{MaxSteps: manifestSteps, Timeout: manifestWindow}, nil)

	packBuiltin, err := builtins.Module(reader.Reg, decl.Impls(), abi.ModPack)
	if err != nil {
		return nil, err
	}

	thread, stop, err := reader.thread(ctx, PackFile, Closure{}, starlark.StringDict{"pack": packBuiltin["pack"]})
	if err != nil {
		return nil, err
	}
	defer stop()

	var manifest *abi.Manifest
	defer decl.WithManifest(thread, &manifest)()

	pre := copyDict(thread.Local(predeclaredKey))

	if _, err := starlark.ExecFileOptions(dialect(), thread, PackFile, source.Content, pre); err != nil {
		diag := errorDiagnostic(err)

		return nil, fmt.Errorf("%s:%d:%d: %w", diag.File, diag.Line, diag.Col, err)
	}

	if manifest == nil {
		return nil, fmt.Errorf("%s %w", PackFile, errNoPackCall)
	}

	return manifest, nil
}

// errorDiagnostic is the position of an evaluation error, as a diagnostic.
func errorDiagnostic(err error) check.Diagnostic {
	diag := check.Diagnostic{Severity: check.SevError, Code: check.CodeEvalFailed}

	// The parser returns its Error by value; the evaluator by pointer.
	var (
		syntaxErr syntax.Error
		evalErr   *starlark.EvalError
	)

	switch {
	case errors.As(err, &syntaxErr):
		diag.File, diag.Line, diag.Col = stdpath.Base(syntaxErr.Pos.Filename()),
			int(syntaxErr.Pos.Line), int(syntaxErr.Pos.Col)
		diag.Message = syntaxErr.Msg
	case errors.As(err, &evalErr):
		fr := evalErr.CallStack.At(0)
		diag.File, diag.Line, diag.Col = stdpath.Base(fr.Pos.Filename()), int(fr.Pos.Line), int(fr.Pos.Col)

		diag.Message = evalErr.Msg
		if len(evalErr.CallStack) > 1 {
			diag.Message += " (" + bareStack(evalErr.CallStack.String()) + ")"
		}
	default:
		diag.Message = err.Error()
	}

	return diag
}

// modulePlace is a position's module in a call stack's text:
// `File "owner/name@version/path.star"`.
var modulePlace = regexp.MustCompile(`File "(?:[^/"]+/)+[^/"]+@[^/"]+/([^/"]+)"`)

// bareStack is a call stack's text with every file named as the editor
// opens it: the file alone, not its place in the closure.
func bareStack(stack string) string {
	return modulePlace.ReplaceAllString(stack, `File "$1"`)
}

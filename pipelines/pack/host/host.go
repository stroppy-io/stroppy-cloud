// Package host is the Starlark host: it evaluates a package from a pinned
// closure (owner/name@vN -> version + files by sha256), loads modules only
// from that closure (tenant isolation is the resolver's: what is not in
// the closure does not exist), and bounds every evaluation (steps, time,
// output). The server runs these operations in the executor process
// (pack/exec); the CLI and tests may run them in-process.
package host

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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

// Limits bound one evaluation.
type Limits struct {
	// MaxSteps is the Starlark step budget (thread.SetMaxExecutionSteps).
	MaxSteps uint64
	// Timeout cancels the evaluation after this long.
	Timeout time.Duration
	// MaxOutputBytes caps a result's JSON encoding.
	MaxOutputBytes int
}

// DefaultLimits are the limits of the executor and the CLI.
var DefaultLimits = Limits{MaxSteps: 50_000_000, Timeout: 60 * time.Second, MaxOutputBytes: 8 << 20}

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
	m, ok := c[addr]
	return m, ok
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
}

// Host evaluates packages from one closure with one ABI.
type Host struct {
	Reg       *abi.Registry
	Providers map[string]Provider
	Limits    Limits
	// manifest is the package's pack(...) once its pack.star ran: tests
	// loaded later (a *_test.star loading its package) take their pack
	// from it.
	manifest *abi.Manifest
	cache    map[string]starlark.StringDict
	loading  map[string]bool
}

// New builds a host over the ABI with the given providers and limits. A
// Host runs one operation at a time; Evaluate and TestPackage reset its
// module cache.
func New(providers map[string]Provider, limits Limits) *Host {
	if providers == nil {
		providers = map[string]Provider{}
	}
	return &Host{Reg: abi.NewRegistry(abi.Default().Modules, providerModules(providers)), Providers: providers, Limits: limits, cache: map[string]starlark.StringDict{}, loading: map[string]bool{}}
}

func providerModules(p map[string]Provider) map[string]*abi.Module {
	out := make(map[string]*abi.Module, len(p))
	for name, p := range p {
		out[name] = p.Module
	}
	return out
}

// thread prepares a thread with the loader, the predeclared bindings and
// the limits; the returned function stops the timeout watchdog.
func (h *Host) thread(name string, closure Closure, extra starlark.StringDict) (*starlark.Thread, func(), error) {
	pre := builtins.Predeclared()
	mods, err := builtins.Modules(h.Reg, decl.Impls(), abi.ModTest, abi.ModStand, abi.ModSource, abi.ModUI)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range mods {
		pre[k] = v
	}
	for k, v := range extra {
		pre[k] = v
	}
	thread := &starlark.Thread{Name: name, Load: h.loader(closure)}
	thread.SetLocal(predeclaredKey, pre)
	if h.Limits.MaxSteps > 0 {
		thread.SetMaxExecutionSteps(h.Limits.MaxSteps)
	}
	stop := func() {}
	if h.Limits.Timeout > 0 {
		timer := time.AfterFunc(h.Limits.Timeout, func() {
			thread.Cancel(fmt.Sprintf("evaluation exceeded %s", h.Limits.Timeout))
		})
		stop = func() { timer.Stop() }
	}
	return thread, stop, nil
}

const predeclaredKey = "pack.host.predeclared"

// loader resolves every load(): a package path owner/name@vN/path.star
// from the closure, a relative path inside the current module, or a
// builtin module (@test, @provider/<name>).
func (h *Host) loader(closure Closure) func(*starlark.Thread, string) (starlark.StringDict, error) {
	return func(thread *starlark.Thread, module string) (starlark.StringDict, error) {
		switch {
		case strings.HasPrefix(module, "@"):
			return h.builtin(module)
		case strings.Contains(module, "@"):
			return h.loadFile(thread, closure, module)
		default:
			// Relative to the file being loaded: the loader tracks the
			// current module in the thread.
			cur := currentModule(thread)
			if cur == "" {
				return nil, fmt.Errorf("load %q: relative loads need a module file", module)
			}
			return h.loadFile(thread, closure, cur+"/"+module)
		}
	}
}

const currentModuleKey = "pack.host.module"

// builtin returns a builtin module by its load name.
func (h *Host) builtin(module string) (starlark.StringDict, error) {
	if _, ok := h.Reg.Module(module); !ok {
		return nil, fmt.Errorf("unknown module %q", module)
	}
	var impls builtins.Impls
	switch p, isProvider := strings.CutPrefix(module, abi.ProviderPrefix); {
	case isProvider:
		prov, ok := h.Providers[p]
		if !ok {
			return nil, fmt.Errorf("unknown provider module %q", module)
		}
		impls = prov.Impls
	case module == abi.ModTesting:
		impls = testing.Impls()
	default:
		impls = decl.Impls()
	}
	return builtins.Module(h.Reg, impls, module)
}

// loadFile loads owner/name@vN/path.star from the closure.
func (h *Host) loadFile(thread *starlark.Thread, closure Closure, addr string) (starlark.StringDict, error) {
	mod, file, err := version.ParseAddress(addr)
	if err != nil {
		return nil, fmt.Errorf("load %q: %w", addr, err)
	}
	m, ok := closure.Get(mod.String())
	if !ok {
		return nil, fmt.Errorf("load %q: module not found in the closure", addr)
	}
	f, ok := m.Files[file]
	if !ok {
		return nil, fmt.Errorf("load %q: no such file in %s", addr, mod)
	}
	key := mod.String() + "/" + file
	if g, ok := h.cache[key]; ok {
		return g, nil
	}
	if h.loading[key] {
		return nil, fmt.Errorf("load %q: cycle", addr)
	}
	h.loading[key] = true
	defer delete(h.loading, key)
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
	g, err := starlark.ExecFileOptions(dialect, thread, file, f.Content, pre)
	if err != nil {
		return nil, err
	}
	g.Freeze()
	if err := h.finalize(g, mod, file); err != nil {
		return nil, err
	}
	h.cache[key] = g
	return g, nil
}

const currentFileKey = "pack.host.file"

// execFile runs one file of a module with the thread's predeclared bindings.
func (h *Host) execFile(thread *starlark.Thread, closure Closure, mod version.Module, file string, extra starlark.StringDict) (starlark.StringDict, error) {
	m, ok := closure.Get(mod.String())
	if !ok {
		return nil, fmt.Errorf("module %s not found in the closure", mod)
	}
	f, ok := m.Files[file]
	if !ok {
		return nil, fmt.Errorf("%s/%s: no such file in the package", mod, file)
	}
	pre := copyDict(thread.Local(predeclaredKey))
	for k, v := range extra {
		pre[k] = v
	}
	thread.SetLocal(currentModuleKey, mod.String())
	thread.SetLocal(currentFileKey, file)
	g, err := starlark.ExecFileOptions(dialect, thread, file, f.Content, pre)
	if err != nil {
		return nil, err
	}
	if err := h.finalize(g, mod, file); err != nil {
		return nil, err
	}
	return g, nil
}

// finalize completes every test a file exports: its pack (from the
// manifest), its address and its form.
func (h *Host) finalize(g starlark.StringDict, mod version.Module, file string) error {
	if h.manifest == nil {
		return nil
	}
	for _, v := range g {
		t, ok := decl.TestOf(v)
		if !ok || t.Pack != nil {
			continue
		}
		t.Pack = h.manifest
		t.Module = mod.Path() + "@" + h.manifest.Version + "/" + file
		if err := decl.BuildSchema(t); err != nil {
			return err
		}
	}
	return nil
}

// currentModule is the module of the file being loaded.
func currentModule(thread *starlark.Thread) string {
	if s, ok := thread.Local(currentModuleKey).(string); ok {
		return s
	}
	return ""
}

// reset clears the module cache for a new operation.
func (h *Host) reset() {
	h.cache = map[string]starlark.StringDict{}
	h.loading = map[string]bool{}
	h.manifest = nil
}

// dialect is the Starlark every package file is written in: sets, while
// loops and top-level control flow on, global reassignment off.
var dialect = &syntax.FileOptions{Set: true, While: true, TopLevelControl: true}

// copyDict copies the thread's predeclared bindings (any) so a file's
// extras do not leak into the next.
func copyDict(v any) starlark.StringDict {
	out := starlark.StringDict{}
	if d, ok := v.(starlark.StringDict); ok {
		for k, x := range d {
			out[k] = x
		}
	}
	return out
}

// NewFile hashes content into a closure file; the path must be a valid
// package path (path.ParsePath), which is what keeps a closure inside its
// directory.
func NewFile(name string, content []byte) (File, error) {
	p, err := path.ParsePath(name)
	if err != nil {
		return File{}, err
	}
	sum := sha256.Sum256(content)
	return File{Path: p, SHA256: hex.EncodeToString(sum[:]), Content: content}, nil
}

// validateClosure checks every path of every module before an operation
// touches the files.
func validateClosure(c Closure) error {
	for addr, m := range c {
		for name, f := range m.Files {
			if _, err := path.ParsePath(name); err != nil {
				return fmt.Errorf("%s: %w", addr, err)
			}
			if f.Path != "" && string(f.Path) != name {
				return fmt.Errorf("%s: %q: file %q: %w", addr, name, f.Path, path.ErrPath)
			}
		}
	}
	return nil
}

// ReadManifest evaluates a package's pack.star alone and returns its
// manifest: the resolver needs the dependencies before anything else
// can run.
func ReadManifest(files map[string]File) (*abi.Manifest, error) {
	f, ok := files[PackFile]
	if !ok {
		return nil, fmt.Errorf("no %s", PackFile)
	}
	h := New(nil, Limits{MaxSteps: 100_000, Timeout: 10 * time.Second})
	packBuiltin, err := builtins.Module(h.Reg, decl.Impls(), abi.ModPack)
	if err != nil {
		return nil, err
	}
	thread, stop, err := h.thread(PackFile, Closure{}, starlark.StringDict{"pack": packBuiltin["pack"]})
	if err != nil {
		return nil, err
	}
	defer stop()
	var m *abi.Manifest
	defer decl.WithManifest(thread, &m)()
	if _, err := starlark.ExecFileOptions(dialect, thread, PackFile, f.Content, copyDict(thread.Local(predeclaredKey))); err != nil {
		d := errorDiagnostic(err)
		return nil, fmt.Errorf("%s:%d:%d: %s", d.File, d.Line, d.Col, d.Message)
	}
	if m == nil {
		return nil, fmt.Errorf("%s does not call pack(...)", PackFile)
	}
	return m, nil
}

// Position of an evaluation error, as a diagnostic.
func errorDiagnostic(err error) check.Diagnostic {
	d := check.Diagnostic{Severity: check.SevError, Code: check.CodeEvalFailed}
	var se *syntax.Error
	var ee *starlark.EvalError
	switch {
	case errors.As(err, &se):
		d.File, d.Line, d.Col = se.Pos.Filename(), int(se.Pos.Line), int(se.Pos.Col)
		d.Message = se.Msg
	case errors.As(err, &ee):
		fr := ee.CallStack.At(0)
		d.File, d.Line, d.Col = fr.Pos.Filename(), int(fr.Pos.Line), int(fr.Pos.Col)
		d.Message = ee.Msg
		if len(ee.CallStack) > 1 {
			d.Message += " (" + ee.CallStack.String() + ")"
		}
	default:
		d.Message = err.Error()
	}
	return d
}

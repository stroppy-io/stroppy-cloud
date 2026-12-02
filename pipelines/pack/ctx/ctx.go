// Package ctx is the primitives of run(ctx, i, st) (§11.2). The
// descriptors live in the ABI; here is the recording fake of `pack test`
// (`@testing` t.fake_ctx): every call is recorded, results instead of
// exceptions, fail does not abort. The pipeline interpreter (1.4) gives the
// same descriptors their acting bodies.
package ctx

import (
	"fmt"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// Action is one recorded call.
type Action struct {
	Kind string // step, container, fail, ...
	Pos  abi.Position
	Args starlark.StringDict
}

// Fake is the recording ctx of a test.
type Fake struct {
	actions []Action
	// Files are read by ctx.file.read: path -> content.
	Files map[string]string
	// Inputs override the test's defaults for the run (t.failed reads them).
	Inputs map[string]starlark.Value
	// ExitCode is what every container and command returns.
	ExitCode int
}

// NewFake builds a recording ctx.
func NewFake() *Fake {
	return &Fake{Files: map[string]string{}, Inputs: starlark.StringDict{}, ExitCode: 0}
}

// Actions are the recorded calls in order.
func (f *Fake) Actions() []Action { return f.actions }

// Steps are the keys of the steps ctx.step was called with.
func (f *Fake) Steps() []string {
	var out []string
	for _, a := range f.actions {
		if a.Kind == "step" {
			o, _ := builtins.AsObject(a.Args["s"], abi.TStep)
			out = append(out, o.Key())
		}
	}
	return out
}

// Failures are the keys ctx.fail was called with.
func (f *Fake) Failures() []string {
	var out []string
	for _, a := range f.actions {
		if a.Kind == "fail" {
			o, _ := builtins.AsObject(a.Args["failure"], abi.TFailure)
			out = append(out, o.Key())
		}
	}
	return out
}

// FailedWith reports whether ctx.fail was called with the key.
func (f *Fake) FailedWith(key string) bool {
	for _, k := range f.Failures() {
		if k == key {
			return true
		}
	}
	return false
}

// Of returns the actions of a kind.
func (f *Fake) Of(kind string) []Action {
	var out []Action
	for _, a := range f.actions {
		if a.Kind == kind {
			out = append(out, a)
		}
	}
	return out
}

// Saved are the files ctx.save stored: file key -> content.
func (f *Fake) Saved() map[string]starlark.Value {
	out := map[string]starlark.Value{}
	for _, a := range f.Of("save") {
		o, _ := builtins.AsObject(a.Args["file"], abi.TFile)
		out[o.Key()] = a.Args["content"]
	}
	return out
}

// Records are the ctx.record calls: measure key -> value per call.
func (f *Fake) Records() []map[string]starlark.Value {
	var out []map[string]starlark.Value
	for _, a := range f.Of("record") {
		m := map[string]starlark.Value{}
		d, ok := a.Args["values"].(*starlark.Dict)
		if !ok {
			continue
		}
		for _, kv := range d.Items() {
			if o, ok := builtins.AsObject(kv[0], abi.TMeasure); ok {
				m[o.Key()] = kv[1]
			}
		}
		out = append(out, m)
	}
	return out
}

// Impls are the recording bodies of every ctx primitive.
func (f *Fake) Impls() builtins.Impls {
	m := builtins.Impls{}
	record := func(kind string) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
			f.actions = append(f.actions, Action{Kind: kind, Pos: builtins.Pos(thread), Args: a})
			return starlark.None, nil
		}
	}
	for _, kind := range []string{"step", "sleep", "snapshot", "pause", "wait.tcp", "wait.ready", "wait.until", "files.write"} {
		m[abi.ModCtx+".ctx."+kind] = record(kind)
	}
	for _, lvl := range []string{"debug", "info", "warn", "error"} {
		m[abi.ModCtx+".ctx.log."+lvl] = record("log." + lvl)
	}
	m[abi.ModCtx+".ctx.container"] = f.container("container")
	m[abi.ModCtx+".ctx.start"] = f.start
	m[abi.ModCtx+".ctx.wait.done"] = f.waitDone
	m[abi.ModCtx+".ctx.command"] = f.container("command")
	m[abi.ModCtx+".ctx.file.read"] = f.fileRead
	m[abi.ModCtx+".ctx.net.probe"] = f.probe
	m[abi.ModCtx+".ctx.parallel"] = f.parallel
	m[abi.ModCtx+".ctx.record"] = f.record
	m[abi.ModCtx+".ctx.save"] = record("save")
	m[abi.ModCtx+".ctx.fail"] = f.fail
	return m
}

// fail records the failure and aborts the run as the interpreter does:
// the thread is cancelled with the failure's key, so nothing after the
// call runs.
func (f *Fake) fail(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.actions = append(f.actions, Action{Kind: "fail", Pos: builtins.Pos(thread), Args: a})
	o, _ := builtins.AsObject(a["failure"], abi.TFailure)
	thread.Cancel("fail: " + o.Key())
	return starlark.None, nil
}

// Value is the ctx record Starlark code calls.
func (f *Fake) Value() (starlark.Value, error) {
	impls := f.Impls()
	module, err := builtins.Module(abi.Default(), impls, abi.ModCtx)
	if err != nil {
		return nil, err
	}
	o, ok := builtins.AsObject(module["ctx"], abi.TCtx)
	if !ok {
		return nil, fmt.Errorf("ctx module is not a record")
	}
	builtins.SetPayload(o, f)
	return o, nil
}

func result(ok bool, code int, out string) starlark.Value {
	return builtins.NewObject(abi.TResult, "", starlark.StringDict{
		"ok": starlark.Bool(ok), "exit_code": starlark.MakeInt(code), "stderr_tail": starlark.String(""), "out": starlark.String(out),
	}, nil, nil, abi.Position{})
}

func (f *Fake) container(kind string) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		f.actions = append(f.actions, Action{Kind: kind, Pos: builtins.Pos(thread), Args: a})
		out, _ := starlark.AsString(a["out"])
		return result(f.ExitCode == 0, f.ExitCode, out), nil
	}
}

func (f *Fake) start(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.actions = append(f.actions, Action{Kind: "start", Pos: builtins.Pos(thread), Args: a})
	return builtins.NewObject(abi.TJobHandle, "", a, nil, &Job{}, builtins.Pos(thread)), nil
}

// Job is a started container of the fake.
type Job struct{}

func (f *Fake) waitDone(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.actions = append(f.actions, Action{Kind: "wait.done", Pos: builtins.Pos(thread), Args: a})
	j, ok := builtins.AsObject(a["job"], abi.TJobHandle)
	out := ""
	if !ok {
		return nil, fmt.Errorf("wait.done: job: want a started container")
	}
	if true {
		out, _ = starlark.AsString(j.Field("out"))
	}
	return result(f.ExitCode == 0, f.ExitCode, out), nil
}

func (f *Fake) fileRead(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.actions = append(f.actions, Action{Kind: "file.read", Pos: builtins.Pos(thread), Args: a})
	path, _ := starlark.AsString(a["path"])
	text, ok := f.Files[path]
	fields := starlark.StringDict{"ok": starlark.Bool(ok), "text": starlark.String(text), "error": starlark.String("")}
	if !ok {
		fields["error"] = starlark.String("no such file: " + path)
	}
	return builtins.NewObject(abi.TFileResult, "", fields, nil, nil, builtins.Pos(thread)), nil
}

func (f *Fake) probe(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.actions = append(f.actions, Action{Kind: "net.probe", Pos: builtins.Pos(thread), Args: a})
	return builtins.NewObject(abi.TProbe, "", starlark.StringDict{"ok": starlark.True, "latency_ms": starlark.Float(0.2)}, nil, nil, builtins.Pos(thread)), nil
}

func (f *Fake) parallel(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.actions = append(f.actions, Action{Kind: "parallel", Pos: builtins.Pos(thread), Args: a})
	fns, ok := builtins.AsList(a["fns"])
	if !ok {
		return nil, fmt.Errorf("parallel: fns: want list")
	}
	out := make([]starlark.Value, 0, fns.Len())
	for i := range fns.Len() {
		v, err := starlark.Call(thread, fns.Index(i), nil, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return starlark.NewList(out), nil
}

func (f *Fake) record(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	if err := checkMeasures(a["values"]); err != nil {
		return nil, err
	}
	f.actions = append(f.actions, Action{Kind: "record", Pos: builtins.Pos(thread), Args: a})
	return starlark.None, nil
}

// checkMeasures refuses a value keyed by anything but a declared measure:
// the same rule the run follows (§7.3).
func checkMeasures(v starlark.Value) error {
	d, ok := v.(*starlark.Dict)
	if !ok {
		return fmt.Errorf("record: values: want dict")
	}
	for _, kv := range d.Items() {
		o, ok := builtins.AsObject(kv[0], abi.TMeasure)
		if !ok {
			return fmt.Errorf("record: %s is not a measure", kv[0])
		}
		_ = o
		if _, ok := builtins.Number(kv[1]); !ok {
			return fmt.Errorf("record: %s: got %s, want a number", kv[0], kv[1].Type())
		}
	}
	return nil
}

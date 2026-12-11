// Package ctx is the primitives of run(ctx, i, st) (§11.2). The
// descriptors live in the ABI; here is the recording fake of `pack test`
// (`@testing` t.fake_ctx): every call is recorded, results instead of
// exceptions, fail does not abort. The pipeline interpreter (1.4) gives the
// same descriptors their acting bodies.
package ctx

import (
	"errors"
	"fmt"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/jsonomit"
)

// hostWorkspace is the run's directory on the machine in the fake.
const hostWorkspace = "/ws"

// errNoSuchFile is a file the fake's machine does not hold; errSaveSource is
// a ctx.save that named neither content nor a machine's file.
var (
	errNoSuchFile = errors.New("no such file")
	errSaveSource = errors.New("content, or a machine and a path")
)

// probeLatency is the fake's answer to a network probe, in milliseconds.
const probeLatency = 0.2

// Action is one recorded call.
type Action struct {
	Kind string // step, container, fail, ...
	Pos  abi.Position
	Args starlark.StringDict
}

// Errors of the fake.
var (
	errCtxNotRecord = errors.New("ctx module is not a record")
	errWantStarted  = errors.New("wait.done: job: want a started container")
	errParallelFns  = errors.New("parallel: fns: want list")
	errRecordDict   = errors.New("record: values: want dict")
	errNotMeasure   = errors.New("is not a measure")
	errWantNumber   = errors.New("want a number")
)

// Fake is the recording ctx of a test.
type Fake struct {
	actions []Action
	// Files are read by ctx.file.read: path -> content.
	Files map[string]string
	// Inputs override the test's defaults for the run (t.failed reads them).
	Inputs map[string]starlark.Value
	// ExitCode is what every container and command returns.
	ExitCode int
	// Collector is what ctx.collector answers: the collector of every
	// machine, empty when nothing collects.
	Collector string
}

// NewFake builds a recording ctx.
func NewFake() *Fake {
	return &Fake{Files: map[string]string{}, Inputs: starlark.StringDict{}, ExitCode: 0}
}

// Actions are the recorded calls in order.
func (f *Fake) Actions() []Action { return f.actions }

// keysOf is the keys of the objects an argument names, over the actions of a kind.
func (f *Fake) keysOf(kind, arg, typ string) []string {
	out := make([]string, 0, len(f.actions))

	for _, action := range f.Of(kind) {
		obj, _ := builtins.AsObject(action.Args[arg], typ)
		out = append(out, obj.Key())
	}

	return out
}

// Window is one window an action carried: its step and name.
type Window struct {
	Step string
	Name string
}

// carriesWindow reports an action that carries a window (step = ...).
func carriesWindow(kind string) bool {
	return kind == "container" || kind == "start" || kind == "command" || kind == "sleep"
}

// Windows are the windows the actions carried, in the order they opened.
func (f *Fake) Windows() []Window {
	var out []Window

	for _, action := range f.actions {
		if !carriesWindow(action.Kind) {
			continue
		}

		phases, _ := decl.PhasesOf(action.Args["step"], action.Args["expected"])
		name, _ := starlark.AsString(action.Args["name"])

		for _, phase := range phases {
			out = append(out, Window{Step: phase.Key(), Name: name})
		}
	}

	return out
}

// Steps are the keys of the windows the actions carried, in order.
func (f *Fake) Steps() []string {
	windows := f.Windows()
	out := make([]string, 0, len(windows))

	for _, window := range windows {
		out = append(out, window.Step)
	}

	return out
}

// Failures are the keys ctx.fail was called with.
func (f *Fake) Failures() []string { return f.keysOf("fail", "failure", abi.TFailure) }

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

	for _, action := range f.actions {
		if action.Kind == kind {
			out = append(out, action)
		}
	}

	return out
}

// Saved are the files ctx.save stored: file key -> content. A file saved
// from a machine is its text as the fake's machine holds it.
func (f *Fake) Saved() map[string]starlark.Value {
	out := map[string]starlark.Value{}

	for _, action := range f.Of("save") {
		file, _ := builtins.AsObject(action.Args["file"], abi.TFile)

		content := action.Args["content"]
		if content == nil || builtins.IsNone(content) {
			path, _ := starlark.AsString(action.Args["path"])
			content = starlark.String(f.Files[path])
		}

		out[file.Key()] = content
	}

	return out
}

// Records are the ctx.record calls: measure key -> value per call.
func (f *Fake) Records() []map[string]starlark.Value {
	var out []map[string]starlark.Value

	for _, action := range f.Of("record") {
		values := map[string]starlark.Value{}

		dict, isDict := action.Args["values"].(*starlark.Dict)
		if !isDict {
			continue
		}

		for _, item := range dict.Items() {
			if measure, isMeasure := builtins.AsObject(item[0], abi.TMeasure); isMeasure {
				values[measure.Key()] = item[1]
			}
		}

		out = append(out, values)
	}

	return out
}

// collectorOf is the fake's ctx.collector: the collector of every machine
// is the one the test gave, so a package's config is checked against it.
func (f *Fake) collectorOf(thread *starlark.Thread, _ map[string]starlark.Value) (starlark.Value, error) {
	return builtins.NewObject(abi.TCollector, "", starlark.StringDict{
		"endpoint": starlark.String(f.Collector),
	}, nil, nil, builtins.Pos(thread)), nil
}

// Impls are the recording bodies of every ctx primitive.
func (f *Fake) Impls() builtins.Impls {
	impls := builtins.Impls{}

	record := func(kind string) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
			f.actions = append(f.actions, Action{Kind: kind, Pos: builtins.Pos(thread), Args: a})

			return starlark.None, nil
		}
	}

	plain := []string{"snapshot", "wait.tcp", "wait.ready", "wait.until", "files.write"}
	for _, kind := range plain {
		impls[abi.ModCtx+".ctx."+kind] = record(kind)
	}

	for _, lvl := range []string{"debug", "info", "warn", "error"} {
		impls[abi.ModCtx+".ctx.log."+lvl] = record("log." + lvl)
	}

	impls[abi.ModCtx+".ctx.sleep"] = f.sleep
	impls[abi.ModCtx+".ctx.container"] = f.container("container")
	impls[abi.ModCtx+".ctx.start"] = f.start
	impls[abi.ModCtx+".ctx.wait.done"] = f.waitDone
	impls[abi.ModCtx+".ctx.command"] = f.container("command")
	impls[abi.ModCtx+".ctx.file.read"] = f.fileRead
	impls[abi.ModCtx+".ctx.net.probe"] = f.probe
	impls[abi.ModCtx+".ctx.parallel"] = f.parallel
	impls[abi.ModCtx+".ctx.record"] = f.record
	impls[abi.ModCtx+".ctx.save"] = f.save
	impls[abi.ModCtx+".ctx.fail"] = f.fail
	impls[abi.ModCtx+".ctx.collector"] = f.collectorOf

	return impls
}

// fail records the failure and aborts the run as the interpreter does:
// the thread is canceled with the failure's key, so nothing after the
// call runs.
func (f *Fake) fail(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.actions = append(f.actions, Action{Kind: "fail", Pos: builtins.Pos(thread), Args: a})
	failure, _ := builtins.AsObject(a["failure"], abi.TFailure)
	thread.Cancel("fail: " + failure.Key())

	return starlark.None, nil
}

// Value is the ctx record Starlark code calls.
func (f *Fake) Value() (starlark.Value, error) {
	impls := f.Impls()

	module, err := builtins.Module(abi.Default(), impls, abi.ModCtx)
	if err != nil {
		return nil, err
	}

	record, isRecord := builtins.AsObject(module["ctx"], abi.TCtx)
	if !isRecord {
		return nil, errCtxNotRecord
	}

	builtins.SetPayload(record, f)

	return record, nil
}

// result is the fake's answer to a container or command.
func result(ok bool, code int, out string) starlark.Value {
	fields := starlark.StringDict{
		"ok": starlark.Bool(ok), "exit_code": starlark.MakeInt(code),
		"stderr_tail": starlark.String(""), "stdout": starlark.String(""), "out": starlark.String(out),
	}

	return builtins.NewObject(abi.TResult, "", fields, nil, nil, abi.Position{})
}

// recordAction appends a call to the record.
func (f *Fake) recordAction(thread *starlark.Thread, kind string, a map[string]starlark.Value) {
	f.actions = append(f.actions, Action{Kind: kind, Pos: builtins.Pos(thread), Args: a})
}

// act records an action that carries a window; the window must be well
// formed, as the run requires.
func (f *Fake) act(thread *starlark.Thread, kind string, a map[string]starlark.Value) error {
	if _, err := decl.PhasesOf(a["step"], a["expected"]); err != nil {
		return fmt.Errorf("%s: %w", kind, err)
	}

	f.recordAction(thread, kind, a)

	return nil
}

func (f *Fake) sleep(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return starlark.None, f.act(thread, "sleep", a)
}

func (f *Fake) container(kind string) func(
	thread *starlark.Thread, a map[string]starlark.Value,
) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		if err := f.act(thread, kind, a); err != nil {
			return nil, err
		}

		out, _ := starlark.AsString(a["out"])

		return result(f.ExitCode == 0, f.ExitCode, hostOut(out)), nil
	}
}

func (f *Fake) start(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	if err := f.act(thread, "start", a); err != nil {
		return nil, err
	}

	return builtins.NewObject(abi.TJobHandle, "", a, nil, &Job{}, builtins.Pos(thread)), nil
}

// Job is a started container of the fake.
type Job struct{}

func (f *Fake) waitDone(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.recordAction(thread, "wait.done", a)

	job, isJob := builtins.AsObject(a["job"], abi.TJobHandle)
	if !isJob {
		return nil, errWantStarted
	}

	out, _ := starlark.AsString(job.Field("out"))

	return result(f.ExitCode == 0, f.ExitCode, hostOut(out)), nil
}

// hostOut is where the machine holds a container's output directory: its
// own path under the run's workspace, as in a run — result.out is that
// path, never the one the container sees. A test names its files by it.
func hostOut(out string) string {
	if out == "" {
		return ""
	}

	return hostWorkspace + out
}

func (f *Fake) fileRead(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	// The members the run omits go before the answer, as the agent does.
	omit := omitOf(args)
	if err := jsonomit.Check(omit); err != nil {
		return nil, err
	}

	f.recordAction(thread, "file.read", args)
	path, _ := starlark.AsString(args["path"])
	text, found := f.Files[path]

	if found && len(omit) > 0 {
		reduced, err := jsonomit.Omit([]byte(text), omit)
		if err != nil {
			return nil, fmt.Errorf("ctx.file.read %s: %w", path, err)
		}

		text = string(reduced)
	}

	fields := starlark.StringDict{"ok": starlark.Bool(found), "text": starlark.String(text), "error": starlark.String("")}
	if !found {
		fields["error"] = starlark.String(fmt.Errorf("%w: %s", errNoSuchFile, path).Error())
	}

	return builtins.NewObject(abi.TFileResult, "", fields, nil, nil, builtins.Pos(thread)), nil
}

// omitOf is the omit argument of a file read: a list of paths.
func omitOf(args map[string]starlark.Value) []string {
	list, isList := args["omit"].(*starlark.List)
	if !isList {
		return nil
	}

	out := make([]string, 0, list.Len())
	for i := range list.Len() {
		path, _ := starlark.AsString(list.Index(i))
		out = append(out, path)
	}

	return out
}

// save records a saved file: its content, or the machine and the path of
// the file it is stored from — as the run asks for a machine's file, and
// refuses a save that names neither.
func (f *Fake) save(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	if content := args["content"]; content != nil && !builtins.IsNone(content) {
		f.recordAction(thread, "save", args)

		return starlark.None, nil
	}

	path, _ := starlark.AsString(args["path"])
	if builtins.IsNone(args["m"]) || path == "" {
		return nil, errSaveSource
	}

	if _, found := f.Files[path]; !found {
		return nil, fmt.Errorf("%w: %s", errNoSuchFile, path)
	}

	f.recordAction(thread, "save", args)

	return starlark.None, nil
}

func (f *Fake) probe(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.recordAction(thread, "net.probe", a)

	fields := starlark.StringDict{"ok": starlark.True, "latency_ms": starlark.Float(probeLatency)}

	return builtins.NewObject(abi.TProbe, "", fields, nil, nil, builtins.Pos(thread)), nil
}

func (f *Fake) parallel(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f.recordAction(thread, "parallel", a)

	fns, isList := builtins.AsList(a["fns"])
	if !isList {
		return nil, errParallelFns
	}

	out := make([]starlark.Value, 0, fns.Len())
	for i := range fns.Len() {
		value, err := starlark.Call(thread, fns.Index(i), nil, nil)
		if err != nil {
			return nil, fmt.Errorf("parallel: fn %d: %w", i, err)
		}

		out = append(out, value)
	}

	return starlark.NewList(out), nil
}

func (f *Fake) record(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	if err := checkMeasures(a["values"]); err != nil {
		return nil, err
	}

	f.recordAction(thread, "record", a)

	return starlark.None, nil
}

// checkMeasures refuses a value keyed by anything but a declared measure:
// the same rule the run follows (§7.3).
func checkMeasures(v starlark.Value) error {
	dict, isDict := v.(*starlark.Dict)
	if !isDict {
		return errRecordDict
	}

	for _, item := range dict.Items() {
		_, isMeasure := builtins.AsObject(item[0], abi.TMeasure)
		if !isMeasure {
			return fmt.Errorf("record: %s: %w", item[0], errNotMeasure)
		}

		if _, isNumber := builtins.Number(item[1]); !isNumber {
			return fmt.Errorf("record: %s: got %s: %w", item[0], item[1].Type(), errWantNumber)
		}
	}

	return nil
}

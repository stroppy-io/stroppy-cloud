// Package decl holds the bodies of the declaring primitives: @pack,
// @test, @stand, @source and @ui. Each constructor checks its arguments
// against the ABI descriptor (builtins.Unpack), builds the typed shape and
// returns an Object carrying both. Extraction (StandOf), the launch form
// (schema.go), pages defaults (pages.go) and the manifest live here too.
package decl

import (
	"fmt"
	"strings"
	"time"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/path"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Impls returns every declaring builtin's body, keyed for builtins.Module.
func Impls() builtins.Impls {
	m := builtins.Impls{}
	add := func(module, name string, body func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error)) {
		m[module+"."+name] = body
	}
	add(abi.ModPack, "pack", packBuiltin)
	add(abi.ModTest, "test", testBuiltin)
	add(abi.ModTest, "step", stepBuiltin)
	add(abi.ModTest, "progress", progressBuiltin)
	add(abi.ModTest, "measure", measureBuiltin)
	add(abi.ModTest, "alert", alertBuiltin)
	add(abi.ModTest, "file", fileBuiltin)
	add(abi.ModTest, "failure", keyedBuiltin(abi.TFailure, func(key string, a map[string]starlark.Value) any {
		return &abi.Failure{Key: key, Params: strList(a["params"])}
	}))
	add(abi.ModTest, "refusal", refusalBuiltin)
	add(abi.ModTest, "rank", rankBuiltin)
	add(abi.ModTest, "rule", ruleBuiltin)
	add(abi.ModTest, "refuse", refuseBuiltin)
	for _, name := range []string{"hw_class", "hw_fingerprint", "origin", "provider"} {
		add(abi.ModTest, name, labelBuiltin(name))
	}
	add(abi.ModTest, "minutes", durationBuiltin(60))
	add(abi.ModTest, "seconds", durationBuiltin(1))
	add(abi.ModTest, "input.int", inputBuiltin("int", intInput))
	add(abi.ModTest, "input.float", inputBuiltin("float", floatInput))
	add(abi.ModTest, "input.bool", inputBuiltin("bool", boolInput))
	add(abi.ModTest, "input.string", inputBuiltin("string", stringInput))
	add(abi.ModTest, "input.text", inputBuiltin("text", stringInput))
	add(abi.ModTest, "input.choice", inputBuiltin("choice", choiceInput))
	add(abi.ModTest, "input.duration", inputBuiltin("duration", durationInput))
	add(abi.ModTest, "input.size", inputBuiltin("size", sizeInput))
	add(abi.ModStand, "role", roleBuiltin)
	add(abi.ModStand, "disk", diskBuiltin)
	add(abi.ModStand, "service", serviceBuiltin)
	add(abi.ModStand, "job", jobBuiltin)
	add(abi.ModStand, "host.sysctl", hostBuiltin("sysctl"))
	add(abi.ModStand, "host.sysfs", hostBuiltin("sysfs"))
	add(abi.ModStand, "host.dir", hostBuiltin("dir"))
	add(abi.ModStand, "host.unit", hostBuiltin("unit"))
	add(abi.ModStand, "host.mount", hostBuiltin("mount"))
	add(abi.ModStand, "link", linkBuiltin)
	add(abi.ModSource, "metric", sourceBuiltin(abi.SrcMetric, "query"))
	add(abi.ModSource, "cel", sourceBuiltin(abi.SrcCEL, "expr"))
	add(abi.ModSource, "log_counts", logCountsBuiltin)
	for _, fn := range []string{"avg", "max", "min", "p50", "p95", "p99", "last"} {
		add(abi.ModSource, fn, aggregateBuiltin(fn))
	}
	add(abi.ModUI, "pages", pagesBuiltin)
	add(abi.ModUI, "column", columnBuiltin)
	add(abi.ModUI, "var", varBuiltin)
	add(abi.ModUI, "fmt", fmtBuiltin)
	add(abi.ModUI, "section", sectionBuiltin)
	add(abi.ModUI, "grid", gridBuiltin)
	add(abi.ModUI, "tabs", tabsBuiltin)
	add(abi.ModUI, "steps", widgetBuiltin("steps"))
	add(abi.ModUI, "text", textBuiltin)
	add(abi.ModUI, "code", codeBuiltin)
	add(abi.ModUI, "logs", logsBuiltin)
	add(abi.ModUI, "file_link", fileWidgetBuiltin)
	add(abi.ModUI, "kv", kvBuiltin)
	add(abi.ModUI, "vega", vegaBuiltin)
	for _, kind := range []string{"stat", "chart", "sparkline", "table", "bargauge", "bar", "histogram", "percentiles", "heatmap", "state_timeline"} {
		add(abi.ModUI, kind, dataWidgetBuiltin(kind))
	}
	add(abi.ModUI, "checks", checksBuiltin)
	return m
}

func key(a map[string]starlark.Value) string {
	s, _ := starlark.AsString(a["key"])
	return s
}

// Refusal is a recorded refuse(...) of can_start.
type Refusal struct {
	Decl   *abi.Refusal
	Params map[string]string
}

const refusalsKey = "pack.decl.refusals"

// WithRefusals collects the refusals of the call's duration.
func WithRefusals(thread *starlark.Thread, sink *[]Refusal) func() {
	thread.SetLocal(refusalsKey, sink)
	return func() { thread.SetLocal(refusalsKey, nil) }
}

func refuseBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	o, _ := builtins.AsObject(a["refusal"], abi.TRefusal)
	refusal, err := of[*abi.Refusal](o)
	if err != nil {
		return nil, err
	}
	r := Refusal{Decl: refusal, Params: map[string]string{}}
	d, ok := a["params"].(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("refuse: params: want dict")
	}
	for _, kv := range d.Items() {
		k, _ := starlark.AsString(kv[0])
		r.Params[k] = kv[1].String()
	}
	sink := refusalsOf(thread)
	if sink == nil {
		return nil, fmt.Errorf("refuse: called outside can_start")
	}
	*sink = append(*sink, r)
	return starlark.None, nil
}

// of reads the typed payload of an object the descriptor already typed:
// a step carries *abi.Step. A miss is a programming error.
func of[T any](v starlark.Value) (T, error) { return builtins.PayloadAs[T](v) }

// refusalsOf reads the thread's refusal sink.
func refusalsOf(thread *starlark.Thread) *[]Refusal {
	if sink, ok := thread.Local(refusalsKey).(*[]Refusal); ok {
		return sink
	}
	return nil
}

// str, boolean and mustInt read typed arguments the descriptor already
// checked.
func str(a map[string]starlark.Value, name string) string {
	s, _ := starlark.AsString(a[name])
	return s
}

func boolean(a map[string]starlark.Value, name string) bool {
	b, ok := boolOf(a[name])
	return ok && b
}

// boolOf reads a bool through a type switch.
func boolOf(v starlark.Value) (value, ok bool) {
	if b, is := v.(starlark.Bool); is {
		return bool(b), true
	}
	return false, false
}

// strOr reads a string or its literal default.
func strOr(a map[string]starlark.Value, name, def string) string {
	if s, ok := starlark.AsString(a[name]); ok {
		return s
	}
	return def
}

func mustInt(a map[string]starlark.Value, name string) int {
	n, _ := builtins.Int(a[name])
	return n
}

func strList(v starlark.Value) []string {
	if builtins.IsNone(v) {
		return nil
	}
	out, err := builtins.StrList(v)
	if err != nil {
		return nil
	}
	return out
}

// obj builds the result Object of a constructor: the arguments are its fields.
func obj(typ, key string, a map[string]starlark.Value, payload any, thread *starlark.Thread) *builtins.Object {
	fields := starlark.StringDict{}
	for n, v := range a {
		fields[n] = v
	}
	return builtins.NewObject(typ, key, fields, nil, payload, pos(thread))
}

func pos(thread *starlark.Thread) abi.Position { return builtins.Pos(thread) }

func packBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	m := &abi.Manifest{
		Name: str(a, "name"), Version: str(a, "version"), ABI: mustInt(a, "abi"),
		Deps: map[string]string{}, Exports: strList(a["exports"]), Description: str(a, "description"), Pos: pos(thread),
	}
	if !builtins.IsNone(a["locales"]) {
		m.Locales = str(a, "locales")
	}
	d, ok := a["deps"].(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("pack: deps: want dict")
	}
	for _, kv := range d.Items() {
		k, _ := starlark.AsString(kv[0])
		mod, err := version.ParseModule(k)
		if err != nil {
			return nil, fmt.Errorf("pack: deps: %w", err)
		}
		v, _ := starlark.AsString(kv[1])
		if !version.Valid(v) {
			return nil, fmt.Errorf("pack: deps: %s: version %q is not X.Y.Z or X.Y.Z-rc.N", mod, v)
		}
		m.Deps[mod.String()] = v
	}
	if i := strings.IndexByte(m.Name, '/'); i <= 0 || i == len(m.Name)-1 || strings.Count(m.Name, "/") != 1 {
		return nil, fmt.Errorf("pack: name %q: want owner/name", m.Name)
	}
	if _, err := version.ParseModule(m.Name + "@v0"); err != nil {
		return nil, fmt.Errorf("pack: name: %w", err)
	}
	if err := m.Check(); err != nil {
		return nil, fmt.Errorf("pack: %w", err)
	}
	if len(m.Exports) == 0 {
		return nil, fmt.Errorf("pack: exports: at least one file")
	}
	for _, e := range m.Exports {
		if _, err := path.ParsePath(e); err != nil {
			return nil, fmt.Errorf("pack: exports: %q: %w", e, err)
		}
		if !strings.HasSuffix(e, ".star") {
			return nil, fmt.Errorf("pack: exports: %q: want a .star path inside the package", e)
		}
	}
	if m.Locales != "" {
		if _, err := path.ParsePath(m.Locales); err != nil {
			return nil, fmt.Errorf("pack: locales: %q: %w", m.Locales, err)
		}
	}
	if sink, ok := thread.Local(manifestKey).(**abi.Manifest); ok && sink != nil {
		*sink = m
	}
	return obj(abi.TManifest, "", a, m, thread), nil
}

// PackOf extracts the manifest of a pack(...) value.
func PackOf(v starlark.Value) (*abi.Manifest, bool) {
	o, ok := builtins.AsObject(v, abi.TManifest)
	if !ok {
		return nil, false
	}
	m, ok := o.Payload().(*abi.Manifest)
	return m, ok
}

const manifestKey = "pack.decl.manifest"

// WithManifest captures the manifest pack(...) declares during the call's
// duration: pack.star's one call is the package's manifest whether or not
// the file binds it to a name.
func WithManifest(thread *starlark.Thread, sink **abi.Manifest) func() {
	thread.SetLocal(manifestKey, sink)
	return func() { thread.SetLocal(manifestKey, nil) }
}

func stepBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	s := &abi.Step{Key: key(a), Pos: pos(thread)}
	if !builtins.IsNone(a["expected"]) {
		s.Expected = a["expected"]
	}
	if !builtins.IsNone(a["progress"]) {
		p, _ := builtins.AsObject(a["progress"], abi.TProgress)
		progress, perr := of[*abi.Progress](p)
		if perr != nil {
			return nil, perr
		}
		s.Progress = progress
	}
	return obj(abi.TStep, s.Key, a, s, thread), nil
}

func progressBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	p := &abi.Progress{}
	if !builtins.IsNone(a["ratio"]) {
		p.Ratio = a["ratio"]
	}
	if !builtins.IsNone(a["activities"]) {
		p.Activities = a["activities"]
	}
	return obj(abi.TProgress, "", a, p, thread), nil
}

func measureBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	m := &abi.Measure{Key: key(a), Unit: str(a, "unit"), Better: str(a, "better"), By: strList(a["by"]), Pos: pos(thread)}
	if !builtins.IsNone(a["series"]) {
		m.Series = a["series"]
	}
	if !builtins.IsNone(a["result"]) {
		ag, _ := builtins.AsObject(a["result"], abi.TAggregate)
		result, rerr := of[*abi.Aggregate](ag)
		if rerr != nil {
			return nil, rerr
		}
		m.Result = result
	}
	if m.Series == nil && m.Result != nil {
		return nil, fmt.Errorf("measure %q: result needs a series", m.Key)
	}
	self := obj(abi.TMeasure, m.Key, a, m, thread)
	self.SetAttrs(starlark.StringDict{
		"value":  bound("value", self, abi.SrcMeasureValue),
		"series": bound("series", self, abi.SrcMeasureSeries),
	})
	return self, nil
}

// bound builds measure.value(**labels) and measure.series(**labels).
func bound(name string, self *builtins.Object, kind string) starlark.Value {
	return starlark.NewBuiltin(name, func(thread *starlark.Thread, b *starlark.Builtin, _ starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		labels := map[string]string{}
		for _, kv := range kwargs {
			k, _ := starlark.AsString(kv[0])
			v, _ := starlark.AsString(kv[1])
			labels[k] = v
		}
		m, err := of[*abi.Measure](self)
		if err != nil {
			return nil, err
		}
		src := &abi.Source{Kind: kind, Measure: m.Key, Labels: labels}
		return builtins.NewObject(abi.TSource, "", starlark.StringDict{"measure": self}, nil, src, pos(thread)), nil
	})
}

func alertBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	m, _ := builtins.AsObject(a["measure"], abi.TMeasure)
	measure, err := of[*abi.Measure](m)
	if err != nil {
		return nil, err
	}
	al := &abi.Alert{Key: key(a), Measure: measure, Level: str(a, "level"), Pos: pos(thread)}
	if !builtins.IsNone(a["above"]) {
		f, _ := builtins.Number(a["above"])
		al.Above = &f
	}
	if !builtins.IsNone(a["below"]) {
		f, _ := builtins.Number(a["below"])
		al.Below = &f
	}
	if (al.Above == nil) == (al.Below == nil) {
		return nil, fmt.Errorf("alert %q: exactly one of above or below", al.Key)
	}
	al.Hold = time.Minute
	if d, ok := builtins.AsDuration(a["hold"]); ok && !builtins.IsNone(a["hold"]) {
		al.Hold = d
	}
	return obj(abi.TAlert, al.Key, a, al, thread), nil
}

func fileBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f := &abi.File{Key: key(a), Kind: str(a, "kind"), Pos: pos(thread)}
	if !builtins.IsNone(a["schema"]) {
		f.Schema = a["schema"]
	}
	self := obj(abi.TFile, f.Key, a, f, thread)
	self.SetAttrs(starlark.StringDict{"at": starlark.NewBuiltin("at", func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple) (starlark.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("at: one path")
		}
		p, ok := starlark.AsString(args[0])
		if !ok {
			return nil, fmt.Errorf("at: path: got %s, want str", args[0].Type())
		}
		src := &abi.Source{Kind: abi.SrcFile, File: f.Key, Path: p}
		return builtins.NewObject(abi.TSource, "", nil, nil, src, pos(thread)), nil
	})})
	return self, nil
}

func keyedBuiltin(typ string, payload func(key string, a map[string]starlark.Value) any) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		return obj(typ, key(a), a, payload(key(a), a), thread), nil
	}
}

func refusalBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	r := &abi.Refusal{Key: key(a), Params: strList(a["params"]), Pos: pos(thread)}
	if !builtins.IsNone(a["field"]) {
		in, _ := builtins.AsObject(a["field"], abi.TInput)
		field, ferr := of[*abi.Input](in)
		if ferr != nil {
			return nil, ferr
		}
		r.Field = field
	}
	return obj(abi.TRefusal, r.Key, a, r, thread), nil
}

func rankBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	m, _ := builtins.AsObject(a["measure"], abi.TMeasure)
	measure, err := of[*abi.Measure](m)
	if err != nil {
		return nil, err
	}
	r := &abi.Rank{Key: key(a), Measure: measure, Aggregate: str(a, "aggregate"), Pos: pos(thread)}
	compare, _ := builtins.AsList(a["compare_by"])
	for i := range compare.Len() {
		r.CompareBy = append(r.CompareBy, compare.Index(i))
	}
	partition, _ := builtins.AsList(a["partition"])
	for i := range partition.Len() {
		r.Partition = append(r.Partition, partition.Index(i))
	}
	return obj(abi.TRank, r.Key, a, r, thread), nil
}

func ruleBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	expr, _ := starlark.AsString(a["cel"])
	return obj(abi.TRule, key(a), a, &abi.Rule{Expr: expr, Key: key(a)}, thread), nil
}

func labelBuiltin(name string) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		return obj(abi.TLabel, name, a, &abi.Label{Name: name}, thread), nil
	}
}

func durationBuiltin(unit int64) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		n, ok := builtins.Number(a["n"])
		if !ok {
			return nil, fmt.Errorf("got %s, want a number", a["n"].Type())
		}
		return builtins.NewDuration(time.Duration(n * float64(unit) * 1e9)), nil
	}
}

func testBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	t := &abi.Test{Key: key(a), Stand: a["stand"], Run: a["run"], Pos: pos(thread)}
	if !builtins.IsNone(a["can_start"]) {
		t.CanStart = a["can_start"]
	}
	var err error
	if t.Inputs, err = list[*abi.Input](a["inputs"], abi.TInput); err != nil {
		return nil, err
	}
	if t.Steps, err = list[*abi.Step](a["steps"], abi.TStep); err != nil {
		return nil, err
	}
	if t.Measures, err = list[*abi.Measure](a["measures"], abi.TMeasure); err != nil {
		return nil, err
	}
	if t.Alerts, err = list[*abi.Alert](a["alerts"], abi.TAlert); err != nil {
		return nil, err
	}
	if t.Files, err = list[*abi.File](a["files"], abi.TFile); err != nil {
		return nil, err
	}
	if t.Failures, err = list[*abi.Failure](a["failures"], abi.TFailure); err != nil {
		return nil, err
	}
	if t.Refusals, err = list[*abi.Refusal](a["refusals"], abi.TRefusal); err != nil {
		return nil, err
	}
	if t.Ranks, err = list[*abi.Rank](a["ranks"], abi.TRank); err != nil {
		return nil, err
	}
	if t.Rules, err = list[*abi.Rule](a["rules"], abi.TRule); err != nil {
		return nil, err
	}
	if !builtins.IsNone(a["pages"]) {
		p, _ := builtins.AsObject(a["pages"], abi.TPages)
		pages, err := of[*abi.Pages](p)
		if err != nil {
			return nil, err
		}
		t.Pages = *pages
	}
	attrs := starlark.StringDict{"key": starlark.String(t.Key), "inputs": a["inputs"], "steps": a["steps"], "measures": a["measures"], "failures": a["failures"], "refusals": a["refusals"], "files": a["files"], "alerts": a["alerts"], "ranks": a["ranks"], "run": t.Run, "stand": t.Stand, "can_start": a["can_start"]}
	return builtins.NewObject(abi.TTest, t.Key, a, attrs, t, t.Pos), nil
}

// list reads a list of objects of one type.
// list reads a list of objects of one type into their payloads.
func list[T any](v starlark.Value, typ string) ([]T, error) {
	objs, err := builtins.ObjectsOf(v, typ)
	if err != nil {
		return nil, err
	}
	out := make([]T, 0, len(objs))
	for _, o := range objs {
		p, err := builtins.PayloadAs[T](o)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// TestOf extracts the test of a test(...) value.
func TestOf(v starlark.Value) (*abi.Test, bool) {
	o, ok := builtins.AsObject(v, abi.TTest)
	if !ok {
		return nil, false
	}
	t, ok := o.Payload().(*abi.Test)
	return t, ok
}

func sourceBuiltin(kind, arg string) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		expr, _ := starlark.AsString(a[arg])
		return sourceObj(thread, a, &abi.Source{Kind: kind, Expr: expr}), nil
	}
}

func logCountsBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	q, _ := starlark.AsString(a["query"])
	return sourceObj(thread, a, &abi.Source{Kind: abi.SrcLogCounts, Expr: q, By: strList(a["by"])}), nil
}

func sourceObj(thread *starlark.Thread, a map[string]starlark.Value, src *abi.Source) starlark.Value {
	return obj(abi.TSource, "", a, src, thread)
}

func aggregateBuiltin(fn string) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		s, _ := builtins.AsObject(a["over"], abi.TStep)
		step, err := of[*abi.Step](s)
		if err != nil {
			return nil, err
		}
		return obj(abi.TAggregate, fn, a, &abi.Aggregate{Fn: fn, Over: step}, thread), nil
	}
}

func pagesBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	p := &abi.Pages{}
	for _, s := range abi.Surfaces {
		if v, ok := a[s]; ok && !builtins.IsNone(v) {
			p.Set(s, v)
		}
	}
	return builtins.NewObject(abi.TPages, "", a, nil, p, pos(thread)), nil
}

func columnBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return obj(abi.TColumn, key(a), a, &abi.Widget{Kind: "column", Key: key(a)}, thread), nil
}

func varBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return obj(abi.TVar, key(a), a, &abi.Widget{Kind: "var", Key: key(a)}, thread), nil
}

func fmtBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	d, ok := a["params"].(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("fmt: params: want dict")
	}
	params := map[string]any{}
	for _, kv := range d.Items() {
		k, _ := starlark.AsString(kv[0])
		v, err := Reference(kv[1])
		if err != nil {
			return nil, fmt.Errorf("fmt: %s: %w", k, err)
		}
		params[k] = v
	}
	return widget(thread, &abi.Widget{Kind: "fmt", Key: key(a), Params: params}, a), nil
}

// Reference is the plain form of a value a widget or a rank refers to at
// render time: an input, a measure, a source, a platform label, a
// duration, or a plain literal.
func Reference(v starlark.Value) (any, error) {
	switch x := v.(type) {
	case *builtins.Object:
		switch p := x.Payload().(type) {
		case *abi.Input:
			return map[string]any{"input": p.Key}, nil
		case *abi.Measure:
			return map[string]any{"measure": p.Key}, nil
		case *abi.Label:
			return map[string]any{"label": p.Name}, nil
		case *abi.Source:
			return p, nil
		case *abi.Step:
			return map[string]any{"step": p.Key}, nil
		}
		return nil, fmt.Errorf("got %s, want an input, measure, source or label", x.Type())
	case *builtins.Duration:
		return x.D.String(), nil
	}
	return builtins.Go(v)
}

func widget(thread *starlark.Thread, w *abi.Widget, a map[string]starlark.Value) starlark.Value {
	return builtins.NewObject(abi.TWidget, w.Key, a, nil, w, pos(thread))
}

// widgets reads the objects of a widget list into the tree.
func widgets(v starlark.Value) ([]*abi.Widget, error) {
	objs, err := builtins.ObjectsOf(v, abi.TWidget)
	if err != nil {
		return nil, err
	}
	out := make([]*abi.Widget, 0, len(objs))
	for _, o := range objs {
		w, err := of[*abi.Widget](o)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

func sources(v starlark.Value) ([]*abi.Source, error) {
	objs, err := builtins.ObjectsOf(v, abi.TSource)
	if err != nil {
		return nil, err
	}
	out := make([]*abi.Source, 0, len(objs))
	for _, o := range objs {
		w, err := of[*abi.Source](o)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

func sectionBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	ch, err := widgets(a["children"])
	if err != nil {
		return nil, err
	}
	return widget(thread, &abi.Widget{Kind: "section", Key: key(a), Children: ch}, a), nil
}

func gridBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	ch, err := widgets(a["children"])
	if err != nil {
		return nil, err
	}
	w := &abi.Widget{Kind: "grid", Children: ch}
	if !builtins.IsNone(a["cols"]) {
		n, _ := builtins.Int(a["cols"])
		w.Params = map[string]any{"cols": n}
	}
	return widget(thread, w, a), nil
}

func tabsBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	w := &abi.Widget{Kind: "tabs"}
	tabs, ok := builtins.AsList(a["tabs"])
	if !ok {
		return nil, fmt.Errorf("tabs: want a list of (key, widget)")
	}
	for i := range tabs.Len() {
		pair, ok := tupleOf(tabs.Index(i))
		if !ok || pair.Len() != 2 {
			return nil, fmt.Errorf("tabs: each tab is (key, widget)")
		}
		k, _ := starlark.AsString(pair[0])
		o, ok := builtins.AsObject(pair[1], abi.TWidget)
		if !ok {
			return nil, fmt.Errorf("tabs: %q: want a widget", k)
		}
		child, err := of[*abi.Widget](o)
		if err != nil {
			return nil, err
		}
		w.Tabs = append(w.Tabs, abi.Tab{Key: k, Widget: child})
	}
	return widget(thread, w, a), nil
}

func widgetBuiltin(kind string) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		return widget(thread, &abi.Widget{Kind: kind}, a), nil
	}
}

func textBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return widget(thread, &abi.Widget{Kind: "text", Key: key(a)}, a), nil
}

func codeBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	w := &abi.Widget{Kind: "code"}
	if s, ok := starlark.AsString(a["content"]); ok {
		w.Params = map[string]any{"content": s}
	} else {
		src, err := sources(one(a["content"]))
		if err != nil {
			return nil, err
		}
		w.Sources = src
	}
	return widget(thread, w, a), nil
}

func one(v starlark.Value) starlark.Value { return starlark.Tuple{v} }

func tupleOf(v starlark.Value) (starlark.Tuple, bool) {
	if t, ok := v.(starlark.Tuple); ok {
		return t, true
	}
	return nil, false
}

func logsBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	w := &abi.Widget{Kind: "logs"}
	if q, ok := starlark.AsString(a["query"]); ok && !builtins.IsNone(a["query"]) {
		w.Params = map[string]any{"query": q}
	}
	return widget(thread, w, a), nil
}

func fileWidgetBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	f, _ := builtins.AsObject(a["file"], abi.TFile)
	return widget(thread, &abi.Widget{Kind: "file_link", Params: map[string]any{"file": f.Key()}}, a), nil
}

func kvBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	d, ok := a["fields"].(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("kv: fields: want dict")
	}
	w := &abi.Widget{Kind: "kv"}
	for _, kv := range d.Items() {
		k, _ := starlark.AsString(kv[0])
		o, _ := builtins.AsObject(kv[1], abi.TSource)
		src, err := of[*abi.Source](o)
		if err != nil {
			return nil, err
		}
		w.Tabs = append(w.Tabs, abi.Tab{Key: k, Widget: &abi.Widget{Kind: "source", Sources: []*abi.Source{src}}})
	}
	return widget(thread, w, a), nil
}

func vegaBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	spec, err := builtins.Go(a["spec"])
	if err != nil {
		return nil, fmt.Errorf("vega: spec: %w", err)
	}
	srcs, err := sources(a["sources"])
	if err != nil {
		return nil, err
	}
	return widget(thread, &abi.Widget{Kind: "vega", Params: map[string]any{"spec": spec}, Sources: srcs}, a), nil
}

// fieldParams are the fieldConfig keys of data widgets.
var fieldParams = []string{"unit", "decimals", "min", "max", "thresholds", "color", "overrides"}

func dataWidgetBuiltin(kind string) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		w := &abi.Widget{Kind: kind, Field: map[string]any{}, Params: map[string]any{}}
		var err error
		switch kind {
		case "chart":
			w.Sources, err = sources(a["sources"])
		default:
			w.Sources, err = sources(one(a["source"]))
		}
		if err != nil {
			return nil, err
		}
		for _, p := range fieldParams {
			if v, ok := a[p]; ok && !builtins.IsNone(v) && !isEmptyList(v) {
				g, err := builtins.Go(v)
				if err != nil {
					return nil, fmt.Errorf("%s: %s: %w", kind, p, err)
				}
				w.Field[p] = g
			}
		}
		for _, p := range []string{"label", "sort"} {
			if v, ok := a[p]; ok && !builtins.IsNone(v) {
				s, _ := starlark.AsString(v)
				w.Params[p] = s
			}
		}
		if v, ok := a["columns"]; ok && !builtins.IsNone(v) {
			w.Params["columns"] = strList(v)
		}
		return widget(thread, w, a), nil
	}
}

func isEmptyList(v starlark.Value) bool {
	l, ok := v.(*starlark.List)
	return ok && l.Len() == 0
}

func checksBuiltin(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	w := &abi.Widget{Kind: "checks", Params: map[string]any{}}
	src, err := sources(one(a["source"]))
	if err != nil {
		return nil, err
	}
	w.Sources = src
	if !builtins.IsNone(a["ok"]) {
		o, _ := builtins.AsObject(a["ok"], abi.TSource)
		src, err := of[*abi.Source](o)
		if err != nil {
			return nil, err
		}
		w.Params["ok"] = src.Expr
	}
	if !builtins.IsNone(a["label"]) {
		s, _ := starlark.AsString(a["label"])
		w.Params["label"] = s
	}
	return widget(thread, w, a), nil
}

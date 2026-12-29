// Package decl holds the bodies of the declaring primitives: @pack,
// @test, @stand, @source and @ui. Each constructor checks its arguments
// against the ABI descriptor (builtins.Unpack), builds the typed shape and
// returns an Object carrying both. Extraction (StandOf), the launch form
// (schema.go), pages defaults (pages.go) and the manifest live here too.
package decl

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/path"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Widget kinds and argument names the declaring builtins build or read.
const (
	kindColumn   = "column"
	kindVar      = "var"
	kindFmt      = "fmt"
	kindSection  = "section"
	kindGrid     = "grid"
	kindTabs     = "tabs"
	kindText     = "text"
	kindCode     = "code"
	kindLogs     = "logs"
	kindKV       = "kv"
	kindVega     = "vega"
	kindChecks   = "checks"
	kindSource   = "source"
	kindFileLink = "file_link"
	kindChart    = "chart"
	kindStat     = "stat"

	argKey = "key"

	// wordUnit is the word "unit": a host setting's kind and a parameter's name.
	wordUnit = "unit"

	argFiles = "files"

	secondsPerMinute = 60
)

// Errors of the declaring builtins.
var (
	errRefuseParams     = errors.New("refuse: params: want dict")
	errRefuseOutside    = errors.New("refuse: called outside can_start")
	errPackDepsDict     = errors.New("pack: deps: want dict")
	errVersionShape     = errors.New("is not X.Y.Z or X.Y.Z-rc.N")
	errPackNameShape    = errors.New("want owner/name")
	errMeasureSeries    = errors.New("result needs a series")
	errAlertBounds      = errors.New("exactly one of above or below")
	errAtPath           = errors.New("at: one path")
	errAtWantStr        = errors.New("at: path: want str")
	errWantNumber       = errors.New("want a number")
	errScoreNotMeasured = errors.New("the score is not among the test's measures")
	errScoreTwice       = errors.New("the score is named twice")
	errFmtParamsDict    = errors.New("fmt: params: want dict")
	errReferenceKind    = errors.New("want an input, measure, source or label")
	errTabsList         = errors.New("tabs: want a list of (key, widget)")
	errTabsPair         = errors.New("tabs: each tab is (key, widget)")
	errTabsWidget       = errors.New("tabs: want a widget")
	errKVFieldsDict     = errors.New("kv: fields: want dict")
)

// body is the signature every builtin body shares.
type body = func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error)

// adder registers a builtin body under module.name.
type adder func(module, name string, fnName body)

// Impls returns every declaring builtin's body, keyed for builtins.Module.
func Impls() builtins.Impls {
	impls := builtins.Impls{}
	add := func(module, name string, fnName body) {
		impls[module+"."+name] = fnName
	}

	add(abi.ModPack, "pack", packBuiltin)
	addTest(add)
	addStand(add)
	addSource(add)
	addUI(add)

	return impls
}

func addTest(add adder) {
	add(abi.ModTest, "test", testBuiltin)
	add(abi.ModTest, "step", stepBuiltin)
	add(abi.ModTest, "progress", progressBuiltin)
	add(abi.ModTest, "measure", measureBuiltin)
	add(abi.ModTest, "alert", alertBuiltin)
	add(abi.ModTest, "file", fileBuiltin)
	add(abi.ModTest, "failure", failureBuiltin)
	add(abi.ModTest, "refusal", refusalBuiltin)
	add(abi.ModTest, "rank", rankBuiltin)
	add(abi.ModTest, "pick", pickBuiltin)
	add(abi.ModTest, "rule", ruleBuiltin)
	add(abi.ModTest, "at", atBuiltin)
	add(abi.ModTest, "refuse", refuseBuiltin)

	for _, name := range []string{"hw_class", "hw_fingerprint", "origin", "provider"} {
		add(abi.ModTest, name, labelBuiltin(name))
	}

	add(abi.ModTest, "minutes", durationBuiltin(secondsPerMinute))
	add(abi.ModTest, "seconds", durationBuiltin(1))
	add(abi.ModTest, "input.int", inputBuiltin("int", intInput))
	add(abi.ModTest, "input.float", inputBuiltin("float", floatInput))
	add(abi.ModTest, "input.bool", inputBuiltin("bool", boolInput))
	add(abi.ModTest, "input.string", inputBuiltin("string", stringInput))
	add(abi.ModTest, "input.text", inputBuiltin("text", stringInput))
	add(abi.ModTest, "input.choice", inputBuiltin("choice", choiceInput))
	add(abi.ModTest, "input.duration", inputBuiltin("duration", durationInput))
	add(abi.ModTest, "input.json", inputBuiltin("json", jsonInput))
	add(abi.ModTest, "input.object", inputBuiltin("object", objectInput))
	add(abi.ModTest, "input.list", inputBuiltin("list", listInput))
	add(abi.ModTest, "input.map", inputBuiltin("map", mapInput))
	add(abi.ModTest, "input.oneof", inputBuiltin("oneof", oneofInput))
}

func addStand(add adder) {
	add(abi.ModStand, "role", roleBuiltin)
	add(abi.ModStand, "disk", diskBuiltin)
	add(abi.ModStand, "service", serviceBuiltin)
	add(abi.ModStand, "job", jobBuiltin)
	add(abi.ModStand, "host.sysctl", hostBuiltin("sysctl"))
	add(abi.ModStand, "host.clock_sync", hostBuiltin("clock_sync"))
	add(abi.ModStand, "host.sysfs", hostBuiltin("sysfs"))
	add(abi.ModStand, "host.dir", hostBuiltin("dir"))
	add(abi.ModStand, "host.unit", hostBuiltin("unit"))
	add(abi.ModStand, "host.mount", hostBuiltin("mount"))
	add(abi.ModStand, "link", linkBuiltin)
	add(abi.ModStand, "process", processBuiltin)
	add(abi.ModStand, "tls", tlsBuiltin)
}

func addSource(add adder) {
	add(abi.ModSource, "metric", sourceBuiltin(abi.SrcMetric, "query"))
	add(abi.ModSource, "cel", sourceBuiltin(abi.SrcCEL, "expr"))
	add(abi.ModSource, "log_counts", logCountsBuiltin)

	for _, fnName := range []string{"avg", argMax, argMin, "p50", "p95", "p99", "last"} {
		add(abi.ModSource, fnName, aggregateBuiltin(fnName))
	}
}

func addUI(add adder) {
	add(abi.ModUI, "pages", pagesBuiltin)
	add(abi.ModUI, "column", columnBuiltin)
	add(abi.ModUI, "var", varBuiltin)
	add(abi.ModUI, "fmt", fmtBuiltin)
	add(abi.ModUI, kindSection, sectionBuiltin)
	add(abi.ModUI, kindGrid, gridBuiltin)
	add(abi.ModUI, kindTabs, tabsBuiltin)
	add(abi.ModUI, "steps", widgetBuiltin("steps"))
	add(abi.ModUI, kindText, textBuiltin)
	add(abi.ModUI, kindCode, codeBuiltin)
	add(abi.ModUI, kindLogs, logsBuiltin)
	add(abi.ModUI, kindFileLink, fileWidgetBuiltin)
	add(abi.ModUI, kindKV, kvBuiltin)
	add(abi.ModUI, kindVega, vegaBuiltin)

	kinds := []string{
		kindStat, kindChart, "sparkline", "table", "bargauge", "bar",
		"histogram", "percentiles", "heatmap", "state_timeline",
	}
	for _, kind := range kinds {
		add(abi.ModUI, kind, dataWidgetBuiltin(kind))
	}

	add(abi.ModUI, kindChecks, checksBuiltin)
}

func key(args map[string]starlark.Value) string {
	s, _ := starlark.AsString(args[argKey])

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

func refuseBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	refusalObj, _ := builtins.AsObject(args["refusal"], abi.TRefusal)

	declared, err := of[*abi.Refusal](refusalObj)
	if err != nil {
		return nil, err
	}

	recorded := Refusal{Decl: declared, Params: map[string]string{}}

	dict, ok := args["params"].(*starlark.Dict)
	if !ok {
		return nil, errRefuseParams
	}

	for _, item := range dict.Items() {
		name, _ := starlark.AsString(item[0])
		recorded.Params[name] = Text(item[1])
	}

	sink := refusalsOf(thread)
	if sink == nil {
		return nil, errRefuseOutside
	}

	*sink = append(*sink, recorded)

	return starlark.None, nil
}

// of reads the typed payload of an object the descriptor already typed:
// a step carries *abi.Step. A miss is a programming error.
func of[T any](value starlark.Value) (T, error) { return builtins.PayloadAs[T](value) }

// refusalsOf reads the thread's refusal sink.
func refusalsOf(thread *starlark.Thread) *[]Refusal {
	if sink, ok := thread.Local(refusalsKey).(*[]Refusal); ok {
		return sink
	}

	return nil
}

// str, boolean and mustInt read typed arguments the descriptor already
// checked.
func str(args map[string]starlark.Value, name string) string {
	s, _ := starlark.AsString(args[name])

	return s
}

func boolean(args map[string]starlark.Value, name string) bool {
	b, ok := boolOf(args[name])

	return ok && b
}

// boolOf reads a bool through a type switch.
func boolOf(value starlark.Value) (bool, bool) {
	if b, is := value.(starlark.Bool); is {
		return bool(b), true
	}

	return false, false
}

func mustInt(args map[string]starlark.Value, name string) int {
	n, _ := builtins.Int(args[name])

	return n
}

func strList(value starlark.Value) []string {
	if builtins.IsNone(value) {
		return nil
	}

	out, err := builtins.StrList(value)
	if err != nil {
		return nil
	}

	return out
}

// obj builds the result Object of a constructor: the arguments are its fields.
func obj(typ, key string, args map[string]starlark.Value, payload any, thread *starlark.Thread) *builtins.Object {
	fields := starlark.StringDict{}
	for n, value := range args {
		fields[n] = value
	}

	return builtins.NewObject(typ, key, fields, nil, payload, pos(thread))
}

func pos(thread *starlark.Thread) abi.Position { return builtins.Pos(thread) }

func packBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	manifest := &abi.Manifest{
		Kind: abi.KindPackage, Name: str(args, "name"), Version: str(args, "version"), ABI: mustInt(args, "abi"),
		Deps: map[string]string{}, Pos: pos(thread),
	}
	if !builtins.IsNone(args["locales"]) {
		manifest.Locales = str(args, "locales")
	}

	deps, err := packDeps(args)
	if err != nil {
		return nil, err
	}

	manifest.Deps = deps

	if err := CheckManifest(manifest); err != nil {
		return nil, fmt.Errorf("pack: %w", err)
	}

	if manifest.Locales != "" {
		if _, err := path.ParsePath(manifest.Locales); err != nil {
			return nil, fmt.Errorf("pack: locales: %q: %w", manifest.Locales, err)
		}
	}

	if sink, present := thread.Local(manifestKey).(**abi.Manifest); present && sink != nil {
		*sink = manifest
	}

	return obj(abi.TManifest, "", args, manifest, thread), nil
}

// packDeps reads deps = {module: version}: the module is an address, the
// version a release or a named rc.
func packDeps(args map[string]starlark.Value) (map[string]string, error) {
	dict, isDict := args["deps"].(*starlark.Dict)
	if !isDict {
		return nil, errPackDepsDict
	}

	deps := map[string]string{}

	for _, item := range dict.Items() {
		name, _ := starlark.AsString(item[0])

		mod, err := version.ParseModule(name)
		if err != nil {
			return nil, fmt.Errorf("pack: deps: %w", err)
		}

		ver, _ := starlark.AsString(item[1])
		if !version.Valid(ver) {
			return nil, fmt.Errorf("pack: deps: %s: version %q: %w", mod, ver, errVersionShape)
		}

		deps[mod.String()] = ver
	}

	return deps, nil
}

// checkPackName requires owner/name, both valid module parts.
// CheckManifest refuses a name that is no address and a version or an ABI
// the platform cannot run.
func CheckManifest(manifest *abi.Manifest) error {
	if err := checkPackName(manifest); err != nil {
		return err
	}

	return manifest.Check()
}

func checkPackName(manifest *abi.Manifest) error {
	slash := strings.IndexByte(manifest.Name, '/')
	if slash <= 0 || slash == len(manifest.Name)-1 || strings.Count(manifest.Name, "/") != 1 {
		return fmt.Errorf("name %q: %w", manifest.Name, errPackNameShape)
	}

	if _, err := version.ParseModule(manifest.Name + "@v0"); err != nil {
		return fmt.Errorf("name: %w", err)
	}

	return nil
}

// PackOf extracts the manifest of a pack(...) value.
func PackOf(value starlark.Value) (*abi.Manifest, bool) {
	declared, found := builtins.AsObject(value, abi.TManifest)
	if !found {
		return nil, false
	}

	m, ok := declared.Payload().(*abi.Manifest)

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

func stepBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	step := &abi.Step{Key: key(args), Pos: pos(thread)}
	if !builtins.IsNone(args["expected"]) {
		step.Expected = args["expected"]
	}

	if !builtins.IsNone(args["progress"]) {
		progObj, _ := builtins.AsObject(args["progress"], abi.TProgress)

		prog, err := of[*abi.Progress](progObj)
		if err != nil {
			return nil, err
		}

		step.Progress = prog
	}

	return obj(abi.TStep, step.Key, args, step, thread), nil
}

func progressBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	progress := &abi.Progress{}
	if !builtins.IsNone(args["ratio"]) {
		progress.Ratio = args["ratio"]
	}

	if !builtins.IsNone(args["activities"]) {
		progress.Activities = args["activities"]
	}

	return obj(abi.TProgress, "", args, progress, thread), nil
}

func measureBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	measure := &abi.Measure{
		Key: key(args), Unit: str(args, "unit"), Better: str(args, "better"), By: strList(args["by"]), Pos: pos(thread),
	}
	if !builtins.IsNone(args["series"]) {
		measure.Series = args["series"]
	}

	if !builtins.IsNone(args["result"]) {
		aggObj, _ := builtins.AsObject(args["result"], abi.TAggregate)

		agg, err := of[*abi.Aggregate](aggObj)
		if err != nil {
			return nil, err
		}

		measure.Result = agg
	}

	if measure.Series == nil && measure.Result != nil {
		return nil, fmt.Errorf("measure %q: %w", measure.Key, errMeasureSeries)
	}

	self := obj(abi.TMeasure, measure.Key, args, measure, thread)
	self.SetAttrs(starlark.StringDict{
		"value":  bound("value", self, abi.SrcMeasureValue),
		"series": bound("series", self, abi.SrcMeasureSeries),
	})

	return self, nil
}

// bound builds measure.value(**labels) and measure.series(**labels).
func bound(name string, self *builtins.Object, kind string) starlark.Value {
	return starlark.NewBuiltin(name, func(
		thread *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, kwargs []starlark.Tuple,
	) (starlark.Value, error) {
		labels := map[string]string{}

		for _, kwarg := range kwargs {
			k, _ := starlark.AsString(kwarg[0])
			value, _ := starlark.AsString(kwarg[1])
			labels[k] = value
		}

		measure, err := of[*abi.Measure](self)
		if err != nil {
			return nil, err
		}

		src := &abi.Source{Kind: kind, Measure: measure.Key, Labels: labels}

		return builtins.NewObject(abi.TSource, "", starlark.StringDict{"measure": self}, nil, src, pos(thread)), nil
	})
}

func alertBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	measureObj, _ := builtins.AsObject(args["measure"], abi.TMeasure)

	measure, err := of[*abi.Measure](measureObj)
	if err != nil {
		return nil, err
	}

	alert := &abi.Alert{Key: key(args), Measure: measure, Level: str(args, "level"), Pos: pos(thread)}
	if !builtins.IsNone(args["above"]) {
		above, _ := builtins.Number(args["above"])
		alert.Above = &above
	}

	if !builtins.IsNone(args["below"]) {
		below, _ := builtins.Number(args["below"])
		alert.Below = &below
	}

	if (alert.Above == nil) == (alert.Below == nil) {
		return nil, fmt.Errorf("alert %q: %w", alert.Key, errAlertBounds)
	}

	alert.Hold = time.Minute
	if d, ok := builtins.AsDuration(args["hold"]); ok && !builtins.IsNone(args["hold"]) {
		alert.Hold = d
	}

	return obj(abi.TAlert, alert.Key, args, alert, thread), nil
}

func fileBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	decl := &abi.File{Key: key(args), Kind: str(args, "kind"), Pos: pos(thread)}
	if !builtins.IsNone(args["schema"]) {
		decl.Schema = args["schema"]
	}

	self := obj(abi.TFile, decl.Key, args, decl, thread)
	self.SetAttrs(starlark.StringDict{"at": fileAt(decl)})

	return self, nil
}

// fileAt builds file.at(path): the source reading that file's member.
func fileAt(decl *abi.File) starlark.Value {
	return starlark.NewBuiltin("at", func(
		thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, _ []starlark.Tuple,
	) (starlark.Value, error) {
		if len(args) != 1 {
			return nil, errAtPath
		}

		member, ok := starlark.AsString(args[0])
		if !ok {
			return nil, fmt.Errorf("at: path: got %s: %w", args[0].Type(), errAtWantStr)
		}

		src := &abi.Source{Kind: abi.SrcFile, File: decl.Key, Path: member}

		return builtins.NewObject(abi.TSource, "", nil, nil, src, pos(thread)), nil
	})
}

// failureBuiltin declares a failure where it stands: the checks match a
// failure a test got through another package's function by its position.
func failureBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	failure := &abi.Failure{Key: key(args), Params: strList(args["params"]), Pos: pos(thread)}

	return obj(abi.TFailure, failure.Key, args, failure, thread), nil
}

func refusalBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	refusal := &abi.Refusal{Key: key(args), Params: strList(args["params"]), Pos: pos(thread)}
	if !builtins.IsNone(args["field"]) {
		in, _ := builtins.AsObject(args["field"], abi.TInput)

		field, err := of[*abi.Input](in)
		if err != nil {
			return nil, err
		}

		refusal.Field = field
	}

	return obj(abi.TRefusal, refusal.Key, args, refusal, thread), nil
}

func rankBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	measureObj, _ := builtins.AsObject(args["measure"], abi.TMeasure)

	measure, err := of[*abi.Measure](measureObj)
	if err != nil {
		return nil, err
	}

	rank := &abi.Rank{Key: key(args), Measure: measure, Aggregate: str(args, "aggregate"), Pos: pos(thread)}

	compare, _ := builtins.AsList(args["compare_by"])
	for i := range compare.Len() {
		rank.CompareBy = append(rank.CompareBy, compare.Index(i))
	}

	partition, _ := builtins.AsList(args["partition"])
	for i := range partition.Len() {
		rank.Partition = append(rank.Partition, partition.Index(i))
	}

	return obj(abi.TRank, rank.Key, args, rank, thread), nil
}

// What an expression pick may carry without taking a name: its fn and agg are
// the defaults a name would read with.
const (
	fnValue = "value"
	aggSum  = "sum"
)

func pickBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	pick := &abi.Pick{
		Key: key(args), Name: strv(args["name"]), Expr: strv(args["expr"]), Fn: str(args, "fn"), Agg: str(args, "agg"),
		Pos: pos(thread),
	}

	by, _ := builtins.AsList(args["by"])
	for i := range by.Len() {
		name, ok := starlark.AsString(by.Index(i))
		if !ok {
			return nil, fmt.Errorf("pick %q: by: got %s: %w", pick.Key, by.Index(i).Type(), errWantStr)
		}

		pick.By = append(pick.By, name)
	}

	switch {
	case (pick.Name == "") == (pick.Expr == ""):
		return nil, fmt.Errorf("pick %q: exactly one of name or expr: %w", pick.Key, errPickSource)
	case pick.Expr != "":
		var taken []string

		if len(pick.By) > 0 {
			taken = append(taken, "by")
		}

		if pick.Fn != "" && pick.Fn != fnValue {
			taken = append(taken, "fn")
		}

		if pick.Agg != "" && pick.Agg != aggSum {
			taken = append(taken, "agg")
		}

		if len(taken) == 1 {
			return nil, fmt.Errorf("pick %q: %s takes a name: %w", pick.Key, taken[0], errPickExpr)
		}

		if len(taken) > 1 {
			return nil, fmt.Errorf("pick %q: %s take a name: %w", pick.Key, strings.Join(taken, ", "), errPickExpr)
		}

		pick.Fn, pick.Agg = "", ""
	}

	return obj(abi.TPick, pick.Key, args, pick, thread), nil
}

func ruleBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	expr, _ := starlark.AsString(args["cel"])

	return obj(abi.TRule, key(args), args, &abi.Rule{Expr: expr, Key: key(args)}, thread), nil
}

func labelBuiltin(name string) body {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		return obj(abi.TLabel, name, args, &abi.Label{Name: name}, thread), nil
	}
}

func durationBuiltin(unit int64) body {
	return func(_ *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		n, ok := builtins.Number(args["n"])
		if !ok {
			return nil, fmt.Errorf("got %s: %w", args["n"].Type(), errWantNumber)
		}

		return builtins.NewDuration(time.Duration(n * float64(unit) * float64(time.Second))), nil
	}
}

// TestLocales is the directory of a test's texts.
const TestLocales = "locales"

func testBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	test := &abi.Test{Name: str(args, "name"), Stand: args["stand"], Run: args["run"], Pos: pos(thread)}
	test.Pack = &abi.Manifest{
		Kind: abi.KindTest, Name: test.Name, Version: str(args, "version"), ABI: abi.ABI, Locales: TestLocales, Pos: test.Pos,
	}

	if err := CheckManifest(test.Pack); err != nil {
		return nil, fmt.Errorf("test: %w", err)
	}

	setCanStart(test, args["can_start"])

	var err error
	if test.Inputs, err = list[*abi.Input](args["inputs"], abi.TInput); err != nil {
		return nil, err
	}

	if test.Steps, err = list[*abi.Step](args["steps"], abi.TStep); err != nil {
		return nil, err
	}

	if test.Measures, err = list[*abi.Measure](args["measures"], abi.TMeasure); err != nil {
		return nil, err
	}

	if test.Alerts, err = list[*abi.Alert](args["alerts"], abi.TAlert); err != nil {
		return nil, err
	}

	if test.Files, err = list[*abi.File](args[argFiles], abi.TFile); err != nil {
		return nil, err
	}

	if test.Failures, err = list[*abi.Failure](args["failures"], abi.TFailure); err != nil {
		return nil, err
	}

	if test.Refusals, err = list[*abi.Refusal](args["refusals"], abi.TRefusal); err != nil {
		return nil, err
	}

	if test.Ranks, err = list[*abi.Rank](args["ranks"], abi.TRank); err != nil {
		return nil, err
	}

	if test.Rules, err = list[*abi.Rule](args["rules"], abi.TRule); err != nil {
		return nil, err
	}

	if test.Metrics, err = list[*abi.Pick](args["metrics"], abi.TPick); err != nil {
		return nil, err
	}

	if err := setScores(test, args["score"]); err != nil {
		return nil, err
	}

	setSystem(test, args["system"])

	if err := setPages(test, args["pages"]); err != nil {
		return nil, err
	}

	attrs := starlark.StringDict{
		"name": args["name"], "version": args["version"], "inputs": args["inputs"], "steps": args["steps"],
		"measures": args["measures"],
		"failures": args["failures"], "refusals": args["refusals"], argFiles: args[argFiles], "alerts": args["alerts"],
		"ranks": args["ranks"], "metrics": args["metrics"], "can_start": args["can_start"],
		"run": test.Run, "stand": test.Stand, "score": args["score"], "system": args["system"],
	}

	if err := BuildSchema(test); err != nil {
		return nil, err
	}

	return builtins.NewObject(abi.TTest, test.Name, args, attrs, test, test.Pos), nil
}

// setCanStart takes the check a launch passes before anything stands, or none.
func setCanStart(test *abi.Test, value starlark.Value) {
	if !builtins.IsNone(value) {
		test.CanStart = value
	}
}

// setPages takes the pages the test draws, or none.
func setPages(test *abi.Test, value starlark.Value) error {
	if builtins.IsNone(value) {
		return nil
	}

	declared, _ := builtins.AsObject(value, abi.TPages)

	pages, err := of[*abi.Pages](declared)
	if err != nil {
		return err
	}

	test.Pages = *pages

	return nil
}

// setScores name the measures that may be a run's score, the main one first:
// one of the test's own, a list of them, or none.
func setScores(test *abi.Test, value starlark.Value) error {
	if builtins.IsNone(value) {
		return nil
	}

	if _, one := builtins.AsObject(value, abi.TMeasure); one {
		value = starlark.NewList([]starlark.Value{value})
	}

	scores, err := list[*abi.Measure](value, abi.TMeasure)
	if err != nil {
		return fmt.Errorf("score: %w", err)
	}

	for place, score := range scores {
		if !slices.Contains(test.Measures, score) {
			return fmt.Errorf("score %q: %w", score.Key, errScoreNotMeasured)
		}

		if slices.Contains(scores[:place], score) {
			return fmt.Errorf("score %q: %w", score.Key, errScoreTwice)
		}
	}

	test.Scores = scores

	return nil
}

// list reads a list of objects of one type into their payloads.
func list[T any](value starlark.Value, typ string) ([]T, error) {
	objs, err := builtins.ObjectsOf(value, typ)
	if err != nil {
		return nil, err
	}

	out := make([]T, 0, len(objs))
	for _, declared := range objs {
		p, err := builtins.PayloadAs[T](declared)
		if err != nil {
			return nil, err
		}

		out = append(out, p)
	}

	return out, nil
}

// TestOf extracts the test of a test(...) value.
func TestOf(value starlark.Value) (*abi.Test, bool) {
	declared, found := builtins.AsObject(value, abi.TTest)
	if !found {
		return nil, false
	}

	test, isTest := declared.Payload().(*abi.Test)

	return test, isTest
}

func sourceBuiltin(
	kind, arg string,
) func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		expr, _ := starlark.AsString(args[arg])

		return sourceObj(thread, args, &abi.Source{Kind: kind, Expr: expr}), nil
	}
}

func logCountsBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	query, _ := starlark.AsString(args["query"])

	return sourceObj(thread, args, &abi.Source{Kind: abi.SrcLogCounts, Expr: query, By: strList(args["by"])}), nil
}

func sourceObj(thread *starlark.Thread, args map[string]starlark.Value, src *abi.Source) starlark.Value {
	return obj(abi.TSource, "", args, src, thread)
}

func aggregateBuiltin(fnName string) body {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		stepObj, _ := builtins.AsObject(args["over"], abi.TStep)

		step, err := of[*abi.Step](stepObj)
		if err != nil {
			return nil, err
		}

		return obj(abi.TAggregate, fnName, args, &abi.Aggregate{Fn: fnName, Over: step}, thread), nil
	}
}

func pagesBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	pages := &abi.Pages{}

	for _, surface := range abi.Surfaces() {
		if value, ok := args[surface]; ok && !builtins.IsNone(value) {
			pages.Set(surface, value)
		}
	}

	return builtins.NewObject(abi.TPages, "", args, nil, pages, pos(thread)), nil
}

func columnBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	return obj(abi.TColumn, key(args), args, &abi.Widget{Kind: kindColumn, Key: key(args)}, thread), nil
}

func varBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	return obj(abi.TVar, key(args), args, &abi.Widget{Kind: kindVar, Key: key(args)}, thread), nil
}

func fmtBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	dict, ok := args["params"].(*starlark.Dict)
	if !ok {
		return nil, errFmtParamsDict
	}

	wid := &abi.Widget{Kind: kindFmt, Key: key(args), Params: map[string]any{}}

	for _, item := range dict.Items() {
		name, _ := starlark.AsString(item[0])
		if err := fmtParam(wid, name, item[1]); err != nil {
			return nil, fmt.Errorf("fmt: %s: %w", name, err)
		}
	}

	return widget(thread, wid, args), nil
}

// fmtParam fills one placeholder of a fmt. A measure or a source is a
// remote dependency: the widget's sources list it under the placeholder's
// name, and the params never carry it — there a descriptor would be
// indistinguishable from a literal dict, and a literal is never a query.
// An input, a label, a step, a duration or a literal is local and stays
// in the params.
func fmtParam(wid *abi.Widget, name string, value starlark.Value) error {
	if object, ok := value.(*builtins.Object); ok {
		switch payload := object.Payload().(type) {
		case *abi.Measure:
			wid.Sources = append(wid.Sources, &abi.Source{Kind: abi.SrcMeasureValue, Measure: payload.Key, Placeholder: name})

			return nil
		case *abi.Source:
			source := *payload
			source.Placeholder = name
			wid.Sources = append(wid.Sources, &source)

			return nil
		}
	}

	local, err := Reference(value)
	if err != nil {
		return err
	}

	wid.Params[name] = local

	return nil
}

// Reference is the plain form of a value a widget or a rank refers to at
// render time: an input, a measure, a source, a platform label, a
// duration, or a plain literal.
func Reference(value starlark.Value) (any, error) {
	switch val := value.(type) {
	case *builtins.Object:
		switch payload := val.Payload().(type) {
		case *abi.Input:
			return map[string]any{"input": payload.Key}, nil
		case *abi.Measure:
			return map[string]any{"measure": payload.Key}, nil
		case *abi.Label:
			return map[string]any{"label": payload.Name}, nil
		case *abi.Source:
			return payload, nil
		case *abi.Step:
			return map[string]any{"step": payload.Key}, nil
		}

		return nil, fmt.Errorf("got %s: %w", val.Type(), errReferenceKind)
	case *builtins.Duration:
		return val.D.String(), nil
	}

	return builtins.Go(value)
}

func widget(thread *starlark.Thread, w *abi.Widget, args map[string]starlark.Value) starlark.Value {
	return builtins.NewObject(abi.TWidget, w.Key, args, nil, w, pos(thread))
}

// widgets reads the objects of a widget list into the tree.
func widgets(value starlark.Value) ([]*abi.Widget, error) {
	objs, err := builtins.ObjectsOf(value, abi.TWidget)
	if err != nil {
		return nil, err
	}

	out := make([]*abi.Widget, 0, len(objs))
	for _, declared := range objs {
		child, err := of[*abi.Widget](declared)
		if err != nil {
			return nil, err
		}

		out = append(out, child)
	}

	return out, nil
}

func sources(value starlark.Value) ([]*abi.Source, error) {
	objs, err := builtins.ObjectsOf(value, abi.TSource)
	if err != nil {
		return nil, err
	}

	out := make([]*abi.Source, 0, len(objs))
	for _, declared := range objs {
		src, err := of[*abi.Source](declared)
		if err != nil {
			return nil, err
		}

		out = append(out, src)
	}

	return out, nil
}

func sectionBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	children, err := widgets(args["children"])
	if err != nil {
		return nil, err
	}

	return widget(thread, &abi.Widget{Kind: kindSection, Key: key(args), Children: children}, args), nil
}

func gridBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	children, err := widgets(args["children"])
	if err != nil {
		return nil, err
	}

	wid := &abi.Widget{Kind: kindGrid, Children: children}

	if !builtins.IsNone(args["cols"]) {
		cols, _ := builtins.Int(args["cols"])
		wid.Params = map[string]any{"cols": cols}
	}

	return widget(thread, wid, args), nil
}

func tabsBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	wid := &abi.Widget{Kind: kindTabs}

	tabs, ok := builtins.AsList(args["tabs"])
	if !ok {
		return nil, errTabsList
	}

	for i := range tabs.Len() {
		pair, isTuple := tupleOf(tabs.Index(i))
		if !isTuple || pair.Len() != 2 {
			return nil, errTabsPair
		}

		name, _ := starlark.AsString(pair[0])

		declared, isWidget := builtins.AsObject(pair[1], abi.TWidget)
		if !isWidget {
			return nil, fmt.Errorf("tabs: %q: %w", name, errTabsWidget)
		}

		child, err := of[*abi.Widget](declared)
		if err != nil {
			return nil, err
		}

		wid.Tabs = append(wid.Tabs, abi.Tab{Key: name, Widget: child})
	}

	return widget(thread, wid, args), nil
}

func widgetBuiltin(kind string) body {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		return widget(thread, &abi.Widget{Kind: kind}, args), nil
	}
}

func textBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	return widget(thread, &abi.Widget{Kind: kindText, Key: key(args)}, args), nil
}

func codeBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	wid := &abi.Widget{Kind: kindCode}
	if s, ok := starlark.AsString(args["content"]); ok {
		wid.Params = map[string]any{"content": s}
	} else {
		src, err := sources(one(args["content"]))
		if err != nil {
			return nil, err
		}

		wid.Sources = src
	}

	return widget(thread, wid, args), nil
}

func one(value starlark.Value) starlark.Value { return starlark.Tuple{value} }

func tupleOf(value starlark.Value) (starlark.Tuple, bool) {
	if test, ok := value.(starlark.Tuple); ok {
		return test, true
	}

	return nil, false
}

func logsBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	wid := &abi.Widget{Kind: kindLogs}
	if q, ok := starlark.AsString(args["query"]); ok && !builtins.IsNone(args["query"]) {
		wid.Params = map[string]any{"query": q}
	}

	return widget(thread, wid, args), nil
}

func fileWidgetBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	file, _ := builtins.AsObject(args["file"], abi.TFile)

	return widget(thread, &abi.Widget{Kind: kindFileLink, Params: map[string]any{"file": file.Key()}}, args), nil
}

func kvBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	dict, ok := args["fields"].(*starlark.Dict)
	if !ok {
		return nil, errKVFieldsDict
	}

	wid := &abi.Widget{Kind: kindKV}

	for _, item := range dict.Items() {
		name, _ := starlark.AsString(item[0])
		declared, _ := builtins.AsObject(item[1], abi.TSource)

		src, err := of[*abi.Source](declared)
		if err != nil {
			return nil, err
		}

		wid.Tabs = append(wid.Tabs, abi.Tab{Key: name, Widget: &abi.Widget{Kind: kindSource, Sources: []*abi.Source{src}}})
	}

	return widget(thread, wid, args), nil
}

func vegaBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	spec, err := builtins.Go(args["spec"])
	if err != nil {
		return nil, fmt.Errorf("vega: spec: %w", err)
	}

	srcs, err := sources(args["sources"])
	if err != nil {
		return nil, err
	}

	return widget(thread, &abi.Widget{Kind: kindVega, Params: map[string]any{"spec": spec}, Sources: srcs}, args), nil
}

// fieldParams are the fieldConfig keys of data widgets.
func fieldParams() []string {
	return []string{wordUnit, "decimals", argMin, argMax, "thresholds", "color", "overrides"}
}

func dataWidgetBuiltin(kind string) body {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		wid := &abi.Widget{Kind: kind, Field: map[string]any{}, Params: map[string]any{}}

		var err error

		if kind == kindChart {
			wid.Sources, err = sources(args["sources"])
		} else {
			wid.Sources, err = sources(one(args["source"]))
		}

		if err != nil {
			return nil, err
		}

		for _, param := range fieldParams() {
			if value, ok := args[param]; ok && !builtins.IsNone(value) && !isEmptyList(value) {
				plain, err := builtins.Go(value)
				if err != nil {
					return nil, fmt.Errorf("%s: %s: %w", kind, param, err)
				}

				wid.Field[param] = plain
			}
		}

		for _, param := range []string{"label", "sort"} {
			if value, ok := args[param]; ok && !builtins.IsNone(value) {
				s, _ := starlark.AsString(value)
				wid.Params[param] = s
			}
		}

		if value, ok := args["columns"]; ok && !builtins.IsNone(value) {
			wid.Params["columns"] = strList(value)
		}

		return widget(thread, wid, args), nil
	}
}

func isEmptyList(value starlark.Value) bool {
	l, ok := value.(*starlark.List)

	return ok && l.Len() == 0
}

func checksBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	wid := &abi.Widget{Kind: kindChecks, Params: map[string]any{}}

	src, err := sources(one(args["source"]))
	if err != nil {
		return nil, err
	}

	wid.Sources = src

	if !builtins.IsNone(args["ok"]) {
		declared, _ := builtins.AsObject(args["ok"], abi.TSource)

		ok, err := of[*abi.Source](declared)
		if err != nil {
			return nil, err
		}

		wid.Params["ok"] = ok.Expr
	}

	if !builtins.IsNone(args["label"]) {
		label, _ := starlark.AsString(args["label"])
		wid.Params["label"] = label
	}

	return widget(thread, wid, args), nil
}

// Text is a Starlark value as the text a parameter, a label, an environment
// line or a file takes: a string is itself, anything else its notation.
func Text(value starlark.Value) string {
	if text, ok := starlark.AsString(value); ok {
		return text
	}

	return value.String()
}

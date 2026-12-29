package abi

// The tables of every module. A builtin whose name has a dot (`input.int`,
// `ctx.wait.tcp`, `typ.stand`) is an attribute of a record the module exports
// under the prefix: `load("@test", "input")` gives `input`, `input.int(...)`
// is the builtin.

// Object type names.
const (
	TTest     = "test"
	TStep     = "step"
	TProgress = "progress"
	TMeasure  = "measure"
	TAlert    = "alert"
	TFile     = "file"
	TFailure  = "failure"
	TRefusal  = "refusal"
	TRank     = "rank"
	TPick     = "pick"
	TRule     = "rule"
	TAt       = "at"
	TLabel    = "label"
	TInput    = "input"
	TDuration = "duration"
	TInputs   = "i"
	TEnv      = "env"
	TRole     = "role"
	TDisk     = "disk"
	TService  = "service"
	TJob      = "job"
	TLink     = "link"
	TProcess  = "process"
	TTLS      = "tls"
	TSelector = "selector"
	TRef      = "ref"
	THost     = "host"
	TMachine  = "machine"
	TDiskView = "disk_view"
	THardware = "hardware"
	// TRoleMachine is the machine the launch gives a role, read by env.machine.
	TRoleMachine = "role_machine"
	TInstance    = "instance"
	TSt          = "st"
	TSource      = "source"
	TAggregate   = "aggregate"
	TPages       = "pages"
	TWidget      = "widget"
	TColumn      = "column"
	TVar         = "var"
	TResult      = "result"
	TFileResult  = "file_result"
	TCollector   = "collector"
	TProbe       = "probe_result"
	TJobHandle   = "job_handle"
	TCtx         = "ctx"
	TManifest    = "manifest"
	TStruct      = "struct"
)

// types are the ABI's value types as the tables spell them.
type types struct {
	str, int, num, bool, dur, strL, intL, call, higher *Type
	i, env, st, ctx, decl, noRes                       *Type
}

func newTypes() types {
	return types{
		str: Str(), int: Int(), num: Float(), bool: Bool(), dur: Duration(),
		strL: List(Str()), intL: List(Int()), call: Callable(), higher: Enum("higher", "lower"),
		i: Ref(TInputs), env: Ref(TEnv), st: Ref(TSt), ctx: Ref(TCtx), decl: List(Ref("decl")), noRes: nil,
	}
}

func (typ types) input() *Type  { return Ref(TInput) }
func (typ types) step() *Type   { return Ref(TStep) }
func (typ types) src() *Type    { return Ref(TSource) }
func (typ types) mach() *Type   { return Ref(TMachine) }
func (typ types) widget() *Type { return Ref(TWidget) }

func req(name string, t *Type, doc string) Param { return NewParam(name, t, doc) }

func opt(name string, t *Type, def, doc string) Param {
	return OptParam(name, t, def, doc)
}

// fnT is a function type over the records it takes.
func fnT(params []*Type, result *Type) *Type { return Fn(params, result) }

// fieldParams are the Grafana fieldConfig parameters every data widget takes.
func (typ types) fieldParams() []Param {
	return []Param{
		opt("unit", typ.str, "None", "Unit code (Grafana or the package's own); overrides the source's unit."),
		opt("decimals", typ.int, "None", "Decimals shown after the decimal point."),
		opt("min", typ.num, "None", "Fixed minimum of the scale."),
		opt("max", typ.num, "None", "Fixed maximum of the scale."),
		opt("thresholds", List(List(Any())), "[]", "Thresholds: [[value, color], ...]."),
		opt("color", Any(), "None", "Color mode: \"value\", \"series\" or a fixed color."),
		opt("overrides", List(Dict(typ.str, Any())), "[]", "Field overrides as in Grafana fieldConfig.overrides."),
	}
}

func (typ types) withField(params ...Param) []Param { return append(params, typ.fieldParams()...) }

// stepParam is the window an action carries: a step for the whole action,
// or a list that opens the first step at the start and every at(...) on
// its signal, each closing the one before.
func (typ types) stepParam() Param {
	return opt("step", Union(typ.step(), List(Union(typ.step(), Ref(TAt)))), "None",
		"The window the action is: a step, or [step, at(signal, step), ...] split by the tool's signals.")
}

// nameParam names an action's window: one run of a step among many.
func (typ types) nameParam() Param {
	return opt("name", typ.str, "None",
		"The window's name: tells the runs of a step apart; the values it records carry it.")
}

// windowParams are an action's window options: the window it is, its name
// and its planned duration. An action has no limit of its own: the run's
// bound is the only one.
func (typ types) windowParams() []Param {
	return []Param{
		typ.stepParam(), typ.nameParam(),
		opt("expected", typ.dur, "None",
			"The first window's planned duration, over the step's: one run of a step may be longer than another."),
	}
}

// inputParams are the parameters of every input kind: its key, then the
// kind's own parameters, then the field options every kind shares.
func (typ types) inputParams(own ...Param) []Param {
	params := []Param{req("key", typ.str, "Input key; in code i.<key>; texts inputs.<path>.")}
	params = append(params, own...)

	return append(params,
		opt("optional", typ.bool, "False", "May stay unset; in code None."),
		opt("group", typ.str, "None", "Form section; texts groups.<group>."),
		opt("unit", typ.str, "None", "Informative unit."),
		opt("when", typ.str, "None", "CEL over root; the field exists only when true."),
		opt("rules", List(Ref(TRule)), "[]", "CEL rules over this (the value) and root; texts rules.<key>."),
		opt("normalize", typ.str, "None", "CEL over this and root whose result replaces the value."),
		opt("examples", List(Any()), "[]", "Example values shown in the form."),
		opt("immutable", typ.bool, "False", "Pinned to its default."),
		opt("deprecated", typ.bool, "False", "Kept for old presets; the form marks it."),
		opt("facet", Enum(FacetSystem, FacetOption, FacetTopology, FacetScale, FacetWorkload), "None",
			"What the input is in the run list: system, a part of the system under test; option, a part it may "+
				"have, shown when it is not the default; topology, how many of a part there are, which the stand "+
				"shows; scale; workload, a parameter of the load. Runs compare by all but workload. "+
				"None: a setting the list neither shows nor compares by."),
	)
}

// formatNames are the standard string formats of the form.
func formatNames() []string {
	return []string{"email", "url", "uuid", "ipv4", "ipv6", "ip", "hostname", "date", "time", "datetime"}
}

// onParam is the `on` parameter of the host settings.
func (typ types) onParam() Param {
	return opt("on", Union(Ref(TRole), Ref(TSelector)), "None", "Machines; all when None.")
}

// Modules is every core module of the ABI, built fresh: a table of values,
// nothing mutable.
func Modules() []*Module {
	typ := newTypes()

	return []*Module{
		{
			Name: ModPack,
			Doc: "The package manifest: pack.star calls pack(...) once. A package is one part a test is built of; it " +
				"declares no test, and a load by its name opens the file named after it.",
			Builtins: []*Builtin{
				{
					Name: "pack", Module: ModPack,
					Params: []Param{
						req("name", typ.str, "Package address owner/name: stroppy/std, acme/redis-bench."),
						req("version", typ.str, "Semver X.Y.Z; work in progress is X.Y.Z-rc.N."),
						req("abi", typ.int, "Minimal core ABI the package needs; the core only adds, so older runs."),
						opt("deps", Dict(typ.str, typ.str), "{}",
							"Minimal versions of dependencies, owner/name@vN -> X.Y.Z (an rc only when named)."),
						opt("locales", typ.str, "None", "Directory with en.json and ru.json; required when the package has texts."),
					},
					Result: Ref(TManifest),
					Doc:    "Declares the package; exactly one call per pack.star.",
				},
			},
			Objects: []*ObjectType{{Name: TManifest, Module: ModPack, Doc: "The manifest value."}},
		},
		platformModule(typ),
		{
			Name: ModTest,
			Doc: "The test definition: inputs, steps, measures, alerts, files, failures, refusals, ranks " +
				"and the entry point test(...).",
			Builtins: []*Builtin{
				{
					Name: "test", Module: ModTest,
					Params: []Param{
						req("name", typ.str, "Test address owner/name, a literal: stroppy/tpcc, acme/checkout. Texts: title, about."),
						req("version", typ.str, "Semver X.Y.Z, a literal; work in progress is X.Y.Z-rc.N."),
						req("inputs", List(typ.input()), "The launch form; in code i.<key>."),
						req("stand", fnT([]*Type{typ.i, typ.env}, typ.decl),
							"Declares machines, services and resources: stand(i, env) -> list."),
						OptFnParam("can_start", []*Type{typ.i, typ.st}, typ.noRes,
							"Refuses the launch on bound hardware: refuse(refusal, ...) inside."),
						opt("steps", List(typ.step()), "[]", "Steps: progress, ETA, timeline and the windows of results."),
						opt("measures", List(Ref(TMeasure)), "[]", "What the test measures: live series and results."),
						opt("alerts", List(Ref(TAlert)), "[]", "Checks of series during the run."),
						opt("files", List(Ref(TFile)), "[]", "Files of the run (reports, configs)."),
						opt("failures", List(Ref(TFailure)), "[]", "Declared reasons of a test failure."),
						opt("refusals", List(Ref(TRefusal)), "[]", "Declared reasons of a refused launch."),
						req("run", fnT([]*Type{typ.ctx, typ.i, typ.st}, typ.noRes),
							"The body of the test: run(ctx, i, st); only actions."),
						opt("pages", Ref(TPages), "None",
							"What to show; every missing surface gets its default (see pages)."),
						opt("ranks", List(Ref(TRank)), "[]", "Ratings of the package over the results."),
						opt("metrics", List(Ref(TPick)), "[]",
							"What the Metrics tab of a run opens with: the metrics that matter, in order."),
						opt("rules", List(Ref(TRule)), "[]", "Form-wide CEL rules over the inputs."),
						opt("score", Union(Ref(TMeasure), List(Ref(TMeasure))), "None",
							"The measure that is the test's score: its result heads the run list, its series is the trend. "+
								"A test whose modes yield different results gives a list: the first one the run recorded is its score."),
						opt("system", Union(typ.str, Dict(typ.str, typ.str), fnT([]*Type{typ.i}, Dict(typ.str, typ.str))), "None",
							"What is under test, in the run list: {name: version} with the main part first, or a function of "+
								"the inputs that answers one. A plain name goes over the value of the first system input. "+
								"None: that input names the system itself."),
					},
					Result: Ref(TTest), Doc: "The test: test.star calls it once. The packages it loads are its parts, " +
						"pinned to exact versions when the test is published.",
				},
				{
					Name: "step", Module: ModTest,
					Params: []Param{
						req("key", typ.str, "Step key; texts steps.<key>."),
						opt("expected", Union(typ.dur, fnT([]*Type{typ.i}, typ.dur)), "None",
							"Planned duration or a function of the inputs: the estimate before the launch and the ETA."),
						opt("progress", Ref(TProgress), "None",
							"Share of the step and the tool's activities from metrics."),
					},
					Result: typ.step(), Doc: "A kind of window of the run: an action carries it as step = s, once or many times.",
				},
				{
					Name: "progress", Module: ModTest,
					Params: []Param{
						opt("ratio", typ.src(), "None", "Metric that is the share of the step done, 0..1."),
						opt("activities", typ.src(), "None",
							"Metric of the tool's activities (step, activity, worker, done, total)."),
					},
					Result: Ref(TProgress), Doc: "Progress of a step from Victoria, as native progress today.",
				},
				{
					Name: "measure", Module: ModTest,
					Params: []Param{
						req("key", typ.str, "Measure key; texts measures.<key>."),
						req("unit", typ.str, "Unit code (Grafana: reqps, ms, percent, s) or the package's own (tpmC)."),
						req("better", typ.higher, "Whether a higher or a lower value is better."),
						opt("series", typ.src(), "None", "Live series from the first point of the run."),
						opt("result", Ref(TAggregate), "None",
							"Result over a step window (avg/p95/last...); otherwise run records it."),
						opt("by", typ.strL, "[]", "Labels of the series that split the result (tx, quantile)."),
					},
					Result: Ref(TMeasure), Doc: "A quantity: a live series during the run and one result after it.",
				},
				{
					Name: "alert", Module: ModTest,
					Params: []Param{
						req("key", typ.str, "Alert key; texts alerts.<key>."),
						req("measure", Ref(TMeasure), "The series watched."),
						opt("above", typ.num, "None", "Fires when the value stays above this for hold."),
						opt("below", typ.num, "None", "Fires when the value stays below this for hold."),
						opt("level", Enum("warn", "fail"), "\"warn\"",
							"warn marks the timeline; fail fails the test with this key."),
						opt("hold", typ.dur, "minutes(1)", "How long the condition must hold before it fires."),
					},
					Result: Ref(TAlert), Doc: "A check of a series during the run; exactly one of above or below.",
				},
				{
					Name: "file", Module: ModTest,
					Params: []Param{
						req("key", typ.str, "File key; texts files.<key>."),
						opt("kind", Enum("json", "text", "archive"), "\"json\"",
							"json: a Starlark value; text: a string; archive: binary."),
						opt("schema", Any(), "None", "Expected structure (a JSON schema) checked at save."),
					},
					Result: Ref(TFile), Doc: "A file of the run: ctx.save stores given content, or a machine's file, under it.",
				},
				{
					Name: "failure", Module: ModTest,
					Params: []Param{
						req("key", typ.str, "Failure key; texts failures.<key>."),
						opt("params", typ.strL, "[]", "Parameters the text's placeholders name."),
					},
					Result: Ref(TFailure), Doc: "A reason of a test failure: ctx.fail(failure, **params).",
				},
				{
					Name: "refusal", Module: ModTest,
					Params: []Param{
						req("key", typ.str, "Refusal key; texts refusals.<key>."),
						opt("field", typ.input(), "None", "The input the refusal is shown at."),
						opt("params", typ.strL, "[]", "Parameters the text's placeholders name."),
					},
					Result: Ref(TRefusal), Doc: "A reason of a refused launch: refuse(refusal, **params) in can_start.",
				},
				{
					Name: "rank", Module: ModTest,
					Params: []Param{
						req("key", typ.str, "Rank key; texts ranks.<key>."),
						req("measure", Ref(TMeasure), "The measure rated."),
						opt("aggregate", Enum("best", "median", "latest"), "\"best\"",
							"How runs of one inputs set are reduced."),
						opt("compare_by", List(Union(typ.input(), Ref(TLabel))), "[]",
							"Inputs and labels that must match to compare."),
						opt("partition", List(Ref(TLabel)), "[]", "Labels that split the rating into tables (hw_class)."),
					},
					Result: Ref(TRank), Doc: "A rating of the package over the results.",
				},
				{
					Name: "pick", Module: ModTest,
					Params: []Param{
						req("key", typ.str, "Pick key; texts metrics.<key>."),
						opt("name", typ.str, "None", "A recorded metric of the run, read with fn, by and agg."),
						opt("expr", typ.str, "None", "A MetricsQL expression of the run instead of a name: it aggregates by itself."),
						opt("fn", Enum("value", "rate"), "\"value\"", "The stored values or their per-second increase."),
						opt("by", typ.strL, "[]", "Labels that split a name into lines."),
						opt("agg", Enum("sum", "avg", "max", "min"), "\"sum\"", "How a name's lines of one group are reduced."),
					},
					Result: Ref(TPick), Doc: "A metric the Metrics tab of a run opens with.",
				},
				{
					Name: "refuse", Module: ModTest,
					Params: []Param{
						req("refusal", Ref(TRefusal), "A declared refusal."),
						KwParamsParam("params", typ.str, Any(), "The declared parameters."),
					},
					Result: None(), Doc: "Refuses the launch from can_start(i, st); the refusal is shown at its field.",
				},
				{
					Name: "rule", Module: ModTest,
					Params: []Param{
						req("cel", typ.str, "CEL over root: true is valid."),
						req("key", typ.str, "Text key rules.<key> shown when false."),
					},
					Result: Ref(TRule), Doc: "A CEL rule: form-wide in test(rules), of one input in input.*(rules).",
				},
				{
					Name: "at", Module: ModTest,
					Params: []Param{
						req("when", typ.src(), "A source the tool publishes: the window opens when it turns positive."),
						req("step", typ.step(), "The step whose window opens."),
						opt("expected", typ.dur, "None", "The window's planned duration, over the step's."),
					},
					Result: Ref(TAt), Doc: "A window of an action that opens on the tool's own signal: step = [s_load, at(...), ...].",
				},
				{
					Name: "hw_class", Module: ModTest, Result: Ref(TLabel),
					Doc: "Platform label: the effective class of the loaded roles.",
				},
				{
					Name: "hw_fingerprint", Module: ModTest, Result: Ref(TLabel),
					Doc: "Platform label: the hardware fingerprint of the loaded roles.",
				},
				{
					Name: "origin", Module: ModTest, Result: Ref(TLabel),
					Doc: "Platform label: provisioned or brought.",
				},
				{
					Name: "provider", Module: ModTest, Result: Ref(TLabel),
					Doc: "Platform label: the cloud provider.",
				},
				{
					Name: "minutes", Module: ModTest, Params: []Param{req("n", typ.num, "Minutes.")},
					Result: durT(typ), Doc: "A duration in minutes; durations are a type, never strings.",
				},
				{
					Name: "seconds", Module: ModTest, Params: []Param{req("n", typ.num, "Seconds.")},
					Result: durT(typ), Doc: "A duration in seconds.",
				},
				{Name: "input.int", Module: ModTest, Params: typ.inputParams(
					opt("default", typ.int, "None", "Default; required when there is none."),
					opt("min", typ.int, "None", "Inclusive lower bound."),
					opt("max", typ.int, "None", "Inclusive upper bound."),
					opt("gt", typ.int, "None", "Exclusive lower bound."),
					opt("lt", typ.int, "None", "Exclusive upper bound."),
					opt("one_of", typ.intL, "None", "Allowed values."),
					opt("not_in", typ.intL, "None", "Forbidden values."),
					opt("multiple_of", typ.int, "None", "The value is divisible by it."),
				), Result: typ.input(), Doc: "An integer input."},
				{Name: "input.float", Module: ModTest, Params: typ.inputParams(
					opt("default", typ.num, "None", "Default; required when there is none."),
					opt("min", typ.num, "None", "Inclusive lower bound."),
					opt("max", typ.num, "None", "Inclusive upper bound."),
					opt("gt", typ.num, "None", "Exclusive lower bound."),
					opt("lt", typ.num, "None", "Exclusive upper bound."),
				), Result: typ.input(), Doc: "A number input."},
				{Name: "input.bool", Module: ModTest, Params: typ.inputParams(
					opt("default", typ.bool, "None", "Default; required when there is none."),
				), Result: typ.input(), Doc: "A boolean input."},
				{Name: "input.string", Module: ModTest, Params: typ.inputParams(
					opt("default", typ.str, "None", "Default; required when there is none."),
					opt("min_len", typ.int, "None", "Minimal length."),
					opt("max_len", typ.int, "None", "Maximal length."),
					opt("pattern", typ.str, "None", "Regular expression the value must match."),
					opt("one_of", typ.strL, "None", "Allowed values."),
					opt("not_in", typ.strL, "None", "Forbidden values."),
					opt("format", Enum(formatNames()...), "None", "A standard format the value must have."),
					opt("secret", typ.bool, "False", "Masked in forms and logs."),
				), Result: typ.input(), Doc: "A string input."},
				{Name: "input.text", Module: ModTest, Params: typ.inputParams(
					opt("default", typ.str, "\"\"", "Default; empty when there is none."),
					opt("secret", typ.bool, "False", "Masked in forms and logs."),
				), Result: typ.input(), Doc: "A multi-line string input."},
				{Name: "input.choice", Module: ModTest, Params: typ.inputParams(
					req("options", Union(typ.strL, Dict(typ.str, typ.str)), "Allowed values, or value -> label."),
					opt("default", typ.str, "None", "Default; the first option when there is none and the input is not optional."),
				), Result: typ.input(), Doc: "One of a fixed set of strings."},
				{Name: "input.json", Module: ModTest, Params: typ.inputParams(
					opt("default", Any(), "None", "JSON default value."),
				), Result: typ.input(), Doc: "A free JSON input. The test validates its domain shape."},
				{Name: "input.duration", Module: ModTest, Params: typ.inputParams(
					opt("default", typ.dur, "None", "Default; required when there is none."),
					opt("min", typ.dur, "None", "Inclusive lower bound."),
					opt("max", typ.dur, "None", "Inclusive upper bound."),
					opt("gt", typ.dur, "None", "Exclusive lower bound."),
					opt("lt", typ.dur, "None", "Exclusive upper bound."),
				), Result: typ.input(), Doc: "A duration input (a form field in the unit the user picks)."},
				{Name: "input.object", Module: ModTest, Params: typ.inputParams(
					req("fields", List(typ.input()), "The fields; their keys are the object's keys."),
					opt("default", Dict(typ.str, Any()), "None", "Default; the fields' own defaults when there is none."),
					opt("strict", typ.bool, "True", "An unknown key is refused."),
				), Result: typ.input(), Doc: "An object of typed fields; in code a dict."},
				{Name: "input.list", Module: ModTest, Params: typ.inputParams(
					req("item", typ.input(), "The item; its key names it in errors."),
					opt("default", List(Any()), "None", "Default; top-level inputs only."),
					opt("min_items", typ.int, "None", "Minimal number of items."),
					opt("max_items", typ.int, "None", "Maximal number of items."),
					opt("unique", typ.bool, "False", "Items are unique."),
					opt("count", typ.str, "None", "CEL over root: the exact number of items."),
				), Result: typ.input(), Doc: "A list of items of one input kind."},
				{Name: "input.map", Module: ModTest, Params: typ.inputParams(
					req("value", typ.input(), "The value of every entry; the keys are free strings."),
					opt("default", Dict(typ.str, Any()), "None", "Default; top-level inputs only."),
					opt("min_entries", typ.int, "None", "Minimal number of entries."),
					opt("max_entries", typ.int, "None", "Maximal number of entries."),
				), Result: typ.input(), Doc: "A map of free string keys to values of one input kind."},
				{Name: "input.oneof", Module: ModTest, Params: typ.inputParams(
					req("discriminator", typ.str, "The key that names the variant."),
					req("variants", Dict(typ.str, List(typ.input())), "Variant -> its fields."),
					opt("default", Dict(typ.str, Any()), "None", "Default; top-level inputs only."),
				), Result: typ.input(), Doc: "An object whose fields depend on its variant; in code a dict."},
			},
			Objects: []*ObjectType{
				{Name: TTest, Module: ModTest, Doc: "The test definition.", Attrs: []*Attr{
					Field("key", typ.str, "Test key."),
					Field("inputs", List(typ.input()), "Inputs."),
					Field("steps", List(typ.step()), "Steps."),
					Field("measures", List(Ref(TMeasure)), "Measures."),
					Field("failures", List(Ref(TFailure)), "Failures."),
					Field("refusals", List(Ref(TRefusal)), "Refusals."),
					Field("files", List(Ref(TFile)), "Files."),
					Field("alerts", List(Ref(TAlert)), "Alerts."),
					Field("ranks", List(Ref(TRank)), "Ranks."),
					Field("metrics", List(Ref(TPick)), "Metrics."),
					Field("run", typ.call, "The body."),
					Field("stand", typ.call, "The declaration."),
					Field("can_start", typ.call, "The refusals, or None."),
				}},
				{Name: TStep, Module: ModTest, Doc: "A step.", Attrs: []*Attr{
					Field("key", typ.str, "Step key."),
					Field("expected", Union(typ.dur, typ.call, None()), "Planned duration or function."),
				}},
				{Name: TProgress, Module: ModTest, Doc: "Progress of a step."},
				{Name: TMeasure, Module: ModTest, Doc: "A quantity.", Attrs: []*Attr{
					Field("key", typ.str, "Measure key."),
					Field("unit", typ.str, "Unit."),
					Field("better", typ.str, "higher or lower."),
					Method("value", []Param{KwParamsParam("labels", typ.str, typ.str, "Label values when the measure has by.")},
						typ.src(), "The result: last value during the run, the result after."),
					Method("series", []Param{KwParamsParam("labels", typ.str, typ.str, "Label values when the measure has by.")},
						typ.src(), "The live series."),
				}},
				{Name: TAlert, Module: ModTest, Doc: "A series check."},
				{Name: TFile, Module: ModTest, Doc: "A run file.", Attrs: []*Attr{
					Field("key", typ.str, "File key."),
					Field("kind", typ.str, "json, text or archive."),
					Method("at", []Param{
						req("path", typ.str, "JSON path into the file; filters allowed: $.checks[*], $.tests[?(@.ok)]."),
					}, typ.src(), "A source reading the stored JSON."),
				}},
				{Name: TFailure, Module: ModTest, Doc: "A failure reason.", Attrs: []*Attr{
					Field("key", typ.str, "Failure key."),
					Field("params", typ.strL, "Parameter names."),
				}},
				{Name: TRefusal, Module: ModTest, Doc: "A refusal reason.", Attrs: []*Attr{
					Field("key", typ.str, "Refusal key."),
					Field("params", typ.strL, "Parameter names."),
				}},
				{Name: TRank, Module: ModTest, Doc: "A rating."},
				{Name: TPick, Module: ModTest, Doc: "A picked metric."},
				{Name: TRule, Module: ModTest, Doc: "A form rule."},
				{Name: TAt, Module: ModTest, Doc: "A window that opens on a tool's signal."},
				{Name: TLabel, Module: ModTest, Doc: "A platform label."},
				{Name: TInput, Module: ModTest, Doc: "A field of the launch form.", Attrs: []*Attr{
					Field("key", typ.str, "Input key."),
					Field("kind", typ.str, "int, float, bool, string, text, choice, duration or size."),
				}},
				{
					Name: TDuration, Module: ModTest,
					Doc: "A duration: minutes(n), seconds(n); adds, subtracts, compares. Not a string.",
				},
				{Name: TInputs, Module: ModTest, Doc: "The inputs record: a field per input key, i.warehouses."},
				{Name: TEnv, Module: ModTest, Doc: "The launch profile given to stand.", Attrs: []*Attr{
					Field("provider", typ.str, "Cloud provider: yandex."),
					Field("profile", typ.str, "Provider profile name."),
					Field("region", typ.str, "Region."),
					Field("run_id", typ.str, "The run UUID; empty outside a run."),
					Field("disk_classes", Dict(typ.str, typ.str), "Disk class -> provider disk type."),
					Method("machine", []Param{req("role", typ.str, "Role key.")}, Ref(TRoleMachine),
						"The machine the launch gives the role: the one it orders, or the least of a stand's machines. "+
							"A package reads it, never chooses it."),
				}},
				{Name: TRoleMachine, Module: ModTest, Doc: "The machine the launch gives a role.", Attrs: []*Attr{
					Field("vcpu", Union(typ.int, None()), "vCPU; None when unknown."),
					Field("ram_gb", Union(typ.num, None()), "RAM in GB; None when unknown."),
				}},
			},
		},
		{
			Name: ModStand,
			Doc:  "The stand declarations returned by stand(i, env): roles, disks, services, jobs, host settings and links.",
			Builtins: []*Builtin{
				{
					Name: "role", Module: ModStand,
					Params: []Param{
						req("key", typ.str, "Role key; in code st.<key>; texts roles.<key>."),
						opt("count", Union(typ.int, typ.call), "1", "Machines, or a function of the inputs."),
						opt("disks", List(Ref(TDisk)), "[]", "Disks of each machine."),
						opt("generator", typ.bool, "False",
							"True: a load generator; left out of the fingerprint. (`load` is a Starlark keyword.)"),
						opt("labels", Dict(typ.str, typ.str), "{}", "Free labels of the role (tier)."),
						opt("zone_spread", typ.int, "1", "Physical zones to spread created machines across, up to three."),
					},
					Result: Ref(TRole), Doc: "A group of machines of one class.",
				},
				{
					Name: "disk", Module: ModStand,
					Params: []Param{
						req("key", typ.str, "Disk key; on a machine m.disk(key)."),
						opt("need", Union(typ.num, fnT([]*Type{typ.i}, typ.num)), "None",
							"What the workload takes, in GB, or a function of the inputs: the size when the launch gives "+
								"none, and the least size the launch may give. None: the launch has to size it."),
						opt("cls", typ.str, "None", "Provider disk class; the profile's default when None."),
						opt("mount", typ.str, "None", "Mount point on the machine."),
						opt("fs", Enum("ext4", "xfs"), "\"ext4\"", "What a new disk with a mount point is formatted with."),
					},
					Result: Ref(TDisk), Doc: "A disk of a role's machines.",
				},
				{
					Name: "service", Module: ModStand,
					Params: []Param{
						req("key", typ.str, "Service key; in code st.<key>; texts services.<key>."),
						req("on", Union(Ref(TRole), Ref(TSelector)),
							"Where it runs: a role (all machines) or role.first()/role.rest()."),
						req("image", typ.str, "Container image."),
						opt("ports", typ.intL, "[]", "Published ports."),
						opt("cmd", Union(typ.strL, fnT([]*Type{typ.mach()}, typ.strL)), "[]",
							"Command, or a function of the machine."),
						opt("args", typ.strL, "[]", "Arguments appended to the command."),
						opt("env", Union(Dict(typ.str, typ.str), fnT([]*Type{typ.mach()}, Dict(typ.str, typ.str))), "{}",
							"Environment, or a function of the machine."),
						opt("files", Union(Dict(typ.str, typ.str), fnT([]*Type{typ.mach()}, Dict(typ.str, typ.str))), "{}",
							"Files path -> content, or a function of the machine."),
						opt("ready", Union(typ.strL, typ.call), "None",
							"Readiness argv (waited for in deploy) or a function of the machine."),
						opt("logs", typ.str, "None", "Log format: json, logfmt, regex."),
						opt("scrape", typ.str, "None", "Metrics endpoint: :9187/metrics, or a path on the first port (/metrics); "+
							"user@ before it asks as a named user."),
						opt("after", List(Union(Ref(TService), Ref(TJob))), "[]", "Started after these."),
						opt("mounts", Dict(typ.str, typ.str), "{}", "Bind mounts: container path -> host path."),
						opt("restart", typ.str, "None", "Restart policy: always or on-failure; unset = never."),
						opt("ulimits", Dict(typ.str, typ.int), "{}", "Rlimits by name; soft and hard alike."),
						opt("shm_size_mb", typ.int, "None", "Size of /dev/shm in MB; 0 = Docker's default."),
						opt("security_opt", typ.strL, "[]", "Docker --security-opt values."),
						opt("entrypoint", typ.strL, "[]", "Docker entrypoint argv; empty keeps the image entrypoint."),
						opt("tls", Ref(TTLS), "None", "A member of a run's TLS group: certificates mounted in its directory."),
						opt("ssh_group", typ.str, "None", "Services sharing an SSH trust group in this run."),
						opt("ssh_dir", typ.str, "None", "Container directory for the generated identity files."),
						opt("ready_interval", typ.dur, "None", "Interval between readiness probes, from one second to one minute."),
						opt("ready_attempts", typ.int, "None", "Readiness probes before failing, from 1 to 120."),
					},
					Result: Ref(TService), Doc: "A long-running container; the deploy waits for ready.",
				},
				{
					Name: "job", Module: ModStand,
					Params: []Param{
						req("key", typ.str, "Job key; texts jobs.<key>."),
						req("on", Union(Ref(TRole), Ref(TSelector)), "Where it runs."),
						req("image", typ.str, "Container image."),
						req("cmd", Union(typ.strL, fnT([]*Type{typ.mach()}, typ.strL)), "Command, or a function of the machine."),
						opt("args", typ.strL, "[]", "Arguments."),
						opt("env", Union(Dict(typ.str, typ.str), fnT([]*Type{typ.mach()}, Dict(typ.str, typ.str))), "{}",
							"Environment."),
						opt("files", Union(Dict(typ.str, typ.str), fnT([]*Type{typ.mach()}, Dict(typ.str, typ.str))), "{}",
							"Files."),
						opt("after", List(Union(Ref(TService), Ref(TJob))), "[]", "Run after these."),
						opt("mounts", Dict(typ.str, typ.str), "{}", "Bind mounts: container path -> host path."),
						opt("ulimits", Dict(typ.str, typ.int), "{}", "Rlimits by name; soft and hard alike."),
						opt("shm_size_mb", typ.int, "None", "Size of /dev/shm in MB; 0 = Docker's default."),
						opt("security_opt", typ.strL, "[]", "Docker --security-opt values."),
						opt("entrypoint", typ.strL, "[]", "Docker entrypoint argv; empty keeps the image entrypoint."),
						opt("tls", Ref(TTLS), "None", "A member of a run's TLS group: certificates mounted in its directory."),
					},
					Result: Ref(TJob), Doc: "A one-shot task; order comes only from after and references.",
				},
				{
					Name: "host.sysctl", Module: ModStand,
					Params: []Param{
						req("values",
							Union(Dict(typ.str, Union(typ.int, typ.str)), fnT([]*Type{typ.mach()}, Dict(typ.str, Union(typ.int, typ.str)))),
							"Kernel parameters, or a function of the machine."),
						typ.onParam(),
					},
					Result: Ref(THost), Doc: "Kernel parameters, reverted after the run.",
				},
				{Name: "host.sysfs", Module: ModStand, Params: []Param{
					req("path", typ.str, "sysfs path."), req("value", typ.str, "Value."), typ.onParam(),
				}, Result: Ref(THost), Doc: "A sysfs setting, reverted after the run."},
				{
					Name: "host.clock_sync", Module: ModStand, Params: []Param{typ.onParam()},
					Result: Ref(THost), Doc: "Synchronize the clock on a new disposable machine.",
				},
				{Name: "host.dir", Module: ModStand, Params: []Param{
					req("path", typ.str, "Directory."), opt("mode", typ.str, "\"0755\"", "Octal mode."),
					opt("owner", typ.str, "\"root:root\"", "owner:group."), typ.onParam(),
				}, Result: Ref(THost), Doc: "A directory."},
				{Name: "host.unit", Module: ModStand, Params: []Param{
					req("name", typ.str, "Systemd unit name."), req("content", typ.str, "Unit file."),
					opt("enable", typ.bool, "True", "Start and enable."), typ.onParam(),
				}, Result: Ref(THost), Doc: "A systemd unit."},
				{Name: "host.mount", Module: ModStand, Params: []Param{
					req("path", typ.str, "Mount point."), req("source", typ.str, "Device or remote."),
					req("fstype", typ.str, "Filesystem type."), opt("opts", typ.strL, "[]", "Mount options."), typ.onParam(),
				}, Result: Ref(THost), Doc: "A mount, unmounted after the run."},
				{
					Name: "process", Module: ModStand,
					Params: []Param{
						req("key", typ.str, "What the topology calls it."),
						req("service", Ref(TService), "The service whose container runs it."),
						req("port", typ.int, "The port it answers on."),
					},
					Result: Ref(TProcess), Doc: "A program inside a service's container that others talk to apart from the service, " +
						"like the manager beside the server it starts. An end of a link; the topology shows it on its own.",
				},
				{
					Name: "link", Module: ModStand,
					Params: []Param{
						req("from", Union(Ref(TRole), Ref(TService), Ref(TJob), Ref(TSelector), Ref(TProcess)), "Who connects."),
						req("to", Union(Ref(TRole), Ref(TService), Ref(TRef), Ref(TProcess)), "To whom."),
						opt("protocol", typ.str, "\"tcp\"",
							"How they talk: tcp, http, grpc, otlp, prometheus_pull, or a name of your own."),
						opt("port", typ.int, "None", "The port dialed; None: the first the target declares."),
						opt("label", typ.str, "None", "What the link carries, a word or two."),
						opt("local", typ.bool, "False", "The target's instance on the same machine only (127.0.0.1)."),
					},
					Result: Ref(TLink), Doc: "`from` reaches `to`: checked by netcheck and shown in the topology. " +
						"A service linked to itself is a cluster: every instance reaches the others.",
				},
				{
					Name: "tls", Module: ModStand,
					Params: []Param{
						req("group", typ.str, "The run's TLS group: one authority, made on the first machine of its nodes."),
						req("dir", typ.str, "Container directory: ca.crt, and node.crt and node.key, or client.<user>.crt and .key."),
						opt("user", typ.str, "None", "A client certificate for this user instead of a node certificate."),
					},
					Result: Ref(TTLS),
					Doc:    "Membership in a run's TLS group. A node certificate names every machine of the stand and localhost.",
				},
			},
			Objects: []*ObjectType{
				{Name: TRole, Module: ModStand, Doc: "A group of machines.", Attrs: []*Attr{
					Field("key", typ.str, "Role key."),
					Field("count", typ.int, "Machines."),
					Field("generator", typ.bool, "Load generator."),
					Field("vcpu", Union(typ.int, None()), "The least vCPU of its machines: what the launch ordered or a "+
						"stand's machines' facts; None when one is unknown."),
					Field("ram_gb", Union(typ.num, None()), "The least RAM in GB of its machines; None when one is unknown."),
					Method("first", nil, Ref(TSelector), "The first machine."),
					Method("at", []Param{req("index", typ.int, "Zero-based machine index.")}, Ref(TSelector), "One machine by index."),
					Method("rest", nil, Ref(TSelector), "All but the first."),
					Method("instances", nil, List(Ref(TInstance)), "Bound machines, available during deployment."),
					Method("all", nil, List(Ref(TSelector)), "Every machine."),
				}},
				{Name: TDisk, Module: ModStand, Doc: "A disk."},
				{Name: TService, Module: ModStand, Doc: "A service.", Attrs: []*Attr{
					Field("key", typ.str, "Service key."),
					Field("image", typ.str, "Image."),
					Field("ports", typ.intL, "Ports."),
					Field("cmd", Union(typ.strL, fnT([]*Type{typ.mach()}, typ.strL)), "Command, or a function of the machine."),
					Field("entrypoint", typ.strL, "Docker entrypoint argv; empty keeps the image's."),
					Field("args", typ.strL, "Arguments appended to the command."),
					Field("env", Union(Dict(typ.str, typ.str), fnT([]*Type{typ.mach()}, Dict(typ.str, typ.str))), "Environment."),
					Field("files", Union(Dict(typ.str, typ.str), fnT([]*Type{typ.mach()}, Dict(typ.str, typ.str))), "Files."),
					Field("ready", Union(typ.strL, typ.call), "Readiness argv."),
					Field("logs", typ.str, "Log format."),
					Field("scrape", typ.str, "Metrics endpoint: :9187/metrics, or a path on the first port."),
					Field("after", typ.intL, "Started after these."),
					Field("mounts", Dict(typ.str, typ.str), "Bind mounts: container path -> host path."),
					Field("restart", typ.str, "Restart policy."),
					Field("ulimits", Dict(typ.str, typ.int), "Rlimits by name."),
					Field("shm_size_mb", typ.int, "Size of /dev/shm in MB."),
					Field("security_opt", typ.strL, "Docker --security-opt values."),
					Field("tls", Union(Ref(TTLS), None()), "TLS group membership, or None."),
					Method("on", []Param{req("sel", Ref(TSelector), "Machine selector.")}, Ref(TRef),
						"A lazy reference to the instance on that machine (ip, port)."),
				}},
				{Name: TJob, Module: ModStand, Doc: "A job.", Attrs: []*Attr{
					Field("key", typ.str, "Job key."),
					Field("image", typ.str, "Image."),
					Field("cmd", Union(typ.strL, fnT([]*Type{typ.mach()}, typ.strL)), "Command, or a function of the machine."),
					Field("entrypoint", typ.strL, "Docker entrypoint argv; empty keeps the image's."),
					Field("args", typ.strL, "Arguments."),
					Field("env", Union(Dict(typ.str, typ.str), fnT([]*Type{typ.mach()}, Dict(typ.str, typ.str))), "Environment."),
					Field("files", Union(Dict(typ.str, typ.str), fnT([]*Type{typ.mach()}, Dict(typ.str, typ.str))), "Files."),
					Field("after", typ.intL, "Run after these."),
					Field("mounts", Dict(typ.str, typ.str), "Bind mounts: container path -> host path."),
					Field("ulimits", Dict(typ.str, typ.int), "Rlimits by name."),
					Field("shm_size_mb", typ.int, "Size of /dev/shm in MB."),
					Field("security_opt", typ.strL, "Docker --security-opt values."),
					Field("tls", Union(Ref(TTLS), None()), "TLS group membership, or None."),
				}},
				{Name: TLink, Module: ModStand, Doc: "A connection."},
				{Name: TProcess, Module: ModStand, Doc: "A program inside a service's container.", Attrs: []*Attr{
					Field("key", typ.str, "Its name."),
					Field("port", typ.int, "The port it answers on."),
				}},
				{Name: TTLS, Module: ModStand, Doc: "Membership in a run's TLS group.", Attrs: []*Attr{
					Field("group", typ.str, "Group."),
					Field("dir", typ.str, "Container directory."),
					Field("user", typ.str, "Client user, empty for a node."),
				}},
				{Name: TSelector, Module: ModStand, Doc: "A selection of a role's machines.", Attrs: []*Attr{
					Field("role", typ.str, "Role key."),
					Field("all", typ.bool, "Every machine."),
					Field("index", Union(typ.int, None()), "The fixed index, or None."),
				}},
				{
					Name: TRef, Module: ModStand,
					Doc: "A lazy typed value resolved at deploy: ip, endpoint, secret stay references until the container env.",
					Attrs: []*Attr{
						Field("ip", typ.str, "Machine address."),
						Field("endpoint", typ.str, "Service endpoint."),
						Field("secret", typ.str, "A secret: a reference until the env."),
						Method("port", []Param{req("n", typ.int, "Port number.")}, typ.int, "The published port."),
						Method("instances", []Param{}, List(Ref(TInstance)),
							"The service's instance on every machine of the selection, in order, resolved at deploy.",
						),
					},
				},
				{Name: THost, Module: ModStand, Doc: "A host setting with a revert."},
				{Name: TMachine, Module: ModStand, Doc: "A bound machine (in st and in can_start/run).", Attrs: []*Attr{
					Field("name", typ.str, "Machine name."),
					Field("ip", typ.str, "Internal address."),
					Field("zone", typ.str, "Physical zone of the machine, when known."),
					Field("public_ip", typ.str, "Public address, empty when none."),
					Field("role", typ.str, "Role key."),
					Field("hardware", Ref(THardware), "CPU, RAM, disks, calibration."),
					Method("disk", []Param{req("key", typ.str, "Disk key.")}, Ref(TDiskView), "A disk of the machine."),
				}},
				{Name: TDiskView, Module: ModStand, Doc: "A disk of a machine.", Attrs: []*Attr{
					Field("gb", typ.num, "Size."),
					Field("cls", typ.str, "Class."),
					Field("mount", typ.str, "Mount point."),
				}},
				{Name: THardware, Module: ModStand, Doc: "What a machine is.", Attrs: []*Attr{
					Field("cpu", typ.int, "vCPU."),
					Field("ram_gb", typ.num, "RAM."),
					Field("disks", List(Ref(TDiskView)), "Disks."),
					Field("calib", Dict(typ.str, typ.num),
						"Calibration: cpu_st, cpu_mt, mem_gbps, disk_iops, disk_mbps, steal, net_gbps."),
				}},
				{Name: TInstance, Module: ModStand, Doc: "A service instance on a machine.", Attrs: []*Attr{
					Field("ip", typ.str, "Machine address."),
					Field("machine", Ref(TMachine), "The machine."),
					Method("port", []Param{req("n", typ.int, "Port.")}, typ.int, "Published port."),
				}},
				{
					Name: TSt, Module: ModStand,
					Doc: "The stand after binding: a field per declared key (st.db, st.postgres), plus env, machines, links.",
					Attrs: []*Attr{
						Field("env", Ref(TEnv), "The launch profile."),
						Field("machines", List(typ.mach()), "Every machine."),
						Field("links", List(Ref(TLink)), "The declared links."),
					},
				},
			},
		},
		{
			Name: ModSource,
			Doc:  "Data sources of measures and pages: MetricsQL, CEL, LogsQL and the result aggregates.",
			Builtins: []*Builtin{
				{
					Name: "metric", Module: ModSource, Result: typ.src(),
					Doc: "A series from Victoria within the run.", Params: []Param{req("query", typ.str, "MetricsQL.")},
				},
				{
					Name: "cel", Module: ModSource, Result: typ.src(),
					Doc:    "A boolean or value expression.",
					Params: []Param{req("expr", typ.str, "CEL over the inputs, status and run.*.")},
				},
				{
					Name: "log_counts", Module: ModSource, Result: typ.src(),
					Doc: "Counts of log records from VictoriaLogs.",
					Params: []Param{
						req("query", typ.str, "LogsQL filter."),
						opt("by", typ.strL, "[]", "Fields to group by."),
					},
				},
				{
					Name: "avg", Module: ModSource, Result: Ref(TAggregate), Doc: "Mean over the step window.",
					Params: []Param{req("over", typ.step(), "The step whose window is averaged.")},
				},
				{
					Name: "max", Module: ModSource, Result: Ref(TAggregate), Doc: "Maximum over the step window.",
					Params: []Param{req("over", typ.step(), "The step.")},
				},
				{
					Name: "min", Module: ModSource, Result: Ref(TAggregate), Doc: "Minimum over the step window.",
					Params: []Param{req("over", typ.step(), "The step.")},
				},
				{
					Name: "p50", Module: ModSource, Result: Ref(TAggregate), Doc: "Median over the step window.",
					Params: []Param{req("over", typ.step(), "The step.")},
				},
				{
					Name: "p95", Module: ModSource, Result: Ref(TAggregate),
					Doc: "95th percentile over the step window.", Params: []Param{req("over", typ.step(), "The step.")},
				},
				{
					Name: "p99", Module: ModSource, Result: Ref(TAggregate),
					Doc: "99th percentile over the step window.", Params: []Param{req("over", typ.step(), "The step.")},
				},
				{
					Name: "last", Module: ModSource, Result: Ref(TAggregate), Doc: "Last value in the step window.",
					Params: []Param{req("over", typ.step(), "The step.")},
				},
			},
			Objects: []*ObjectType{
				{Name: TSource, Module: ModSource, Doc: "A data source.", Attrs: []*Attr{
					Field("kind", typ.str, "metric, cel, log_counts, measure.value, measure.series, file."),
				}},
				{Name: TAggregate, Module: ModSource, Doc: "An aggregate over a step.", Attrs: []*Attr{
					Field("fn", typ.str, "avg, max, min, p50, p95, p99, last."),
					Field("over", typ.step(), "The step."),
				}},
			},
		},
		{
			Name: ModUI,
			Doc:  "Pages and widgets: what the test shows on every surface.",
			Builtins: []*Builtin{
				{
					Name: "pages", Module: ModUI,
					Params: []Param{
						opt("row", Union(Dict(Ref(TColumn), Ref(TWidget)), typ.widget()), "None",
							"Cells of run tables: column -> widget, or one widget. Default: the first two measures, value and sparkline."),
						opt("results", typ.widget(), "None", "Results tab. Default: all measures, results and series."),
						opt("overview", typ.widget(), "None", "Block on the overview. Default: empty."),
						opt("sidebar", Union(List(typ.input()), typ.widget()), "None",
							"Run sidebar. Default: all inputs; a list of inputs shows those alone."),
						opt("report", typ.widget(), "None", "Public report. Default: results."),
						opt("card", typ.widget(), "None", "Library card. Default: default inputs and description."),
						opt("tile", typ.widget(), "None", "Dashboard tile. Default: the first measure."),
						opt("compare", typ.widget(), "None", "Special comparison. Default: auto comparison of results."),
					},
					Result: Ref(TPages), Doc: "The surfaces of the test; every missed field gets its default.",
				},
				{
					Name: "column", Module: ModUI, Result: Ref(TColumn), Doc: "A column of the run table the package adds.",
					Params: []Param{req("key", typ.str, "Column key; texts columns.<key>.")},
				},
				{
					Name: "fmt", Module: ModUI, Result: typ.widget(),
					Doc: "A text with placeholders: fmt(\"subject\", version = version).",
					Params: []Param{
						req("key", typ.str, "Text key texts.<key>."),
						KwParamsParam("params", typ.str, Any(), "Placeholder values."),
					},
				},
				{
					Name: "var", Module: ModUI, Result: Ref(TVar),
					Doc: "A selector over a label's values, kept in the URL.",
					Params: []Param{
						req("key", typ.str, "Variable key; texts vars.<key>."),
						opt("label", typ.str, "None", "Label to pick values of; the key when None."),
					},
				},
				{
					Name: "section", Module: ModUI, Result: typ.widget(), Doc: "A titled block.",
					Params: []Param{
						req("key", typ.str, "Section key; texts sections.<key>."),
						VariadicParam("children", typ.widget(), "Widgets inside."),
					},
				},
				{
					Name: "grid", Module: ModUI, Result: typ.widget(), Doc: "A grid of widgets.",
					Params: []Param{
						VariadicParam("children", typ.widget(), "Widgets."),
						opt("cols", typ.int, "None", "Columns."),
					},
				},
				{
					Name: "tabs", Module: ModUI, Result: typ.widget(), Doc: "Tabs of widgets.",
					Params: []Param{VariadicParam("tabs", Tuple(typ.str, typ.widget()), "Pairs (key, widget).")},
				},
				{
					Name: "stat", Module: ModUI, Result: typ.widget(), Doc: "One big value with its delta.",
					Params: typ.withField(
						req("source", typ.src(), "The value."),
						opt("label", typ.str, "None", "Label; the measure key when None."),
					),
				},
				{
					Name: "kv", Module: ModUI, Result: typ.widget(), Doc: "Key-value list.",
					Params: []Param{req("fields", Dict(typ.str, typ.src()), "Label key -> source.")},
				},
				{
					Name: "checks", Module: ModUI, Result: typ.widget(), Doc: "Ok/fail list.",
					Params: []Param{
						req("source", typ.src(), "Rows to check."),
						opt("ok", typ.src(), "None", "CEL over a row: status == 'passed'."),
						opt("label", typ.str, "None", "Row field naming the check."),
					},
				},
				{
					Name: "text", Module: ModUI, Result: typ.widget(), Doc: "A translated paragraph.",
					Params: []Param{req("key", typ.str, "Text key texts.<key>.")},
				},
				{
					Name: "code", Module: ModUI, Result: typ.widget(), Doc: "Monospace block.",
					Params: []Param{req("content", Union(typ.src(), typ.str), "Source or literal.")},
				},
				{
					Name: "chart", Module: ModUI, Result: typ.widget(), Doc: "Time series.",
					Params: []Param{VariadicParam("sources", typ.src(), "Series.")},
				},
				{
					Name: "sparkline", Module: ModUI, Result: typ.widget(), Doc: "A small line.",
					Params: []Param{req("source", typ.src(), "Series.")},
				},
				{
					Name: "table", Module: ModUI, Result: typ.widget(), Doc: "A table.",
					Params: []Param{
						req("source", typ.src(), "Rows."),
						opt("sort", typ.str, "None", "Column to sort by."),
						opt("columns", List(typ.str), "[]", "Columns to show; the row's fields when empty."),
					},
				},
				{
					Name: "bargauge", Module: ModUI, Result: typ.widget(), Doc: "Bars.",
					Params: typ.withField(req("source", typ.src(), "Values.")),
				},
				{
					Name: "bar", Module: ModUI, Result: typ.widget(), Doc: "Bar chart.",
					Params: []Param{req("source", typ.src(), "Values.")},
				},
				{
					Name: "histogram", Module: ModUI, Result: typ.widget(), Doc: "Histogram.",
					Params: []Param{req("source", typ.src(), "Buckets.")},
				},
				{
					Name: "percentiles", Module: ModUI, Result: typ.widget(), Doc: "Percentile bands.",
					Params: []Param{req("source", typ.src(), "Series by quantile.")},
				},
				{
					Name: "heatmap", Module: ModUI, Result: typ.widget(), Doc: "Heatmap.",
					Params: []Param{req("source", typ.src(), "Buckets over time.")},
				},
				{
					Name: "state_timeline", Module: ModUI, Result: typ.widget(), Doc: "State timeline.",
					Params: []Param{req("source", typ.src(), "State series.")},
				},
				{Name: "steps", Module: ModUI, Params: []Param{}, Result: typ.widget(), Doc: "The steps timeline."},
				{
					Name: "logs", Module: ModUI, Result: typ.widget(), Doc: "A link into the logs tab.",
					Params: []Param{opt("query", typ.str, "None", "LogsQL filter.")},
				},
				{
					Name: "file_link", Module: ModUI, Result: typ.widget(),
					Doc:    "A link to the file (named file_link: @test already exports file).",
					Params: []Param{req("file", Ref(TFile), "The run file.")},
				},
				{
					Name: "vega", Module: ModUI, Result: typ.widget(), Doc: "A free Vega-Lite chart over the same data.",
					Params: []Param{
						req("spec", Union(Dict(typ.str, Any()), typ.str), "Vega-Lite specification."),
						VariadicParam("sources", typ.src(), "Data frames by name."),
					},
				},
			},
			Objects: []*ObjectType{
				{Name: TPages, Module: ModUI, Doc: "The surfaces.", Attrs: []*Attr{
					Field("row", typ.widget(), "Run table cells."),
					Field("results", typ.widget(), "Results tab."),
					Field("overview", typ.widget(), "Overview block."),
					Field("sidebar", typ.widget(), "Run sidebar."),
					Field("report", typ.widget(), "Public report."),
					Field("card", typ.widget(), "Library card."),
					Field("tile", typ.widget(), "Dashboard tile."),
					Field("compare", typ.widget(), "Special comparison."),
				}},
				{Name: TWidget, Module: ModUI, Doc: "A widget.", Attrs: []*Attr{
					Field("kind", typ.str, "stat, chart, ..."),
					Field("key", typ.str, "Key of titled widgets."),
				}},
				{Name: TColumn, Module: ModUI, Doc: "A column.", Attrs: []*Attr{Field("key", typ.str, "Column key.")}},
				{Name: TVar, Module: ModUI, Doc: "A variable.", Attrs: []*Attr{Field("key", typ.str, "Variable key.")}},
			},
		},
		{
			Name: ModCtx,
			Doc:  "The primitives of run(ctx, i, st): every call is one action and returns its result; there are no exceptions.",
			Builtins: []*Builtin{
				{
					Name: "ctx.container", Module: ModCtx, Result: Ref(TResult),
					Doc: "Runs a container to the end; exit_code is always set, so a non-zero code is data, not an exception.",
					Params: append([]Param{
						req("m", typ.mach(), "Machine."),
						req("image", typ.str, "Image."),
						opt("args", typ.strL, "[]", "Arguments."),
						opt("env", Dict(typ.str, typ.str), "{}", "Environment."),
						opt("files", Dict(typ.str, typ.str), "{}", "Files written into the container before it starts: path -> content."),
						opt("out", typ.str, "None",
							"Container directory mounted into the run directory on the host; the result's out is the host path."),
						opt("managed_ydb", typ.str, "None", "Key of a managed YDB used by this Stroppy container."),
						opt("tls", Ref(TTLS), "None", "A client of a run's TLS group: certificates mounted in its directory."),
					}, typ.windowParams()...),
				},
				{
					Name: "ctx.start", Module: ModCtx, Result: Ref(TJobHandle),
					Doc: "Starts a container in the background; wait.done(job) collects it.",
					Params: append([]Param{
						req("m", typ.mach(), "Machine."),
						req("image", typ.str, "Image."),
						opt("args", typ.strL, "[]", "Arguments."),
						opt("env", Dict(typ.str, typ.str), "{}", "Environment."),
						opt("files", Dict(typ.str, typ.str), "{}", "Files written into the container."),
						opt("out", typ.str, "None",
							"Container directory mounted from the job workspace; wait.done returns its host path."),
						opt("managed_ydb", typ.str, "None", "Key of a managed YDB used by this Stroppy container."),
						opt("tls", Ref(TTLS), "None", "A client of a run's TLS group: certificates mounted in its directory."),
					}, typ.windowParams()...),
				},
				{
					Name: "ctx.command", Module: ModCtx, Result: Ref(TResult),
					Doc: "Runs a command on the host; marks the stand dirty.",
					Params: append([]Param{
						req("m", typ.mach(), "Machine."),
						req("argv", typ.strL, "Command line."),
					}, typ.windowParams()...),
				},
				{
					Name: "ctx.file.read", Module: ModCtx, Result: Ref(TFileResult),
					Doc: "Reads a file. A missing file returns ok=False, empty text and error=not_found; " +
						"one past two MiB as it travels, error=too_large. omit leaves members out of a JSON file " +
						"on its machine, by dotted path where * is every member: a large report without what no " +
						"measure needs.",
					Params: []Param{
						req("m", typ.mach(), "Machine."),
						req("path", typ.str, "Path."),
						opt("omit", typ.strL, "[]", "Members of the JSON file to leave out, by path."),
					},
				},
				{
					Name: "ctx.files.write", Module: ModCtx, Result: Ref(TFileResult),
					Doc: "Writes files: ok, error. Past two MiB together the run fails with too_large.",
					Params: []Param{
						req("m", typ.mach(), "Machine."),
						req("files", Dict(typ.str, typ.str), "path -> content."),
					},
				},
				{
					Name: "ctx.wait.tcp", Module: ModCtx, Result: Ref(TResult), Doc: "Waits for a TCP port.",
					Params: []Param{
						req("from", typ.mach(), "From."),
						req("to", typ.mach(), "To."),
						req("port", typ.int, "Port."),
						opt("timeout", typ.dur, "minutes(1)", "How long to try."),
					},
				},
				{
					Name: "ctx.wait.ready", Module: ModCtx, Result: Ref(TResult), Doc: "Waits for a service's readiness.",
					Params: []Param{req("service", typ.str, "Service key.")},
				},
				{
					Name: "ctx.wait.until", Module: ModCtx, Result: Ref(TResult), Doc: "Waits until the condition is true.",
					Params: []Param{
						req("condition", typ.src(), "Metric or CEL."),
						opt("timeout", typ.dur, "minutes(10)", "How long to wait."),
					},
				},
				{
					Name: "ctx.wait.done", Module: ModCtx, Result: Ref(TResult), Doc: "Waits for a started container.",
					Params: []Param{req("job", Ref(TJobHandle), "A started container.")},
				},
				{
					Name: "ctx.net.probe", Module: ModCtx, Result: Ref(TProbe), Doc: "Probes the network path: ok, latency_ms.",
					Params: []Param{
						req("from", typ.mach(), "From."),
						req("to", typ.mach(), "To."),
					},
				},
				{
					Name: "ctx.sleep", Module: ModCtx, Result: None(), Doc: "A workflow timer.",
					Params: []Param{req("d", typ.dur, "How long."), typ.stepParam(), typ.nameParam()},
				},
				{
					Name: "ctx.parallel", Module: ModCtx, Result: List(Any()),
					Doc:    "Runs functions concurrently and returns their results.",
					Params: []Param{req("fns", List(fnT(nil, typ.noRes)), "Functions run concurrently.")},
				},
				{
					Name: "ctx.record", Module: ModCtx, Result: None(), Doc: "Records results of measures.",
					Params: []Param{
						req("values", Dict(Ref(TMeasure), typ.num), "measure -> value; one call is one milestone."),
						opt("run", typ.str, "None", "The run of a tool the values belong to: a window's name."),
						KwParamsParam("labels", typ.str, typ.str, "Labels of the values."),
					},
				},
				{
					Name: "ctx.save", Module: ModCtx, Result: None(),
					Doc: "Stores a run file: the content given here, or a file of a machine (m and path), which " +
						"leaves the machine as it is, whatever its size. Content past two MiB as it travels fails " +
						"the run with too_large.",
					Params: []Param{
						req("file", Ref(TFile), "The declared file."),
						opt("content", Any(), "None", "A Starlark value for json, a string for text."),
						opt("m", typ.mach(), "None", "Machine of the file to store."),
						opt("path", typ.str, "\"\"", "Path of the file on the machine."),
					},
				},
				{
					Name: "ctx.fail", Module: ModCtx, Result: None(), Doc: "Fails the run.",
					Params: []Param{
						req("failure", Ref(TFailure), "Declared failure."),
						opt("cause", Any(), "None", "A container result: the failure is a tool failure."),
						KwParamsParam("params", typ.str, Any(), "The declared parameters."),
					},
				},
				{
					Name: "ctx.log.debug", Module: ModCtx, Result: None(), Doc: "Logs at debug.",
					Params: logParams(typ),
				},
				{
					Name: "ctx.log.info", Module: ModCtx, Result: None(), Doc: "Logs at info.",
					Params: logParams(typ),
				},
				{
					Name: "ctx.log.warn", Module: ModCtx, Result: None(), Doc: "Logs at warn.",
					Params: logParams(typ),
				},
				{
					Name: "ctx.log.error", Module: ModCtx, Result: None(), Doc: "Logs at error.",
					Params: logParams(typ),
				},
				{
					Name: "ctx.snapshot", Module: ModCtx, Result: None(),
					Doc:    "Takes the machine's network state into an artifact the run reports.",
					Params: []Param{req("m", typ.mach(), "Machine.")},
				},
				{
					Name: "ctx.collector", Module: ModCtx, Result: Ref(TCollector),
					Doc:    "Where a container on the machine sends its telemetry; for a tool that takes its collector from a file.",
					Params: []Param{req("m", typ.mach(), "Machine.")},
				},
			},
			Objects: []*ObjectType{
				{Name: TResult, Module: ModCtx, Doc: "Result of a container or command.", Attrs: []*Attr{
					Field("ok", typ.bool, "Exit code 0."),
					Field("exit_code", typ.int, "Exit code."),
					Field("stderr_tail", typ.str, "Last lines of stderr."),
					Field("stdout", typ.str,
						"A container's stdout, its first 256 KiB: a machine-readable answer; empty for a command."),
					Field("out", typ.str, "Host path of the output directory."),
				}},
				{Name: TCollector, Module: ModCtx, Doc: "The collector of a machine.", Attrs: []*Attr{
					Field("endpoint", typ.str, "OTLP over HTTP, a URL; empty when nothing collects the run's telemetry."),
				}},
				{Name: TFileResult, Module: ModCtx, Doc: "Result of a file operation.", Attrs: []*Attr{
					Field("ok", typ.bool, "Succeeded."),
					Field("text", typ.str, "Content, empty when failed."),
					Field("error", typ.str, "Error, empty when ok."),
				}},
				{Name: TProbe, Module: ModCtx, Doc: "Result of a probe.", Attrs: []*Attr{
					Field("ok", typ.bool, "Reached."),
					Field("latency_ms", typ.num, "Round-trip."),
				}},
				{Name: TJobHandle, Module: ModCtx, Doc: "A started container."},
			},
		},
		{
			Name: ModTesting,
			Doc: "The module of *_test.star: the stand on fixture machines, refusals, failures and golden files " +
				"without a cloud.",
			Builtins: []*Builtin{
				{
					Name: "t.stand", Module: ModTesting, Result: Ref(TSt),
					Doc: "Evaluates stand(i, env) and binds roles to fixture machines.",
					Params: []Param{
						req("test", Ref(TTest), "The test."),
						opt("inputs", Dict(typ.str, Any()), "{}", "Input overrides over the defaults."),
						opt("provider", typ.str, "\"yandex\"", "Provider of the launch profile."),
						opt("machines", Dict(typ.str, Dict(typ.str, Any())), "{}",
							"The launch's machine of a role: {\"vcpu\": n, \"ram_gb\": g, \"platform\": p, \"disks\": {key: gb}}; "+
								"a role left out gets 4 vCPU and 16 GB."),
					},
				},
				{
					Name: "t.bind", Module: ModTesting, Result: Ref(TSt), Doc: "Binds roles to the given machines.",
					Params: []Param{
						req("test", Ref(TTest), "The test."),
						opt("inputs", Dict(typ.str, Any()), "{}", "Input overrides."),
						opt("provider", typ.str, "\"yandex\"", "The cloud provider the stand's env names."),
						KwParamsParam("roles", typ.str, typ.mach(), "Role key -> machine fixture."),
					},
				},
				{
					Name: "t.machine", Module: ModTesting, Result: typ.mach(), Doc: "A machine fixture.",
					Params: []Param{
						opt("name", typ.str, "\"\"", "Machine name; generated when empty."),
						opt("ip", typ.str, "\"\"", "Address; generated when empty."),
						opt("disk_gb", Dict(typ.str, typ.num), "{}", "Disk key -> size."),
						opt("hardware", Dict(typ.str, Any()), "{}", "Hardware fields: cpu, ram_gb, calib."),
					},
				},
				{
					Name: "t.refused", Module: ModTesting, Result: None(),
					Doc: "Asserts can_start(i, st) refuses with this reason.",
					Params: []Param{
						req("test", Ref(TTest), "The test."),
						req("st", Ref(TSt), "The bound stand."),
						req("refusal", Union(Ref(TRefusal), typ.str),
							"The expected refusal, or the key of the platform's own (a disk below its need)."),
					},
				},
				{
					Name: "t.run", Module: ModTesting, Result: List(Dict(typ.str, typ.str)),
					Doc: "Runs run(ctx, i, st) to the end and returns its windows as {step, name} in the order they opened; " +
						"a measure whose result is over a step no action opened is an error.",
					Params: []Param{
						req("test", Ref(TTest), "The test."),
						req("ctx", Ref(TCtx), "A fake ctx."),
						opt("machines", Dict(typ.str, Dict(typ.str, Any())), "{}",
							"The launch's machine of a role: {\"vcpu\": n, \"ram_gb\": g, \"platform\": p, \"disks\": {key: gb}}; "+
								"a role left out gets 4 vCPU and 16 GB."),
					},
				},
				{
					Name: "t.calls", Module: ModTesting, Result: List(Dict(typ.str, Any())),
					Doc: "The calls run made on a fake ctx, of one kind (container, start, command, sleep, save, record, " +
						"fail...), in order: each a dict of its arguments.",
					Params: []Param{
						req("ctx", Ref(TCtx), "A fake ctx t.run or t.failed ran on."),
						req("kind", typ.str, "The kind of call: the primitive's name after ctx."),
					},
				},
				{
					Name: "t.failed", Module: ModTesting, Result: None(),
					Doc: "Runs run(ctx, i, st) and asserts ctx.fail was called with this reason.",
					Params: []Param{
						req("test", Ref(TTest), "The test."),
						req("ctx", Ref(TCtx), "A fake ctx."),
						req("failure", Ref(TFailure), "The expected failure."),
					},
				},
				{
					Name: "t.golden", Module: ModTesting, Result: None(),
					Doc: "Compares the stand declaration with the golden; STROPPY_PACK_TEST_UPDATE=1 rewrites it.",
					Params: []Param{
						req("st", Ref(TSt), "The bound stand."),
						req("path", typ.str, "Golden file under the package."),
					},
				},
				{
					Name: "t.eq", Module: ModTesting, Result: None(), Doc: "Asserts equality.",
					Params: []Param{req("a", Any(), "Actual."), req("b", Any(), "Expected.")},
				},
				{
					Name: "t.fake_ctx", Module: ModTesting, Result: Ref(TCtx),
					Doc: "A recording ctx: every call is recorded, fail does not abort.",
					Params: []Param{
						opt("files", Dict(typ.str, typ.str), "{}", "path -> content read by ctx.file.read."),
						opt("inputs", Dict(typ.str, Any()), "{}", "Input overrides of the i the run gets."),
						opt("collector", typ.str, `""`, "What ctx.collector answers as the endpoint of every machine."),
					},
				},
			},
			Objects: []*ObjectType{{Name: TCtx, Module: ModTesting, Doc: "The action primitives of run."}},
		},
	}
}

// durT is the duration type; the table spells it through the types for
// the result column.
func durT(typ types) *Type { return typ.dur }

// logParams are the parameters of every ctx.log.* primitive.
func logParams(typ types) []Param {
	return []Param{
		req("msg", typ.str, "Message."),
		KwParamsParam("fields", typ.str, Any(), "Fields."),
	}
}

// Keyed are the kinds of objects that have a key in their own namespace
// (`key unique in its kind`).
func Keyed() []string {
	return []string{
		TTest, TStep, TMeasure, TAlert, TFile, TFailure, TRefusal, TRank, TPick, TInput, TRole, TService, TJob, TColumn, TVar,
	}
}

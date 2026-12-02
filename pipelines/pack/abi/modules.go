package abi

// The tables of every module. A builtin whose name has a dot (`input.int`,
// `ctx.wait.tcp`, `t.stand`) is an attribute of a record the module exports
// under the prefix: `load("@test", "input")` gives `input`, `input.int(...)`
// is the builtin.

var (
	anyT   = Any()
	strT   = Str()
	intT   = Int()
	numT   = Float()
	boolT  = Bool()
	durT   = Duration()
	strL   = List(Str())
	intL   = List(Int())
	callT  = Callable()
	higher = Enum("higher", "lower")
)

// Object type names.
const (
	TTest       = "test"
	TStep       = "step"
	TProgress   = "progress"
	TMeasure    = "measure"
	TAlert      = "alert"
	TFile       = "file"
	TFailure    = "failure"
	TRefusal    = "refusal"
	TRank       = "rank"
	TRule       = "rule"
	TLabel      = "label"
	TInput      = "input"
	TDuration   = "duration"
	TI          = "i"
	TEnv        = "env"
	TRole       = "role"
	TDisk       = "disk"
	TService    = "service"
	TJob        = "job"
	TLink       = "link"
	TSelector   = "selector"
	TRef        = "ref"
	THost       = "host"
	TMachine    = "machine"
	TDiskView   = "disk_view"
	THardware   = "hardware"
	TInstance   = "instance"
	TSt         = "st"
	TSource     = "source"
	TAggregate  = "aggregate"
	TPages      = "pages"
	TWidget     = "widget"
	TColumn     = "column"
	TVar        = "var"
	TResult     = "result"
	TFileResult = "file_result"
	TProbe      = "probe_result"
	TJobHandle  = "job_handle"
	TCtx        = "ctx"
	TManifest   = "manifest"
	TStruct     = "struct"
)

func req(name string, t *Type, doc string) Param { return NewParam(name, t, doc) }
func opt(name string, t *Type, def, doc string) Param {
	return OptParam(name, t, def, doc)
}

// fnT is a function type over the records it takes.
func fnT(params []*Type, result *Type) *Type { return Fn(params, result) }

func inputT() *Type  { return Ref(TInput) }
func stepT() *Type   { return Ref(TStep) }
func srcT() *Type    { return Ref(TSource) }
func machT() *Type   { return Ref(TMachine) }
func widgetT() *Type { return Ref(TWidget) }

var (
	pI     = Ref(TI)
	pEnv   = Ref(TEnv)
	pSt    = Ref(TSt)
	pCtx   = Ref(TCtx)
	pDecl  = List(Ref("decl"))
	pNoRes *Type
)

// fieldParams are the Grafana fieldConfig parameters every data widget takes.
func fieldParams() []Param {
	return []Param{
		opt("unit", strT, "None", "Unit code (Grafana or the package's own); overrides the source's unit."),
		opt("decimals", intT, "None", "Decimals shown after the decimal point."),
		opt("min", numT, "None", "Fixed minimum of the scale."),
		opt("max", numT, "None", "Fixed maximum of the scale."),
		opt("thresholds", List(List(Any())), "[]", "Thresholds: [[value, color], ...]."),
		opt("color", Any(), "None", "Color mode: \"value\", \"series\" or a fixed color."),
		opt("overrides", List(Dict(strT, Any())), "[]", "Field overrides as in Grafana fieldConfig.overrides."),
	}
}

func withField(params ...Param) []Param { return append(params, fieldParams()...) }

var modules = []*Module{
	{
		Name: ModPack,
		Doc:  "The package manifest: pack.star calls pack(...) once.",
		Builtins: []*Builtin{
			{
				Name: "pack", Module: ModPack,
				Params: []Param{
					req("name", strT, "Package address owner/name: stroppy/std, acme/redis-bench."),
					req("version", strT, "Semver X.Y.Z; work in progress is X.Y.Z-rc.N."),
					req("abi", intT, "Minimal core ABI the package needs; the core only adds, so older runs."),
					opt("deps", Dict(strT, strT), "{}", "Minimal versions of dependencies, owner/name@vN -> X.Y.Z (an rc only when named)."),
					req("exports", strL, "Files that may export a test(...); other files are loaded by path."),
					opt("locales", strT, "None", "Directory with en.json and ru.json; required when the package has texts."),
					opt("description", strT, "None", "Package description key or text for the registry."),
				},
				Result: Ref(TManifest),
				Doc:    "Declares the package; exactly one call per pack.star.",
			},
		},
		Objects: []*ObjectType{{Name: TManifest, Module: ModPack, Doc: "The manifest value."}},
	},
	{
		Name: ModTest,
		Doc:  "The test definition: inputs, steps, measures, alerts, files, failures, refusals, ranks and the entry point test(...).",
		Builtins: []*Builtin{
			{
				Name: "test", Module: ModTest,
				Params: []Param{
					req("key", strT, "Test key: the address owner/name@vN/<key>; texts tests.<key>."),
					req("inputs", List(inputT()), "The launch form; in code i.<key>."),
					req("stand", fnT([]*Type{pI, pEnv}, pDecl), "Declares machines, services and resources: stand(i, env) -> list."),
					OptFnParam("can_start", []*Type{pI, pSt}, pNoRes, "Refuses the launch on bound hardware: refuse(refusal, ...) inside."),
					opt("steps", List(stepT()), "[]", "Steps: progress, ETA, timeline and the windows of results."),
					opt("measures", List(Ref(TMeasure)), "[]", "What the test measures: live series and results."),
					opt("alerts", List(Ref(TAlert)), "[]", "Checks of series during the run."),
					opt("files", List(Ref(TFile)), "[]", "Files of the run (reports, configs)."),
					opt("failures", List(Ref(TFailure)), "[]", "Declared reasons of a test failure."),
					opt("refusals", List(Ref(TRefusal)), "[]", "Declared reasons of a refused launch."),
					req("run", fnT([]*Type{pCtx, pI, pSt}, pNoRes), "The body of the test: run(ctx, i, st); only actions."),
					opt("pages", Ref(TPages), "None", "What to show; every missing surface gets its default (see pages)."),
					opt("ranks", List(Ref(TRank)), "[]", "Ratings of the package over the results."),
					opt("rules", List(Ref(TRule)), "[]", "Form-wide CEL rules over the inputs."),
				},
				Result: Ref(TTest), Doc: "The only export the core reads; the key is unique in the package.",
			},
			{
				Name: "step", Module: ModTest,
				Params: []Param{
					req("key", strT, "Step key; texts steps.<key>."),
					opt("expected", Union(durT, fnT([]*Type{pI}, durT)), "None", "Planned duration or a function of the inputs: the estimate before the launch and the ETA."),
					opt("progress", Ref(TProgress), "None", "Share of the step and the tool's activities from metrics."),
				},
				Result: stepT(), Doc: "A step of the test; ctx.step(s) starts it and ends the previous one.",
			},
			{
				Name: "progress", Module: ModTest,
				Params: []Param{
					opt("ratio", srcT(), "None", "Metric that is the share of the step done, 0..1."),
					opt("activities", srcT(), "None", "Metric of the tool's activities (step, activity, worker, done, total)."),
				},
				Result: Ref(TProgress), Doc: "Progress of a step from Victoria, as native progress today.",
			},
			{
				Name: "measure", Module: ModTest,
				Params: []Param{
					req("key", strT, "Measure key; texts measures.<key>."),
					req("unit", strT, "Unit code (Grafana: reqps, ms, percent, s) or the package's own (tpmC)."),
					req("better", higher, "Whether a higher or a lower value is better."),
					opt("series", srcT(), "None", "Live series from the first point of the run."),
					opt("result", Ref(TAggregate), "None", "Result over a step window (avg/p95/last...); otherwise run records it."),
					opt("by", strL, "[]", "Labels of the series that split the result (tx, quantile)."),
				},
				Result: Ref(TMeasure), Doc: "A quantity: a live series during the run and one result after it.",
			},
			{
				Name: "alert", Module: ModTest,
				Params: []Param{
					req("key", strT, "Alert key; texts alerts.<key>."),
					req("measure", Ref(TMeasure), "The series watched."),
					opt("above", numT, "None", "Fires when the value stays above this for hold."),
					opt("below", numT, "None", "Fires when the value stays below this for hold."),
					opt("level", Enum("warn", "fail"), "\"warn\"", "warn marks the timeline; fail fails the test with this key."),
					opt("hold", durT, "minutes(1)", "How long the condition must hold before it fires."),
				},
				Result: Ref(TAlert), Doc: "A check of a series during the run; exactly one of above or below.",
			},
			{
				Name: "file", Module: ModTest,
				Params: []Param{
					req("key", strT, "File key; texts files.<key>."),
					opt("kind", Enum("json", "text", "archive"), "\"json\"", "json: a Starlark value; text: a string; archive: binary."),
					opt("schema", Any(), "None", "Expected structure (a JSON schema) checked at save."),
				},
				Result: Ref(TFile), Doc: "A file of the run; ctx.save(f, content) stores it.",
			},
			{
				Name: "failure", Module: ModTest,
				Params: []Param{req("key", strT, "Failure key; texts failures.<key>."), opt("params", strL, "[]", "Parameters the text's placeholders name.")},
				Result: Ref(TFailure), Doc: "A reason of a test failure: ctx.fail(failure, **params).",
			},
			{
				Name: "refusal", Module: ModTest,
				Params: []Param{
					req("key", strT, "Refusal key; texts refusals.<key>."),
					opt("field", inputT(), "None", "The input the refusal is shown at."),
					opt("params", strL, "[]", "Parameters the text's placeholders name."),
				},
				Result: Ref(TRefusal), Doc: "A reason of a refused launch: refuse(refusal, **params) in can_start.",
			},
			{
				Name: "rank", Module: ModTest,
				Params: []Param{
					req("key", strT, "Rank key; texts ranks.<key>."),
					req("measure", Ref(TMeasure), "The measure rated."),
					opt("aggregate", Enum("best", "median", "latest"), "\"best\"", "How runs of one inputs set are reduced."),
					opt("compare_by", List(Union(inputT(), Ref(TLabel))), "[]", "Inputs and labels that must match to compare."),
					opt("partition", List(Ref(TLabel)), "[]", "Labels that split the rating into tables (hw_class)."),
				},
				Result: Ref(TRank), Doc: "A rating of the package over the results.",
			},
			{
				Name: "refuse", Module: ModTest,
				Params: []Param{
					req("refusal", Ref(TRefusal), "A declared refusal."),
					KwParamsParam("params", strT, Any(), "The declared parameters."),
				},
				Result: None(), Doc: "Refuses the launch from can_start(i, st); the refusal is shown at its field.",
			},
			{
				Name: "rule", Module: ModTest,
				Params: []Param{req("cel", strT, "CEL over root: true is valid."), req("key", strT, "Text key rules.<key> shown when false.")},
				Result: Ref(TRule), Doc: "A form-wide rule of the launch form.",
			},
			{Name: "hw_class", Module: ModTest, Params: []Param{}, Result: Ref(TLabel), Doc: "Platform label: the effective class of the loaded roles."},
			{Name: "hw_fingerprint", Module: ModTest, Params: []Param{}, Result: Ref(TLabel), Doc: "Platform label: the hardware fingerprint of the loaded roles."},
			{Name: "origin", Module: ModTest, Params: []Param{}, Result: Ref(TLabel), Doc: "Platform label: provisioned or brought."},
			{Name: "provider", Module: ModTest, Params: []Param{}, Result: Ref(TLabel), Doc: "Platform label: the cloud provider."},
			{Name: "minutes", Module: ModTest, Params: []Param{req("n", numT, "Minutes.")}, Result: durT, Doc: "A duration in minutes; durations are a type, never strings."},
			{Name: "seconds", Module: ModTest, Params: []Param{req("n", numT, "Seconds.")}, Result: durT, Doc: "A duration in seconds."},
			{Name: "input.int", Module: ModTest, Params: []Param{
				req("key", strT, "Input key; in code i.<key>; texts inputs.<key>."),
				opt("min", intT, "None", "Lower bound."), opt("max", intT, "None", "Upper bound."),
				opt("default", intT, "None", "Default; required when there is none."),
				opt("unit", strT, "None", "Informative unit."), opt("when", strT, "None", "CEL over root; the field exists only when true."),
			}, Result: inputT(), Doc: "An integer input."},
			{Name: "input.float", Module: ModTest, Params: []Param{
				req("key", strT, "Input key."), opt("min", numT, "None", "Lower bound."), opt("max", numT, "None", "Upper bound."),
				opt("default", numT, "None", "Default; required when there is none."), opt("unit", strT, "None", "Informative unit."), opt("when", strT, "None", "CEL over root."),
			}, Result: inputT(), Doc: "A number input."},
			{Name: "input.bool", Module: ModTest, Params: []Param{
				req("key", strT, "Input key."), opt("default", boolT, "None", "Default; required when there is none."), opt("when", strT, "None", "CEL over root."),
			}, Result: inputT(), Doc: "A boolean input."},
			{Name: "input.string", Module: ModTest, Params: []Param{
				req("key", strT, "Input key."), opt("default", strT, "None", "Default; empty when there is none."),
				opt("min_len", intT, "None", "Minimal length."), opt("max_len", intT, "None", "Maximal length."),
				opt("pattern", strT, "None", "Regular expression the value must match."), opt("secret", boolT, "False", "Masked in forms and logs."),
				opt("when", strT, "None", "CEL over root."),
			}, Result: inputT(), Doc: "A string input."},
			{Name: "input.text", Module: ModTest, Params: []Param{req("key", strT, "Input key."), opt("default", strT, "\"\"", "Default; empty when there is none."), opt("when", strT, "None", "CEL over root.")}, Result: inputT(), Doc: "A multi-line string input."},
			{Name: "input.choice", Module: ModTest, Params: []Param{
				req("key", strT, "Input key."),
				req("options", Union(strL, Dict(strT, strT)), "Allowed values, or value -> label."),
				opt("default", strT, "None", "Default; the first option when there is none."), opt("when", strT, "None", "CEL over root."),
			}, Result: inputT(), Doc: "One of a fixed set of strings."},
			{Name: "input.duration", Module: ModTest, Params: []Param{
				req("key", strT, "Input key."), opt("min", durT, "None", "Lower bound."), opt("max", durT, "None", "Upper bound."),
				opt("default", durT, "None", "Default; required when there is none."), opt("when", strT, "None", "CEL over root."),
			}, Result: inputT(), Doc: "A duration input (a form field in the unit the user picks)."},
			{Name: "input.size", Module: ModTest, Params: []Param{
				req("key", strT, "Input key."), opt("default", strT, "\"m\"", "Nominal class: xs, s, m, l, xl, xxl, 3xl."), opt("when", strT, "None", "CEL over root."),
			}, Result: inputT(), Doc: "A machine class of the ladder (§10)."},
		},
		Objects: []*ObjectType{
			{Name: TTest, Module: ModTest, Doc: "The test definition.", Attrs: []*Attr{
				Field("key", strT, "Test key."), Field("inputs", List(inputT()), "Inputs."), Field("steps", List(stepT()), "Steps."),
				Field("measures", List(Ref(TMeasure)), "Measures."), Field("failures", List(Ref(TFailure)), "Failures."), Field("refusals", List(Ref(TRefusal)), "Refusals."),
				Field("files", List(Ref(TFile)), "Files."), Field("alerts", List(Ref(TAlert)), "Alerts."), Field("ranks", List(Ref(TRank)), "Ranks."),
				Field("run", callT, "The body."), Field("stand", callT, "The declaration."), Field("can_start", callT, "The refusals, or None."),
			}},
			{Name: TStep, Module: ModTest, Doc: "A step.", Attrs: []*Attr{Field("key", strT, "Step key."), Field("expected", Union(durT, callT, None()), "Planned duration or function.")}},
			{Name: TProgress, Module: ModTest, Doc: "Progress of a step."},
			{Name: TMeasure, Module: ModTest, Doc: "A quantity.", Attrs: []*Attr{
				Field("key", strT, "Measure key."), Field("unit", strT, "Unit."), Field("better", strT, "higher or lower."),
				Method("value", []Param{KwParamsParam("labels", strT, strT, "Label values when the measure has by.")}, srcT(), "The result: last value during the run, the result after."),
				Method("series", []Param{KwParamsParam("labels", strT, strT, "Label values when the measure has by.")}, srcT(), "The live series."),
			}},
			{Name: TAlert, Module: ModTest, Doc: "A series check."},
			{Name: TFile, Module: ModTest, Doc: "A run file.", Attrs: []*Attr{
				Field("key", strT, "File key."), Field("kind", strT, "json, text or archive."),
				Method("at", []Param{req("path", strT, "JSON path into the file, filters included: $.checks[*], $.tests[?(@.outcome != 'passed')].")}, srcT(), "A source reading the stored JSON."),
			}},
			{Name: TFailure, Module: ModTest, Doc: "A failure reason.", Attrs: []*Attr{Field("key", strT, "Failure key."), Field("params", strL, "Parameter names.")}},
			{Name: TRefusal, Module: ModTest, Doc: "A refusal reason.", Attrs: []*Attr{Field("key", strT, "Refusal key."), Field("params", strL, "Parameter names.")}},
			{Name: TRank, Module: ModTest, Doc: "A rating."},
			{Name: TRule, Module: ModTest, Doc: "A form rule."},
			{Name: TLabel, Module: ModTest, Doc: "A platform label."},
			{Name: TInput, Module: ModTest, Doc: "A field of the launch form.", Attrs: []*Attr{Field("key", strT, "Input key."), Field("kind", strT, "int, float, bool, string, text, choice, duration or size.")}},
			{Name: TDuration, Module: ModTest, Doc: "A duration: minutes(n), seconds(n); adds, subtracts, compares. Not a string."},
			{Name: TI, Module: ModTest, Doc: "The inputs record: a field per input key, i.warehouses."},
			{Name: TEnv, Module: ModTest, Doc: "The launch profile given to stand.", Attrs: []*Attr{
				Field("provider", strT, "Cloud provider: yandex."), Field("profile", strT, "Provider profile name."),
				Field("region", strT, "Region."), Field("disk_classes", Dict(strT, strT), "Disk class -> provider disk type."),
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
					req("key", strT, "Role key; in code st.<key>; texts roles.<key>."),
					opt("count", Union(intT, callT), "1", "Machines, or a function of the inputs."),
					opt("size", strT, "\"m\"", "Nominal class: xs, s, m, l, xl, xxl, 3xl."),
					opt("mem", Enum("highcpu", "standard", "highmem"), "\"standard\"", "Memory profile: 2, 4 or 8 GB per vCPU."),
					opt("disks", List(Ref(TDisk)), "[]", "Disks of each machine."),
					opt("generator", boolT, "False", "True: a load generator; left out of the fingerprint. (`load` is a Starlark keyword.)"),
					opt("labels", Dict(strT, strT), "{}", "Free labels of the role (tier)."),
				},
				Result: Ref(TRole), Doc: "A group of machines of one class.",
			},
			{
				Name: "disk", Module: ModStand,
				Params: []Param{
					req("key", strT, "Disk key; on a machine m.disk(key)."),
					req("gb", numT, "Size in GB, or a function of the inputs."),
					opt("cls", strT, "None", "Provider disk class; the profile's default when None."),
					opt("mount", strT, "None", "Mount point on the machine."),
				},
				Result: Ref(TDisk), Doc: "A disk of a role's machines.",
			},
			{
				Name: "service", Module: ModStand,
				Params: []Param{
					req("key", strT, "Service key; in code st.<key>; texts services.<key>."),
					req("on", Union(Ref(TRole), Ref(TSelector)), "Where it runs: a role (all machines) or role.first()/role.rest()."),
					req("image", strT, "Container image."),
					opt("ports", intL, "[]", "Published ports."),
					opt("cmd", Union(strL, fnT([]*Type{machT()}, strL)), "[]", "Command, or a function of the machine."),
					opt("args", strL, "[]", "Arguments appended to the command."),
					opt("env", Union(Dict(strT, strT), fnT([]*Type{machT()}, Dict(strT, strT))), "{}", "Environment, or a function of the machine."),
					opt("files", Union(Dict(strT, strT), fnT([]*Type{machT()}, Dict(strT, strT))), "{}", "Files path -> content, or a function of the machine."),
					opt("ready", Union(strL, callT), "None", "Readiness argv (waited for in deploy) or a function of the machine."),
					opt("logs", strT, "None", "Log format: json, logfmt, regex."),
					opt("scrape", strT, "None", "Scrape path with port: :9187/metrics."),
					opt("after", List(Union(Ref(TService), Ref(TJob))), "[]", "Started after these."),
				},
				Result: Ref(TService), Doc: "A long-running container; the deploy waits for ready.",
			},
			{
				Name: "job", Module: ModStand,
				Params: []Param{
					req("key", strT, "Job key; texts jobs.<key>."), req("on", Union(Ref(TRole), Ref(TSelector)), "Where it runs."),
					req("image", strT, "Container image."), req("cmd", Union(strL, fnT([]*Type{machT()}, strL)), "Command, or a function of the machine."),
					opt("args", strL, "[]", "Arguments."), opt("env", Union(Dict(strT, strT), fnT([]*Type{machT()}, Dict(strT, strT))), "{}", "Environment."),
					opt("files", Union(Dict(strT, strT), fnT([]*Type{machT()}, Dict(strT, strT))), "{}", "Files."),
					opt("after", List(Union(Ref(TService), Ref(TJob))), "[]", "Run after these."),
				},
				Result: Ref(TJob), Doc: "A one-shot task; order comes only from after and references.",
			},
			{
				Name: "host.sysctl", Module: ModStand,
				Params: []Param{req("values", Dict(strT, Union(intT, strT)), "Kernel parameters."), opt("on", Union(Ref(TRole), Ref(TSelector)), "None", "Machines; all when None.")},
				Result: Ref(THost), Doc: "Kernel parameters, reverted after the run.",
			},
			{Name: "host.sysfs", Module: ModStand, Params: []Param{req("path", strT, "sysfs path."), req("value", strT, "Value."), opt("on", Union(Ref(TRole), Ref(TSelector)), "None", "Machines; all when None.")}, Result: Ref(THost), Doc: "A sysfs setting, reverted after the run."},
			{Name: "host.dir", Module: ModStand, Params: []Param{req("path", strT, "Directory."), opt("mode", strT, "\"0755\"", "Octal mode."), opt("owner", strT, "\"root:root\"", "owner:group."), opt("on", Union(Ref(TRole), Ref(TSelector)), "None", "Machines; all when None.")}, Result: Ref(THost), Doc: "A directory."},
			{Name: "host.unit", Module: ModStand, Params: []Param{req("name", strT, "Systemd unit name."), req("content", strT, "Unit file."), opt("enable", boolT, "True", "Start and enable."), opt("on", Union(Ref(TRole), Ref(TSelector)), "None", "Machines; all when None.")}, Result: Ref(THost), Doc: "A systemd unit."},
			{Name: "host.mount", Module: ModStand, Params: []Param{req("path", strT, "Mount point."), req("source", strT, "Device or remote."), req("fstype", strT, "Filesystem type."), opt("opts", strL, "[]", "Mount options."), opt("on", Union(Ref(TRole), Ref(TSelector)), "None", "Machines; all when None.")}, Result: Ref(THost), Doc: "A mount, unmounted after the run."},
			{
				Name: "link", Module: ModStand,
				Params: []Param{req("from", Union(Ref(TRole), Ref(TService), Ref(TJob), Ref(TSelector)), "Who connects."), req("to", Union(Ref(TRole), Ref(TService), Ref(TRef)), "To whom.")},
				Result: Ref(TLink), Doc: "`from` reaches `to`: checked by netcheck and shown in the topology.",
			},
		},
		Objects: []*ObjectType{
			{Name: TRole, Module: ModStand, Doc: "A group of machines.", Attrs: []*Attr{
				Field("key", strT, "Role key."), Field("count", intT, "Machines."), Field("size", strT, "Nominal class."), Field("mem", strT, "Memory profile."), Field("generator", boolT, "Load generator."),
				Method("first", nil, Ref(TSelector), "The first machine."), Method("rest", nil, Ref(TSelector), "All but the first."), Method("all", nil, List(Ref(TSelector)), "Every machine."),
			}},
			{Name: TDisk, Module: ModStand, Doc: "A disk."},
			{Name: TService, Module: ModStand, Doc: "A service.", Attrs: []*Attr{
				Field("key", strT, "Service key."), Field("image", strT, "Image."), Field("ports", intL, "Ports."),
				Method("on", []Param{req("sel", Ref(TSelector), "Machine selector.")}, Ref(TRef), "A lazy reference to the instance on that machine (ip, port)."),
			}},
			{Name: TJob, Module: ModStand, Doc: "A job."},
			{Name: TLink, Module: ModStand, Doc: "A connection."},
			{Name: TSelector, Module: ModStand, Doc: "A selection of a role's machines.", Attrs: []*Attr{Field("role", strT, "Role key."), Field("all", boolT, "Every machine."), Field("index", Union(intT, None()), "The fixed index, or None.")}},
			{Name: TRef, Module: ModStand, Doc: "A lazy typed value resolved at deploy: ip, endpoint, secret stay references until the container env.", Attrs: []*Attr{
				Field("ip", strT, "Machine address."), Field("endpoint", strT, "Service endpoint."), Field("secret", strT, "A secret: a reference until the env."),
				Method("port", []Param{req("n", intT, "Port number.")}, intT, "The published port."),
			}},
			{Name: THost, Module: ModStand, Doc: "A host setting with a revert."},
			{Name: TMachine, Module: ModStand, Doc: "A bound machine (in st and in can_start/run).", Attrs: []*Attr{
				Field("name", strT, "Machine name."), Field("ip", strT, "Internal address."), Field("public_ip", strT, "Public address, empty when none."),
				Field("role", strT, "Role key."), Field("hardware", Ref(THardware), "CPU, RAM, disks, calibration."),
				Method("disk", []Param{req("key", strT, "Disk key.")}, Ref(TDiskView), "A disk of the machine."),
			}},
			{Name: TDiskView, Module: ModStand, Doc: "A disk of a machine.", Attrs: []*Attr{Field("gb", numT, "Size."), Field("cls", strT, "Class."), Field("mount", strT, "Mount point.")}},
			{Name: THardware, Module: ModStand, Doc: "What a machine is.", Attrs: []*Attr{Field("cpu", intT, "vCPU."), Field("ram_gb", numT, "RAM."), Field("disks", List(Ref(TDiskView)), "Disks."), Field("calib", Dict(strT, numT), "Calibration: cpu_st, cpu_mt, mem_gbps, disk_iops, disk_mbps, steal, net_gbps.")}},
			{Name: TInstance, Module: ModStand, Doc: "A service instance on a machine.", Attrs: []*Attr{Field("ip", strT, "Machine address."), Field("machine", Ref(TMachine), "The machine."), Method("port", []Param{req("n", intT, "Port.")}, intT, "Published port.")}},
			{Name: TSt, Module: ModStand, Doc: "The stand after binding: a field per declared key (st.db, st.postgres), plus env, machines, links.", Attrs: []*Attr{
				Field("env", Ref(TEnv), "The launch profile."), Field("machines", List(machT()), "Every machine."), Field("links", List(Ref(TLink)), "The declared links."),
			}},
		},
	},
	{
		Name: ModSource,
		Doc:  "Data sources of measures and pages: MetricsQL, CEL, LogsQL and the result aggregates.",
		Builtins: []*Builtin{
			{Name: "metric", Module: ModSource, Params: []Param{req("query", strT, "MetricsQL.")}, Result: srcT(), Doc: "A series from Victoria within the run."},
			{Name: "cel", Module: ModSource, Params: []Param{req("expr", strT, "CEL over the inputs, status and run.*.")}, Result: srcT(), Doc: "A boolean or value expression."},
			{Name: "log_counts", Module: ModSource, Params: []Param{req("query", strT, "LogsQL filter."), opt("by", strL, "[]", "Fields to group by.")}, Result: srcT(), Doc: "Counts of log records from VictoriaLogs."},
			{Name: "avg", Module: ModSource, Params: []Param{req("over", stepT(), "The step whose window is averaged.")}, Result: Ref(TAggregate), Doc: "Mean over the step window."},
			{Name: "max", Module: ModSource, Params: []Param{req("over", stepT(), "The step.")}, Result: Ref(TAggregate), Doc: "Maximum over the step window."},
			{Name: "min", Module: ModSource, Params: []Param{req("over", stepT(), "The step.")}, Result: Ref(TAggregate), Doc: "Minimum over the step window."},
			{Name: "p50", Module: ModSource, Params: []Param{req("over", stepT(), "The step.")}, Result: Ref(TAggregate), Doc: "Median over the step window."},
			{Name: "p95", Module: ModSource, Params: []Param{req("over", stepT(), "The step.")}, Result: Ref(TAggregate), Doc: "95th percentile over the step window."},
			{Name: "p99", Module: ModSource, Params: []Param{req("over", stepT(), "The step.")}, Result: Ref(TAggregate), Doc: "99th percentile over the step window."},
			{Name: "last", Module: ModSource, Params: []Param{req("over", stepT(), "The step.")}, Result: Ref(TAggregate), Doc: "Last value in the step window."},
		},
		Objects: []*ObjectType{
			{Name: TSource, Module: ModSource, Doc: "A data source.", Attrs: []*Attr{Field("kind", strT, "metric, cel, log_counts, measure.value, measure.series, file.")}},
			{Name: TAggregate, Module: ModSource, Doc: "An aggregate over a step.", Attrs: []*Attr{Field("fn", strT, "avg, max, min, p50, p95, p99, last."), Field("over", stepT(), "The step.")}},
		},
	},
	{
		Name: ModUI,
		Doc:  "Pages and widgets: what the test shows on every surface.",
		Builtins: []*Builtin{
			{
				Name: "pages", Module: ModUI,
				Params: []Param{
					opt("row", Union(Dict(Ref(TColumn), Ref(TWidget)), widgetT()), "None", "Cells of run tables: column -> widget, or one widget. Default: the first two measures, value and sparkline."),
					opt("results", widgetT(), "None", "Results tab. Default: all measures, results and series."),
					opt("overview", widgetT(), "None", "Block on the overview. Default: empty."),
					opt("sidebar", Union(List(inputT()), widgetT()), "None", "Run sidebar. Default: all inputs; a list of inputs shows those alone."),
					opt("report", widgetT(), "None", "Public report. Default: results."),
					opt("card", widgetT(), "None", "Library card. Default: default inputs and description."),
					opt("tile", widgetT(), "None", "Dashboard tile. Default: the first measure."),
					opt("compare", widgetT(), "None", "Special comparison. Default: auto comparison of results."),
				},
				Result: Ref(TPages), Doc: "The surfaces of the test; every missed field gets its default.",
			},
			{Name: "column", Module: ModUI, Params: []Param{req("key", strT, "Column key; texts columns.<key>.")}, Result: Ref(TColumn), Doc: "A column of the run table the package adds."},
			{Name: "fmt", Module: ModUI, Params: []Param{req("key", strT, "Text key texts.<key>."), KwParamsParam("params", strT, Any(), "Placeholder values.")}, Result: widgetT(), Doc: "A text with placeholders: fmt(\"subject\", version = version)."},
			{Name: "var", Module: ModUI, Params: []Param{req("key", strT, "Variable key; texts vars.<key>."), opt("label", strT, "None", "Label to pick values of; the key when None.")}, Result: Ref(TVar), Doc: "A selector over a label's values, kept in the URL."},
			{Name: "section", Module: ModUI, Params: []Param{req("key", strT, "Section key; texts sections.<key>."), VariadicParam("children", widgetT(), "Widgets inside.")}, Result: widgetT(), Doc: "A titled block."},
			{Name: "grid", Module: ModUI, Params: []Param{VariadicParam("children", widgetT(), "Widgets."), opt("cols", intT, "None", "Columns.")}, Result: widgetT(), Doc: "A grid of widgets."},
			{Name: "tabs", Module: ModUI, Params: []Param{VariadicParam("tabs", Tuple(strT, widgetT()), "Pairs (key, widget).")}, Result: widgetT(), Doc: "Tabs of widgets."},
			{Name: "stat", Module: ModUI, Params: withField(req("source", srcT(), "The value."), opt("label", strT, "None", "Label; the measure key when None.")), Result: widgetT(), Doc: "One big value with its delta."},
			{Name: "kv", Module: ModUI, Params: []Param{req("fields", Dict(strT, srcT()), "Label key -> source.")}, Result: widgetT(), Doc: "Key-value list."},
			{Name: "checks", Module: ModUI, Params: []Param{req("source", srcT(), "Rows to check."), opt("ok", srcT(), "None", "CEL over a row: status == 'passed'."), opt("label", strT, "None", "Row field naming the check.")}, Result: widgetT(), Doc: "Ok/fail list."},
			{Name: "text", Module: ModUI, Params: []Param{req("key", strT, "Text key texts.<key>.")}, Result: widgetT(), Doc: "A translated paragraph."},
			{Name: "code", Module: ModUI, Params: []Param{req("content", Union(srcT(), strT), "Source or literal.")}, Result: widgetT(), Doc: "Monospace block."},
			{Name: "chart", Module: ModUI, Params: []Param{VariadicParam("sources", srcT(), "Series.")}, Result: widgetT(), Doc: "Time series."},
			{Name: "sparkline", Module: ModUI, Params: []Param{req("source", srcT(), "Series.")}, Result: widgetT(), Doc: "A small line."},
			{Name: "table", Module: ModUI, Params: []Param{req("source", srcT(), "Rows."), opt("sort", strT, "None", "Column to sort by."), opt("columns", List(strT), "[]", "Columns to show; the row's fields when empty.")}, Result: widgetT(), Doc: "A table."},
			{Name: "bargauge", Module: ModUI, Params: withField(req("source", srcT(), "Values.")), Result: widgetT(), Doc: "Bars."},
			{Name: "bar", Module: ModUI, Params: []Param{req("source", srcT(), "Values.")}, Result: widgetT(), Doc: "Bar chart."},
			{Name: "histogram", Module: ModUI, Params: []Param{req("source", srcT(), "Buckets.")}, Result: widgetT(), Doc: "Histogram."},
			{Name: "percentiles", Module: ModUI, Params: []Param{req("source", srcT(), "Series by quantile.")}, Result: widgetT(), Doc: "Percentile bands."},
			{Name: "heatmap", Module: ModUI, Params: []Param{req("source", srcT(), "Buckets over time.")}, Result: widgetT(), Doc: "Heatmap."},
			{Name: "state_timeline", Module: ModUI, Params: []Param{req("source", srcT(), "State series.")}, Result: widgetT(), Doc: "State timeline."},
			{Name: "steps", Module: ModUI, Params: []Param{}, Result: widgetT(), Doc: "The steps timeline."},
			{Name: "logs", Module: ModUI, Params: []Param{opt("query", strT, "None", "LogsQL filter.")}, Result: widgetT(), Doc: "A link into the logs tab."},
			{Name: "file_link", Module: ModUI, Params: []Param{req("file", Ref(TFile), "The run file.")}, Result: widgetT(), Doc: "A link to the file (named file_link: @test already exports file)."},
			{Name: "vega", Module: ModUI, Params: []Param{req("spec", Union(Dict(strT, Any()), strT), "Vega-Lite specification."), VariadicParam("sources", srcT(), "Data frames by name.")}, Result: widgetT(), Doc: "A free Vega-Lite chart over the same data."},
		},
		Objects: []*ObjectType{
			{Name: TPages, Module: ModUI, Doc: "The surfaces.", Attrs: []*Attr{
				Field("row", widgetT(), "Run table cells."), Field("results", widgetT(), "Results tab."), Field("overview", widgetT(), "Overview block."), Field("sidebar", widgetT(), "Run sidebar."),
				Field("report", widgetT(), "Public report."), Field("card", widgetT(), "Library card."), Field("tile", widgetT(), "Dashboard tile."), Field("compare", widgetT(), "Special comparison."),
			}},
			{Name: TWidget, Module: ModUI, Doc: "A widget.", Attrs: []*Attr{Field("kind", strT, "stat, chart, ..."), Field("key", strT, "Key of titled widgets.")}},
			{Name: TColumn, Module: ModUI, Doc: "A column.", Attrs: []*Attr{Field("key", strT, "Column key.")}},
			{Name: TVar, Module: ModUI, Doc: "A variable.", Attrs: []*Attr{Field("key", strT, "Variable key.")}},
		},
	},
	{
		Name: ModCtx,
		Doc:  "The primitives of run(ctx, i, st): every call is one action and returns its result; there are no exceptions.",
		Builtins: []*Builtin{
			{Name: "ctx.step", Module: ModCtx, Params: []Param{req("s", stepT(), "The step that starts.")}, Result: None(), Doc: "Starts a step and ends the previous one."},
			{Name: "ctx.container", Module: ModCtx, Params: []Param{
				req("m", machT(), "Machine."), req("image", strT, "Image."), opt("args", strL, "[]", "Arguments."), opt("env", Dict(strT, strT), "{}", "Environment."),
				opt("files", Dict(strT, strT), "{}", "Files written into the container before it starts: path -> content."),
				opt("out", strT, "None", "Container directory mounted into the run directory on the host; the result's out is the host path."),
			}, Result: Ref(TResult), Doc: "Runs a container to the end; exit_code is always set, so a non-zero code is data, not an exception."},
			{Name: "ctx.start", Module: ModCtx, Params: []Param{req("m", machT(), "Machine."), req("image", strT, "Image."), opt("args", strL, "[]", "Arguments."), opt("env", Dict(strT, strT), "{}", "Environment."), opt("files", Dict(strT, strT), "{}", "Files written into the container."), opt("out", strT, "None", "Output directory.")}, Result: Ref(TJobHandle), Doc: "Starts a container in the background; wait.done(job) collects it."},
			{Name: "ctx.command", Module: ModCtx, Params: []Param{req("m", machT(), "Machine."), req("argv", strL, "Command line.")}, Result: Ref(TResult), Doc: "Runs a command on the host; marks the stand dirty."},
			{Name: "ctx.file.read", Module: ModCtx, Params: []Param{req("m", machT(), "Machine."), req("path", strT, "Path.")}, Result: Ref(TFileResult), Doc: "Reads a file: ok, text, error."},
			{Name: "ctx.files.write", Module: ModCtx, Params: []Param{req("m", machT(), "Machine."), req("files", Dict(strT, strT), "path -> content.")}, Result: Ref(TFileResult), Doc: "Writes files: ok, error."},
			{Name: "ctx.wait.tcp", Module: ModCtx, Params: []Param{req("from", machT(), "From."), req("to", machT(), "To."), req("port", intT, "Port."), opt("timeout", durT, "minutes(1)", "How long to try.")}, Result: Ref(TResult), Doc: "Waits for a TCP port."},
			{Name: "ctx.wait.ready", Module: ModCtx, Params: []Param{req("service", strT, "Service key.")}, Result: Ref(TResult), Doc: "Waits for a service's readiness."},
			{Name: "ctx.wait.until", Module: ModCtx, Params: []Param{req("condition", srcT(), "Metric or CEL."), opt("timeout", durT, "minutes(10)", "How long to wait.")}, Result: Ref(TResult), Doc: "Waits until the condition is true."},
			{Name: "ctx.wait.done", Module: ModCtx, Params: []Param{req("job", Ref(TJobHandle), "A started container.")}, Result: Ref(TResult), Doc: "Waits for a started container."},
			{Name: "ctx.net.probe", Module: ModCtx, Params: []Param{req("from", machT(), "From."), req("to", machT(), "To.")}, Result: Ref(TProbe), Doc: "Probes the network path: ok, latency_ms."},
			{Name: "ctx.sleep", Module: ModCtx, Params: []Param{req("d", durT, "How long.")}, Result: None(), Doc: "A workflow timer."},
			{Name: "ctx.parallel", Module: ModCtx, Params: []Param{req("fns", List(fnT(nil, pNoRes)), "Functions run concurrently.")}, Result: List(Any()), Doc: "Runs functions concurrently and returns their results."},
			{Name: "ctx.record", Module: ModCtx, Params: []Param{req("values", Dict(Ref(TMeasure), numT), "measure -> value; one call is one milestone."), KwParamsParam("labels", strT, strT, "Labels of the values.")}, Result: None(), Doc: "Records results of measures."},
			{Name: "ctx.save", Module: ModCtx, Params: []Param{req("file", Ref(TFile), "The declared file."), req("content", Any(), "A Starlark value for json, a string for text.")}, Result: None(), Doc: "Stores a run file."},
			{Name: "ctx.fail", Module: ModCtx, Params: []Param{req("failure", Ref(TFailure), "Declared failure."), opt("cause", Any(), "None", "A container result: the failure is a tool failure."), KwParamsParam("params", strT, Any(), "The declared parameters.")}, Result: None(), Doc: "Fails the run."},
			{Name: "ctx.log.debug", Module: ModCtx, Params: []Param{req("msg", strT, "Message."), KwParamsParam("fields", strT, Any(), "Fields.")}, Result: None(), Doc: "Logs at debug."},
			{Name: "ctx.log.info", Module: ModCtx, Params: []Param{req("msg", strT, "Message."), KwParamsParam("fields", strT, Any(), "Fields.")}, Result: None(), Doc: "Logs at info."},
			{Name: "ctx.log.warn", Module: ModCtx, Params: []Param{req("msg", strT, "Message."), KwParamsParam("fields", strT, Any(), "Fields.")}, Result: None(), Doc: "Logs at warn."},
			{Name: "ctx.log.error", Module: ModCtx, Params: []Param{req("msg", strT, "Message."), KwParamsParam("fields", strT, Any(), "Fields.")}, Result: None(), Doc: "Logs at error."},
			{Name: "ctx.snapshot", Module: ModCtx, Params: []Param{req("m", machT(), "Machine.")}, Result: None(), Doc: "Takes machine snapshots."},
			{Name: "ctx.pause", Module: ModCtx, Params: []Param{opt("reason", strT, "\"\"", "Why.")}, Result: None(), Doc: "Opens a shell and waits; pre-releases only."},
		},
		Objects: []*ObjectType{
			{Name: TResult, Module: ModCtx, Doc: "Result of a container or command.", Attrs: []*Attr{Field("ok", boolT, "Exit code 0."), Field("exit_code", intT, "Exit code."), Field("stderr_tail", strT, "Last lines of stderr."), Field("out", strT, "Host path of the output directory.")}},
			{Name: TFileResult, Module: ModCtx, Doc: "Result of a file operation.", Attrs: []*Attr{Field("ok", boolT, "Succeeded."), Field("text", strT, "Content, empty when failed."), Field("error", strT, "Error, empty when ok.")}},
			{Name: TProbe, Module: ModCtx, Doc: "Result of a probe.", Attrs: []*Attr{Field("ok", boolT, "Reached."), Field("latency_ms", numT, "Round-trip.")}},
			{Name: TJobHandle, Module: ModCtx, Doc: "A started container."},
		},
	},
	{
		Name: ModTesting,
		Doc:  "The module of *_test.star: the stand on fixture machines, refusals, failures and golden files, without a cloud.",
		Builtins: []*Builtin{
			{Name: "t.stand", Module: ModTesting, Params: []Param{
				req("test", Ref(TTest), "The test."), opt("inputs", Dict(strT, Any()), "{}", "Input overrides over the defaults."), opt("provider", strT, "\"yandex\"", "Provider of the launch profile."),
			}, Result: Ref(TSt), Doc: "Evaluates stand(i, env) and binds roles to fixture machines."},
			{Name: "t.bind", Module: ModTesting, Params: []Param{
				req("test", Ref(TTest), "The test."), opt("inputs", Dict(strT, Any()), "{}", "Input overrides."), KwParamsParam("roles", strT, machT(), "Role key -> machine fixture."),
			}, Result: Ref(TSt), Doc: "Binds roles to the given machines."},
			{Name: "t.machine", Module: ModTesting, Params: []Param{
				opt("name", strT, "\"\"", "Machine name; generated when empty."), opt("ip", strT, "\"\"", "Address; generated when empty."),
				opt("disk_gb", Dict(strT, numT), "{}", "Disk key -> size."), opt("hardware", Dict(strT, Any()), "{}", "Hardware fields: cpu, ram_gb, calib."),
			}, Result: machT(), Doc: "A machine fixture."},
			{Name: "t.refused", Module: ModTesting, Params: []Param{req("test", Ref(TTest), "The test."), req("st", Ref(TSt), "The bound stand."), req("refusal", Ref(TRefusal), "The expected refusal.")}, Result: None(), Doc: "Asserts can_start(i, st) refuses with this reason."},
			{Name: "t.failed", Module: ModTesting, Params: []Param{req("test", Ref(TTest), "The test."), req("ctx", Ref(TCtx), "A fake ctx."), req("failure", Ref(TFailure), "The expected failure.")}, Result: None(), Doc: "Runs run(ctx, i, st) and asserts ctx.fail was called with this reason."},
			{Name: "t.golden", Module: ModTesting, Params: []Param{req("st", Ref(TSt), "The bound stand."), req("path", strT, "Golden file under the package.")}, Result: None(), Doc: "Compares the stand declaration with the golden; STROPPY_PACK_TEST_UPDATE=1 rewrites it."},
			{Name: "t.eq", Module: ModTesting, Params: []Param{req("a", Any(), "Actual."), req("b", Any(), "Expected.")}, Result: None(), Doc: "Asserts equality."},
			{Name: "t.fake_ctx", Module: ModTesting, Params: []Param{
				opt("files", Dict(strT, strT), "{}", "path -> content read by ctx.file.read."),
				opt("inputs", Dict(strT, Any()), "{}", "Input overrides of the i the run gets."),
			}, Result: Ref(TCtx), Doc: "A recording ctx: every call is recorded, fail does not abort."},
		},
		Objects: []*ObjectType{{Name: TCtx, Module: ModTesting, Doc: "The action primitives of run."}},
	},
}

// Keyed are the kinds of objects that have a key in their own namespace
// (`key unique in its kind`).
var Keyed = []string{TTest, TStep, TMeasure, TAlert, TFile, TFailure, TRefusal, TRank, TInput, TRole, TService, TJob, TColumn, TVar}

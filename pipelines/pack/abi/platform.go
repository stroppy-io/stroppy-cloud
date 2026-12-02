package abi

// ModPlatform is the module of the locked lines: the named calls the
// interpreter runs around a test's own code (design §7.1, §11.1). They are
// not bound — no package calls them — the editor shows them in place, and
// the documentation lives here, with every other builtin's.
const ModPlatform = "@platform"

// platformModule documents the locked lines in the order the interpreter
// runs them: calibrate, deploy and netcheck before `run`'s own code,
// collect and teardown after it.
func platformModule(typ types) *Module {
	return &Module{
		Name: ModPlatform,
		Doc: "The locked lines of a run: named calls the interpreter executes around the " +
			"package's own code. Not callable from a package; shown in place by the editor.",
		Builtins: []*Builtin{
			{
				Name: "platform.calibrate", Module: ModPlatform, Result: None(),
				Params: []Param{req("machines", List(typ.mach()), "The stand's machines.")},
				Doc: "Calibrates the machines in parallel with the image pull: CPU, disk and " +
					"network baselines the results are measured against.",
			},
			{
				Name: "platform.deploy", Module: ModPlatform, Result: None(),
				Params: []Param{req("st", typ.st, "The stand.")},
				Doc: "Deploys the stand: host.*, services and jobs in the order of their " +
					"`after`, and waits for every readiness check.",
			},
			{
				Name: "platform.netcheck", Module: ModPlatform, Result: None(),
				Params: []Param{req("links", List(Ref(TLink)), "The stand's links.")},
				Doc: "Checks every link of the stand (from reaches to); the topology and the " +
					"check's result are part of the run.",
			},
			{
				Name: "platform.collect", Module: ModPlatform, Result: None(),
				Params: []Param{
					req("measures", List(Ref(TMeasure)), "The test's measures."),
					req("alerts", List(Ref(TAlert)), "The test's alerts."),
				},
				Doc: "Collects the series of the measures over the steps' windows and checks " +
					"the alerts against them; the results of the run.",
			},
			{
				Name: "platform.teardown", Module: ModPlatform, Result: None(),
				Params: []Param{req("st", typ.st, "The stand.")},
				Doc: "Tears down what the run created and reverts the records on the stand's " +
					"machines; machine snapshots are taken first when the run failed.",
			},
		},
	}
}

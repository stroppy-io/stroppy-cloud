package compile_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/dbkind"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/topology"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/schemas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	packctx "github.com/stroppy-io/stroppy-cloud/pipelines/pack/ctx"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/stroppycfg"
)

// The plain noop of the old catalog (catalog.Noop: no database, stroppy's own
// generator) against stroppy/noop@v0. The old compiler handed stroppy a
// config file; the package hands it the released CLI. What must agree: the
// script, the driver and its URL, the schedule (executor, duration, VUs),
// the workload parameters the package declares and the validation steps the
// noop driver skips. The stand is one runner and nothing else.
const noopAddress = "stroppy/noop@v0"

// noopCase is one launch: the library segment the old compiler compiled and
// the package inputs that name the same thing.
type noopCase struct {
	name    string
	key     string
	segment string
	inputs  map[string]any
}

func noopCases() []noopCase {
	shared := func(vus int, duration time.Duration, extra map[string]any) map[string]any {
		inputs := map[string]any{"runner_size": "s", "vus": vus, "duration": duration}
		for key, value := range extra {
			inputs[key] = value
		}
		if _, ok := inputs["warmup"]; !ok {
			inputs["warmup"] = time.Duration(0)
		}
		return inputs
	}
	return []noopCase{
		{
			"tpcc", "tpcc", `{"name":"main","workload":{"script":"tpcc/tx","scale_factor":1},"run":{"vus":8,"duration":"1m"}}`,
			shared(8, time.Minute, map[string]any{"warehouses": 1}),
		},
		{
			"tpcb", "tpcb", `{"name":"main","workload":{"script":"tpcb/tx","scale_factor":1},"run":{"vus":4,"duration":"30s"}}`,
			shared(4, 30*time.Second, map[string]any{"scale_factor": 1}),
		},
		{
			"tpch", "tpch", `{"name":"main","workload":{"script":"tpch/tx","scale_factor":1},"run":{"vus":4,"duration":"1m"}}`,
			shared(4, time.Minute, map[string]any{"scale_factor": 1.0}),
		},
		{
			"simple", "simple", `{"name":"main","workload":{"script":"simple"},"run":{"vus":2,"duration":"1m"}}`,
			shared(2, time.Minute, nil),
		},
		{
			"baseline", "baseline", `{"name":"main","workload":{"script":"baseline"},"run":{"vus":2,"duration":"1m"}}`,
			shared(2, time.Minute, map[string]any{"rows": 250000, "load_workers": 20}),
		},
		{
			"tpcc-warmup", "tpcc", `{"name":"main","warmup":"30s","workload":{"script":"tpcc/tx","scale_factor":1},"run":{"vus":8,"duration":"1m"}}`,
			shared(8, time.Minute, map[string]any{"warehouses": 1, "warmup": 30 * time.Second}),
		},
		{
			"execute-sql-section", "execute_sql", `{"name":"main","workload":{"script":"execute_sql","sql_body":"--= smoke\nSELECT 1;"},"run":{"vus":2,"duration":"2m"}}`,
			shared(2, 2*time.Minute, map[string]any{"sql_body": "--= smoke\nSELECT 1;"}),
		},
		{
			"execute-sql-inline", "execute_sql", `{"name":"main","workload":{"script":"execute_sql","sql_body":"SELECT 1"},"run":{"vus":1,"duration":"20s"}}`,
			shared(1, 20*time.Second, map[string]any{"sql_body": "SELECT 1"}),
		},
		{
			"tpcc-procs", "tpcc_procs", `{"name":"main","workload":{"script":"tpcc/procs","scale_factor":1},"run":{"vus":8,"duration":"1m"}}`,
			shared(8, time.Minute, map[string]any{"warehouses": 1}),
		},
		{
			"tpcb-procs", "tpcb_procs", `{"name":"main","workload":{"script":"tpcb/procs","scale_factor":1},"run":{"vus":4,"duration":"30s"}}`,
			shared(4, 30*time.Second, map[string]any{"scale_factor": 1}),
		},
		{
			"tpcds", "tpcds", `{"name":"main","workload":{"script":"tpcds","scale_factor":1},"run":{"vus":4,"duration":"1m"}}`,
			shared(4, time.Minute, map[string]any{"scale_factor": 1.0}),
		},
		{
			"banking", "banking", `{"name":"main","workload":{"script":"banking","accounts":100},"run":{"vus":2,"duration":"1m"}}`,
			shared(2, time.Minute, map[string]any{"accounts": 100}),
		},
		{
			"banking-inject", "banking_inject", `{"name":"main","workload":{"script":"banking/inject","accounts":100},"run":{"vus":2,"duration":"1m"}}`,
			shared(2, time.Minute, map[string]any{"accounts": 100}),
		},
	}
}

// TestNoopPackMatchesTheRunSpec stands the package where the old compiler's
// noop RunSpec stood for every script the old catalog gave the noop protocol.
func TestNoopPackMatchesTheRunSpec(t *testing.T) {
	t.Parallel()

	for _, tc := range noopCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			old, pack := oldAndPackNoop(t, t.Context(), tc.segment, tc.key, tc.inputs)
			sameNoopStand(t, old, pack)
			sameNoopSegment(t, old, pack)
		})
	}
}

// TestNoopPackMatchesRecordedRuns replays the noop RunSpecs a live YC run
// accepted (pipelines/live/tests/noop/**/runs/*/input.json): every distinct
// segment, once.
func TestNoopPackMatchesRecordedRuns(t *testing.T) {
	t.Parallel()

	for _, recorded := range recordedNoopSegments(t) {
		t.Run(recorded.name, func(t *testing.T) {
			t.Parallel()

			old, pack := oldAndPackNoop(t, t.Context(), recorded.segment, recorded.key, recorded.inputs)
			sameNoopStand(t, old, pack)
			sameNoopSegment(t, old, pack)
		})
	}
}

// TestNoopPackDefaultsMatchTheOldSchema launches every test of the package
// on its own defaults and checks them against the defaults the old schema
// baked: what the package declares is what the old form started from.
func TestNoopPackDefaultsMatchTheOldSchema(t *testing.T) {
	t.Parallel()

	for key, script := range noopTestScript {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			old, pack := oldAndPackNoop(t, t.Context(), noopDefaultsSegment(t, key), key, nil)

			var seg spec.Segment
			require.NoError(t, json.Unmarshal(old.Spec.Workload.Segments[0], &seg))
			require.Equal(t, script, seg.Workload.Script)
			require.Equal(t, int64(8), seg.Run.VUs, "the shared schedule's default: 8 virtual users")
			require.Equal(t, time.Minute, seg.Run.Duration.Std(), "the shared schedule's default: one minute")
			require.Equal(t, time.Duration(0), seg.Warmup.Std(), "no warm-up by default")

			sameNoopStand(t, old, pack)
			sameNoopSegment(t, old, pack)
		})
	}
}

// noopDefaultsSegment is the old form's launch of a script on the schedule
// the package starts from; execute_sql has no default SQL in the old schema,
// so the package's one is given.
func noopDefaultsSegment(t *testing.T, key string) string {
	t.Helper()

	workload := map[string]any{"script": noopTestScript[key]}
	if key == "execute_sql" {
		workload["sql_body"] = "SELECT 1"
	}
	raw, err := json.Marshal(map[string]any{
		"name": "main", "workload": workload, "run": map[string]any{"vus": 8, "duration": "1m"},
	})
	require.NoError(t, err)

	return string(raw)
}

// noopTestScript is the script each test of the package runs.
var noopTestScript = map[string]string{
	"tpcc": "tpcc/tx", "tpcc_procs": "tpcc/procs", "tpcb": "tpcb/tx", "tpcb_procs": "tpcb/procs", "tpch": "tpch/tx",
	"tpcds": "tpcds", "simple": "simple", "baseline": "baseline", "execute_sql": "execute_sql",
	"banking": "banking", "banking_inject": "banking/inject",
}

// noopTestOf is the package test that runs a script.
func noopTestOf(script string) string {
	for key, name := range noopTestScript {
		if name == script {
			return key
		}
	}

	return ""
}

// noopPack is the package's stand, the stroppy container its test ran and
// what the old compiler baked for the same script with no parameter at all.
type noopPack struct {
	bound  *bind.Bound
	thread *starlark.Thread
	inputs starlark.Value
	// ips is the address of the first machine of each role, what the old
	// RunSpec's ${ip:role:<role>} placeholder stands for.
	ips      map[string]string
	image    string
	argv     []string
	steps    int
	defaults map[string]any
	// records are the milestones the run recorded, in order.
	records []map[string]starlark.Value
}

func oldAndPackNoop(t *testing.T, ctx context.Context, segment, key string, inputs map[string]any) (compile.Output, *noopPack) {
	t.Helper()

	return oldAndPack(t, ctx, noopAddress, "noop@v0", catalog.Noop,
		catalog.Topology{ID: "runner-only", Params: map[string]any{}},
		map[string]library.RoleSize{topology.RoleRunner: {Size: "S"}}, segment, key, inputs)
}

// oldAndPack compiles a library segment the old way for a kind and its
// topology, then runs the package's test on the same launch through the
// recording ctx: the old Output beside the package's stand and stroppy argv.
func oldAndPack(t *testing.T, ctx context.Context, address, dir string, kind catalog.DatabaseKind, topo catalog.Topology,
	sizes map[string]library.RoleSize, segment, key string, inputs map[string]any,
) (compile.Output, *noopPack) {
	t.Helper()

	return oldAndPackIn(t, ctx, address, dir, kind, topo, sizes, "", segment, key, inputs)
}

// oldAndPackIn is oldAndPack with the workload's protocol named: a kind of
// several protocols (external, custom) speaks the one its parameters chose,
// where the harness's default takes the catalog's first.
func oldAndPackIn(t *testing.T, ctx context.Context, address, dir string, kind catalog.DatabaseKind, topo catalog.Topology,
	sizes map[string]library.RoleSize, protocol, segment, key string, inputs map[string]any,
) (compile.Output, *noopPack) {
	t.Helper()

	var seg spec.Segment
	require.NoError(t, json.Unmarshal(json.RawMessage(segment), &seg))

	return oldAndPackWith(t, ctx, address, dir, kind, topo, sizes, protocol, segment, key, inputs,
		fmt.Sprintf(`{"schema":4,"kind":"run","workload":%q,"metrics":{},"errors":{}}`, seg.Workload.Script))
}

// oldAndPackWith is oldAndPackIn with the report the run reads back: a real
// one for a workload package.
func oldAndPackWith(t *testing.T, ctx context.Context, address, dir string, kind catalog.DatabaseKind, topo catalog.Topology,
	sizes map[string]library.RoleSize, protocol, segment, key string, inputs map[string]any, report string,
) (compile.Output, *noopPack) {
	t.Helper()

	var seg spec.Segment
	require.NoError(t, json.Unmarshal(json.RawMessage(segment), &seg))

	var old compile.Output
	if protocol != "" {
		old = oldStandInProtocol(t, ctx, kind, topo, sizes, protocol, segment)
	} else {
		old, _, _ = oldStandWith(t, ctx, kind, topo, []json.RawMessage{json.RawMessage(segment)}, sizes)
	}

	closure, pkg := packClosure(t, ctx, address, dir)
	h := host.New(nil, host.DefaultLimits(), nil)
	// The publication checks run before the load: a missing or unused text
	// of the package is an error here.
	evaluated, err := h.Evaluate(ctx, closure, pkg)
	require.NoError(t, err)
	for _, diag := range evaluated.Diagnostics {
		require.NotEqual(t, "error", diag.Severity, "the package's own diagnostic: %s", diag)
	}

	loaded, err := h.Load(ctx, closure, pkg, key, inputs)
	require.NoError(t, err)
	t.Cleanup(loaded.Stop)

	bound, err := bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs, bind.Profile{
		Provider: "yandex", Name: "parity", Region: "ru-central1-a", DiskClasses: map[string]string{"ssd": "network-ssd"},
	}, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.NoError(t, err)
	for _, machine := range bound.All {
		machine.Value.IP = "192.0.2.1"
	}
	bound.RefreshStand()

	fake := packctx.NewFake()
	fake.Files["/out/report.json"] = report
	runCtx, err := fake.Value()
	require.NoError(t, err)
	_, err = starlark.Call(loaded.Thread, loaded.Test.Run, starlark.Tuple{runCtx, loaded.Inputs, bound.St}, nil)
	require.NoError(t, err)

	ips := map[string]string{}
	for role, machines := range bound.Roles {
		if len(machines) == 0 {
			continue
		}
		ips[strings.ReplaceAll(role, "_", "-")] = machines[0].Value.IP
	}
	pack := &noopPack{bound: bound, thread: loaded.Thread, inputs: loaded.Inputs, ips: ips, defaults: oldNoopDefaults(t, ctx, seg)}
	for _, action := range fake.Actions() {
		if action.Kind == "step" {
			pack.steps++
		}
		// A run starts stroppy with ctx.container or ctx.start: both name it.
		if action.Kind != "container" && action.Kind != "start" {
			continue
		}
		image, _ := starlark.AsString(action.Args["image"])
		args, ok := action.Args["args"].(*starlark.List)
		require.True(t, ok, "ctx.container args is a list")
		argv := make([]string, args.Len())
		for i := range argv {
			argv[i], _ = starlark.AsString(args.Index(i))
		}
		pack.image, pack.argv = image, argv
	}
	require.NotEmpty(t, pack.argv, "the test ran stroppy")
	pack.records = fake.Records()

	return old, pack
}

func packClosure(t *testing.T, ctx context.Context, address, dir string) (host.Closure, version.Module) {
	t.Helper()

	root := filepath.Join("..", "..", "..", "packs")
	pkg, err := version.ParseModule(address)
	require.NoError(t, err)
	files, err := resolve.ReadDir(filepath.Join(root, "stroppy", dir))
	require.NoError(t, err)
	resolved, err := resolve.Resolve(ctx, resolve.DirSource{Root: root}, pkg, files, nil)
	require.NoError(t, err)

	return resolved.Closure, pkg
}

// sameNoopStand: one runner machine, no service and no job — the old
// compiler's node-exporter is the platform's own.
func sameNoopStand(t *testing.T, old compile.Output, pack *noopPack) {
	t.Helper()

	roles := make([]string, 0, len(old.Spec.Machines))
	for _, machine := range old.Spec.Machines {
		roles = append(roles, machine.Role)
	}
	require.Equal(t, []string{topology.RoleRunner}, roles)

	for _, container := range old.Spec.Containers {
		require.True(t, platformContainer(container.Image), "%s: the old stand deployed %s", container.Name, container.Image)
	}

	require.Len(t, pack.bound.Roles, 1)
	require.Len(t, pack.bound.Roles[topology.RoleRunner], 1)
	require.Empty(t, pack.bound.Stand.Services)
	require.Empty(t, pack.bound.Stand.Jobs)
}

// recordedNoop is a distinct recorded segment and the package inputs of it.
type recordedNoop struct {
	name    string
	key     string
	segment string
	inputs  map[string]any
}

func recordedNoopSegments(t *testing.T) []recordedNoop {
	t.Helper()

	var paths []string
	for _, pattern := range []string{"*/*/*/*/runs/*/input.json", "*/*/*/*/*/runs/*/input.json"} {
		found, err := filepath.Glob(filepath.Join("..", "..", "..", "pipelines", "live", "tests", "noop", pattern))
		require.NoError(t, err)
		paths = append(paths, found...)
	}
	require.NotEmpty(t, paths, "no recorded noop runs")

	seen := map[string]bool{}
	out := make([]recordedNoop, 0, 4)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)

		var input struct {
			Workload struct {
				Segments []json.RawMessage `json:"segments"`
			} `json:"workload"`
		}
		require.NoError(t, json.Unmarshal(raw, &input))
		require.Len(t, input.Workload.Segments, 1, path)

		segment := string(input.Workload.Segments[0])
		if seen[segment] {
			continue
		}
		seen[segment] = true

		var seg spec.Segment
		require.NoError(t, json.Unmarshal(input.Workload.Segments[0], &seg))

		inputs := map[string]any{
			"runner_size": "s",
			"vus":         seg.Run.VUs, "duration": seg.Run.Duration.Std(), "warmup": seg.Warmup.Std(),
		}
		if body, ok := seg.Workload.Params["sql_body"]; ok {
			inputs["sql_body"] = body
		}

		name := seg.Workload.Script + " " + seg.Run.Duration.Std().String() + " " + strconv.FormatInt(seg.Run.VUs, 10) + "vu"
		if lines := strings.Split(fmt.Sprint(seg.Workload.Params["sql_body"]), "\n"); len(lines) > 1 {
			name += " " + strings.TrimSpace(lines[0])
		}

		out = append(out, recordedNoop{name: name, key: noopTestOf(seg.Workload.Script), segment: segment, inputs: inputs})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })

	return out
}

// sameNoopSegment reads the package's argv as the old RunSpec: `run <script>
// -d <driver> -D url=<url> --log-mode production --executor=… --duration=…
// --vus=… --<parameter>=…`, against the segment the old compiler compiled.
// The old compiler handed stroppy a config file with every schema default
// baked in; the package names what it declares and leaves the rest to
// stroppy's own defaults, which are the same schema's.
func sameNoopSegment(t *testing.T, old compile.Output, pack *noopPack) {
	t.Helper()

	image, argv := pack.image, pack.argv

	workload := old.Spec.Workload
	var seg spec.Segment
	require.NoError(t, json.Unmarshal(workload.Segments[0], &seg))

	require.GreaterOrEqual(t, len(argv), 6)
	require.Equal(t, "run", argv[0])
	require.Equal(t, seg.Workload.Script, argv[1])
	require.Equal(t, "-d", argv[2])
	require.Equal(t, workload.DriverType, argv[3])
	require.Equal(t, "-D", argv[4])
	// The old RunSpec names a role where the package names a machine: the
	// placeholder is read as the role's first machine. Compared as digests:
	// the URL may be a tenant's DSN and is never printed.
	oldURL := ipPlaceholder.ReplaceAllStringFunc(workload.URL, func(mark string) string {
		role := ipPlaceholder.FindStringSubmatch(mark)[1]
		require.Contains(t, pack.ips, role, "the old URL names a role of the stand")

		return pack.ips[role]
	})
	require.Equal(t, secretDigest("url="+oldURL), secretDigest(argv[5]), "the URL is the old one")

	// A release of stroppy is a pushed build; which release is the package's
	// decision, written down here, not a flag. The old one is the catalog's.
	cat, err := catalog.New(t.Context(), schemas.New(), schemas.New(), dbkind.Databases())
	require.NoError(t, err)
	stroppy, ok := cat.StroppyVersion(catalog.StroppyRelease)
	require.True(t, ok)
	require.Equal(t, stroppy.Image, workload.StroppyImage, "the old compiler ran the catalog's stroppy release")
	t.Logf("stroppy release: old %s (%s), package %s (%s)",
		releaseOf(t, workload.StroppyImage), workload.StroppyImage, releaseOf(t, image), image)

	flags := noopFlags(t, argv[6:])
	require.Equal(t, "production", flags["log-mode"], "the log mode of a run")

	executor := seg.Run.Executor
	if executor == "" {
		executor = spec.ExecutorConstantVUs
	}
	require.Equal(t, executor, flags["executor"])

	duration, err := time.ParseDuration(flags["duration"])
	require.NoError(t, err, "--duration")
	require.Equal(t, seg.Run.Duration.Std(), duration)

	vus, err := strconv.ParseInt(flags["vus"], 10, 64)
	require.NoError(t, err, "--vus")
	require.Equal(t, max(seg.Run.VUs, 1), vus)

	require.Equal(t, strings.Join(seg.NoSteps, ","), flags["no-steps"], "the validation steps the noop driver skips")
	require.Equal(t, strings.Join(seg.Steps, ","), flags["steps"], "the steps the launch chose")
	for key, value := range seg.ExtraParams {
		require.Equal(t, value, flags[key], "the typed flag %s of the old segment", key)
	}
	require.Empty(t, seg.Thresholds, "the package has no threshold input")
	require.Zero(t, seg.Timeout, "the package has no segment timeout input")

	// The warm-up is the old segment's wait before the load: a step of the
	// package when there is one, none when there is not.
	expectedSteps := 1
	if seg.Warmup > 0 {
		expectedSteps = 2
	}
	require.Equal(t, expectedSteps, pack.steps, "steps: measure, and warmup before it only when asked")

	params, err := stroppycfg.Params(seg)
	require.NoError(t, err)

	// The report is the package's file, read back by the run; the old
	// pipeline read stroppy's own report of the config file.
	require.Equal(t, "/out/report.json", flags["report-file"])
	require.Equal(t, "true", flags["no-save-report"])
	for _, key := range []string{"log-mode", "executor", "duration", "vus", "no-steps", "steps", "report-file", "no-save-report"} {
		delete(flags, key)
	}
	for key := range seg.ExtraParams {
		delete(flags, key)
	}
	for key, value := range flags {
		configKey := lowerCamelFlag(key)
		oldValue, baked := params[configKey]
		require.True(t, baked, "the old compiler set %s", key)
		require.True(t, sameScalar(oldValue, value), "--%s: the package prints %q, the old compiler %s", key, value, scalarText(oldValue))
		delete(params, configKey)
	}
	// What the package leaves out must be what the old compiler baked when
	// the launch named nothing: stroppy's own default of the same schema.
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		def, known := pack.defaults[key]
		require.True(t, known, "%s: the old schema has no default for a parameter the old compiler set", key)
		require.True(t, sameScalar(def, scalarText(params[key])),
			"%s: the old launch set %s, the schema's default is %s, and the package passes nothing", key, scalarText(params[key]), scalarText(def))
	}
	t.Logf("left to stroppy's defaults, as the old compiler baked them: %s", strings.Join(keys, ", "))

	// The old config carried these; the package has no input for them. They
	// are written down as the difference, never equalled.
	require.NotContains(t, flags, "log-level")
	require.NotContains(t, flags, "query-timeout")
	require.NotContains(t, flags, "seed")
	t.Logf("the old config carried, the package has no input for: query_timeout=%s log_level=%q seed=%v",
		seg.Run.QueryTimeout.Std(), seg.LogLevel, seg.Seed)
}

// oldNoopDefaults is what the old compiler baked for a script when the
// launch named no parameter: the schema's defaults, the ones stroppy falls
// back to when a flag is absent.
func oldNoopDefaults(t *testing.T, ctx context.Context, seg spec.Segment) map[string]any {
	t.Helper()

	workload := map[string]any{"script": seg.Workload.Script}
	// execute_sql has no default SQL: the launch's own is the schema's here.
	if body, ok := seg.Workload.Params["sql_body"]; ok {
		workload["sql_body"] = body
	}
	// The same schedule as the launch's: a duration, or the iterations of a
	// mode that owns its schedule.
	run := map[string]any{"vus": seg.Run.VUs}
	if seg.Run.Duration > 0 {
		run["duration"] = seg.Run.Duration.Std().String()
	} else {
		run["executor"] = seg.Run.Executor
		run["iterations"] = seg.Run.Iterations
	}
	raw, err := json.Marshal(map[string]any{"name": "defaults", "workload": workload, "run": run})
	require.NoError(t, err)

	old, _, _ := oldStandWith(t, ctx, catalog.Noop, catalog.Topology{ID: "runner-only", Params: map[string]any{}}, []json.RawMessage{raw},
		map[string]library.RoleSize{topology.RoleRunner: {Size: "S"}})

	var bare spec.Segment
	require.NoError(t, json.Unmarshal(old.Spec.Workload.Segments[0], &bare))
	params, err := stroppycfg.Params(bare)
	require.NoError(t, err)

	return params
}

// releaseOf is the stroppy release of an image tag: v6.5.0.76 → 6.5.0.
func releaseOf(t *testing.T, image string) string {
	t.Helper()

	tag := image[strings.LastIndex(image, ":")+1:]
	parts := strings.Split(strings.TrimPrefix(tag, "v"), ".")
	require.GreaterOrEqual(t, len(parts), 3, "a release tag in %s", image)

	return strings.Join(parts[:3], ".")
}

// noopFlags reads `--name=value`, `--name value` and a bare `--name` into a map.
func noopFlags(t *testing.T, argv []string) map[string]string {
	t.Helper()

	flags := map[string]string{}
	for i := 0; i < len(argv); i++ {
		name, value, found := strings.Cut(strings.TrimPrefix(argv[i], "--"), "=")
		switch {
		case found:
		case i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "--"):
			i++
			value = argv[i]
		default:
			value = "true"
		}
		flags[name] = value
	}

	return flags
}

// lowerCamelFlag is a CLI flag's config key: load-workers → loadWorkers.
func lowerCamelFlag(flag string) string {
	parts := strings.Split(flag, "-")
	for i := 1; i < len(parts); i++ {
		parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
	}

	return strings.Join(parts, "")
}

// sameScalar is a baked parameter against the flag the package prints: a
// number compares as a number (1 and 1.0), anything else as text.
func sameScalar(old any, flag string) bool {
	if a, err := strconv.ParseFloat(scalarText(old), 64); err == nil {
		b, err := strconv.ParseFloat(flag, 64)
		return err == nil && a == b
	}

	return scalarText(old) == flag
}

// scalarText is a baked parameter as text.
func scalarText(value any) string {
	switch v := value.(type) {
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

// oldStandInProtocol is the old compiler's run of a topology with the
// workload speaking one named protocol: the harness's oldStandWith takes the
// catalog's first, which a kind of several protocols does not have.
func oldStandInProtocol(t *testing.T, ctx context.Context, kind catalog.DatabaseKind, topo catalog.Topology,
	sizes map[string]library.RoleSize, protocol, segment string,
) compile.Output {
	t.Helper()

	reg := schemas.New()
	cat, err := catalog.New(ctx, reg, reg, dbkind.Databases())
	require.NoError(t, err)
	lib := library.NewService(nil, reg, cat, nil, nil, nil)
	provider, _ := cat.Provider("yandex")
	db, ok := cat.Database(kind)
	require.True(t, ok)

	dbVersion := defaultVersion(db)
	dbParams := map[string]any{}
	for key, value := range topo.Params {
		dbParams[key] = value
	}
	if supplied, hasVersion := dbParams["version"].(string); hasVersion {
		dbVersion = supplied
		delete(dbParams, "version")
	}

	// OrioleDB names its version by the tag of its image.
	if supplied, hasVersion := dbParams["image_tag"].(string); hasVersion {
		dbVersion = supplied
	}
	params, err := json.Marshal(dbParams)
	require.NoError(t, err)
	dspec, derived, err := lib.DeriveDatabase(ctx, library.DatabaseSpec{Kind: kind, Version: dbVersion, Params: params})
	require.NoError(t, err)
	wspec, baked, _, err := lib.DeriveWorkload(ctx, library.WorkloadSpec{
		StroppyVersion: catalog.StroppyRelease, Protocol: catalog.Protocol(protocol), Segments: []json.RawMessage{json.RawMessage(segment)},
	})
	require.NoError(t, err)
	if sizes == nil {
		sizes = map[string]library.RoleSize{}
		for _, node := range derived.Plan.Nodes {
			sizes[node.Role] = library.RoleSize{Size: "S"}
		}
	}
	out, err := compile.Compile(ctx, reg, compile.Input{
		RunID: uuid.New(), Tenant: "acme", Database: dspec, Plan: derived.Plan, EffectiveConfigs: derived.EffectiveConfigs,
		Workload: wspec, WorkloadBaked: baked, Sizes: sizes, Provider: provider, ProviderKind: "yandex",
		ProviderSettings:  json.RawMessage(`{"cloud_id":"b1glku4lgd6gabcdefgh","folder_id":"b1gia87maomkfvsleds","zone":"ru-central1-a","network":{"kind":"create"}}`),
		CredentialsSecret: "provider-x", ProviderConfigName: "t-acme", Keep: time.Hour, Catalog: cat,
	})
	require.NoError(t, err)

	return out
}

// ipPlaceholder is the old RunSpec's machine address: ${ip:role:db}.
var ipPlaceholder = regexp.MustCompile(`\$\{ip:role:([a-z][a-z-]*)\}`)

// secretDigest is how two secrets compare without a failure printing them.
func secretDigest(secret string) [sha256.Size]byte {
	return sha256.Sum256([]byte(secret))
}

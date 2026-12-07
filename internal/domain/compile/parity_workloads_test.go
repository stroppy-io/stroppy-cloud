package compile_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/dbkind"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/topology"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/schemas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/stroppycfg"
)

// The workload packages of the remaining old scripts — TPC-B, TPC-H and
// TPC-DS on PostgreSQL and OrioleDB — against the old compiler: the stand,
// the stroppy invocation and the recorded result, read back from real
// stroppy 6.6.0 reports (the packages' testdata: runs of the released CLI
// against a local PostgreSQL).
type workloadCase struct {
	pack, key string
	kind      catalog.DatabaseKind
	topo      catalog.Topology
	// protocol is what stroppy speaks to the engine; empty is the catalog's first.
	protocol string
	segment  string
	inputs   map[string]any
	report   string
	// present and absent are measures the run must and must not record.
	present, absent []string
	// left is what the old config carried and the package leaves to stroppy,
	// by parameter, with why.
	left map[string]string
}

var (
	postgresSingle = catalog.Topology{ID: "single", Params: map[string]any{"version": "17"}}
	orioleSingle   = catalog.Topology{ID: "single", Params: map[string]any{"image_tag": "beta19-pg17"}}

	// stroppyDefaults are the run parameters stroppy 6.6.0 applies when a
	// flag is absent (its `run <workload> --help`).
	stroppyDefaults = map[string]string{
		"executor": "shared-iterations", "iterations": "1", "vus": "1", "duration": "1m0s",
	}
	// stroppyDrivers are the driver presets of `stroppy run -d` and the
	// driverType each declares (the old config's name).
	stroppyDrivers = map[string]string{"pg": "postgres", "mysql": "mysql", "pico": "picodata", "picodata": "picodata", "ydb": "ydb", "noop": "noop", "crdb": "crdb"}
	// headlineKeys are compared with the old result's headline.
	headlineKeys = []string{"qps", "tps", "load_duration_seconds", "latency_p50_ms", "latency_p95_ms", "latency_p99_ms"}
	// scoreKeys come from a workload report only: withheld on one side means
	// withheld on both.
	scoreKeys = []string{"qphh", "qphds", "query_geomean_ms", "query_total_seconds", "tpmc"}

	forDuration = `{"vus":1,"duration":"30s"}`
	once        = `{"executor":"shared-iterations","vus":1,"iterations":1}`
)

// oldSegment is the old form's library segment of a workload and its run.
func oldSegment(t *testing.T, workload, run string) string {
	t.Helper()

	raw, err := json.Marshal(map[string]any{"name": "main", "workload": json.RawMessage(workload), "run": json.RawMessage(run)})
	require.NoError(t, err)

	return string(raw)
}

// launch is the package inputs of a run on the shared schedule.
func launch(vus int, duration time.Duration, extra map[string]any) map[string]any {
	inputs := scheduled(extra)
	inputs["vus"] = vus
	inputs["duration"] = duration

	return inputs
}

// scheduled is the package inputs of a run whose schedule the mode owns.
func scheduled(extra map[string]any) map[string]any {
	inputs := map[string]any{"runner_size": "s", "warmup": time.Duration(0)}
	for key, value := range extra {
		inputs[key] = value
	}

	return inputs
}

// streamsLeft: the old form baked the schema's stream count; the package
// leaves the count to the workload's own rule.
var streamsLeft = map[string]string{
	"streams": "the old form baked the schema's count; the package leaves the count to stroppy's own rule for the mode",
}

func workloadCases(t *testing.T) []workloadCase {
	t.Helper()

	tpcb := func(key string, kind catalog.DatabaseKind, topo catalog.Topology, script, fixture string) workloadCase {
		return workloadCase{
			pack: "postgres-tpcb", key: key, kind: kind, topo: topo,
			segment: oldSegment(t, `{"script":"`+script+`","scale_factor":1}`, `{"vus":8,"duration":"1m"}`),
			inputs:  launch(8, time.Minute, map[string]any{"branches": 1}),
			report:  fixture, present: []string{"tps"}, absent: []string{"qphh"},
		}
	}
	analytic := func(pack, key string, kind catalog.DatabaseKind, topo catalog.Topology, workload, run, fixture string,
		inputs map[string]any, present, absent []string, left map[string]string,
	) workloadCase {
		return workloadCase{
			pack: pack, key: key, kind: kind, topo: topo, segment: oldSegment(t, workload, run),
			inputs: inputs, report: fixture, present: present, absent: absent, left: left,
		}
	}
	engines := []struct {
		kind catalog.DatabaseKind
		topo catalog.Topology
		name string
	}{{catalog.Postgres, postgresSingle, ""}, {catalog.OrioleDB, orioleSingle, "_orioledb"}}

	out := make([]workloadCase, 0, 18)
	for _, engine := range engines {
		sf := map[string]any{"scale_factor": 0.01}
		_ = sf
		out = append(out,
			tpcb("tpcb"+engine.name, engine.kind, engine.topo, "tpcb/tx", "report-tx.json"),
			tpcb("tpcb_procs"+engine.name, engine.kind, engine.topo, "tpcb/procs", "report-procs.json"),
			analytic("postgres-tpch", "tpch"+engine.name, engine.kind, engine.topo,
				`{"script":"tpch/tx","scale_factor":0.01}`, forDuration, "report-legacy.json",
				launch(1, 30*time.Second, sf), []string{"query_geomean_ms", "query_total_seconds"}, []string{"qphh", "power_seconds"}, nil),
			analytic("postgres-tpch", "tpch_power"+engine.name, engine.kind, engine.topo,
				`{"script":"tpch/tx","scale_factor":0.01,"mode":"power"}`, once, "report-power.json",
				scheduled(map[string]any{"scale_factor": 0.01, "streams": 0}), []string{"power_seconds", "query_geomean_ms"}, []string{"qphh", "throughput_seconds"}, streamsLeft),
			analytic("postgres-tpch", "tpch_throughput"+engine.name, engine.kind, engine.topo,
				`{"script":"tpch/tx","scale_factor":0.01,"mode":"throughput","streams":2}`, once, "report-throughput.json",
				scheduled(map[string]any{"scale_factor": 0.01, "streams": 2}), []string{"throughput_seconds"}, []string{"qphh", "query_geomean_ms"}, nil),
			analytic("postgres-tpch", "tpch_full"+engine.name, engine.kind, engine.topo,
				`{"script":"tpch/tx","scale_factor":0.01,"mode":"full"}`, once, "report-full.json",
				scheduled(map[string]any{"scale_factor": 0.01, "streams": 0}), []string{"qphh", "power_seconds", "throughput_seconds"}, []string{"query_geomean_ms"}, streamsLeft),
			analytic("postgres-tpcds", "tpcds"+engine.name, engine.kind, engine.topo,
				`{"script":"tpcds","scale_factor":0.01}`, forDuration, "report-legacy.json",
				launch(1, 30*time.Second, sf), []string{"query_geomean_ms", "query_total_seconds"}, []string{"qphds", "power_seconds"}, nil),
			analytic("postgres-tpcds", "tpcds_queries"+engine.name, engine.kind, engine.topo,
				`{"script":"tpcds","scale_factor":0.01,"mode":"queries","streams":1}`, forDuration, "report-queries.json",
				launch(1, 30*time.Second, map[string]any{"scale_factor": 0.01, "streams": 1}), []string{"query_geomean_ms"}, []string{"qphds"}, nil),
			analytic("postgres-tpcds", "tpcds_benchmark"+engine.name, engine.kind, engine.topo,
				`{"script":"tpcds","scale_factor":0.01,"mode":"benchmark","streams":4}`, once, "report-benchmark.json",
				scheduled(map[string]any{"scale_factor": 0.01, "streams": 4}), []string{"qphds", "power_seconds", "throughput_seconds", "maintenance_seconds"}, []string{"query_geomean_ms"}, nil),
		)
	}

	return out
}

func TestWorkloadPacksMatchTheRunSpec(t *testing.T) {
	t.Parallel()

	for _, tc := range workloadCases(t) {
		t.Run(tc.pack+"/"+tc.key, func(t *testing.T) {
			t.Parallel()

			raw, err := os.ReadFile(workloadReportAt(tc.pack, tc.report))
			require.NoError(t, err)

			old, pack := oldAndPackWith(t, t.Context(), "stroppy/"+tc.pack+"@v0", tc.pack+"@v0", tc.kind, tc.topo, nil, "pg",
				tc.segment, tc.key, tc.inputs, string(raw))

			derived, estimate := oldDerived(t, t.Context(), tc.kind, tc.topo, tc.segment)
			stand := &packStand{kind: tc.kind, thread: pack.thread, bound: pack.bound, engine: engineModule(t, pack.thread, tc.kind), inputs: pack.inputs}
			sameStand(t, tc.kind, old, derived, estimate, stand)

			sameStroppyConfig(t, old, pack, tc.left)
			sameHeadline(t, raw, pack, tc.present, tc.absent)
		})
	}
}

// The old scripts on every engine the catalog gave them, where the engine's
// test of the TPC family does not already: TPC-C and TPC-B on the engines
// beyond PostgreSQL and OrioleDB, TPC-H and TPC-DS on the engines without
// the named modes, and TPC-C through stored procedures, simple, execute_sql,
// baseline and banking everywhere. Combinations the catalog refused are not
// cases: YDB and Picodata have no procedures, CockroachDB no ROLLUP for
// banking, and banking/inject needs the Macavity extension no deployed
// image ships.
func TestRemainingWorkloadPacksMatchTheRunSpec(t *testing.T) {
	t.Parallel()

	for _, tc := range remainingCases(t) {
		t.Run(tc.pack+"/"+tc.key, func(t *testing.T) {
			t.Parallel()

			raw, err := os.ReadFile(workloadReportAt(tc.pack, tc.report))
			require.NoError(t, err)

			old, pack := oldAndPackWith(t, t.Context(), "stroppy/"+tc.pack+"@v0", tc.pack+"@v0", tc.kind, tc.topo, nil, tc.protocol,
				tc.segment, tc.key, tc.inputs, string(raw))

			derived, estimate := oldDerived(t, t.Context(), tc.kind, tc.topo, tc.segment)
			stand := &packStand{kind: tc.kind, thread: pack.thread, bound: pack.bound, engine: engineModule(t, pack.thread, tc.kind), inputs: pack.inputs}
			sameStand(t, tc.kind, old, derived, estimate, stand)

			sameStroppyConfig(t, old, pack, tc.left)
			sameHeadline(t, raw, pack, tc.present, tc.absent)
		})
	}
}

// workloadReportAt is where a real report of a case lies: a package's
// testdata (`<pack>@v0/testdata/<file>`, or the file alone for the case's
// own package) or, failing both, the old compiler's own.
func workloadReportAt(pack, report string) string {
	if strings.Contains(report, "@v0") {
		return filepath.Join("..", "..", "..", "packs", "stroppy", report)
	}

	at := filepath.Join("..", "..", "..", "packs", "stroppy", pack+"@v0", "testdata", report)
	if _, err := os.Stat(at); err == nil {
		return at
	}

	return filepath.Join("..", "..", "..", "pipelines", "stroppycfg", "testdata", report)
}

// workloadEngine is an engine of the workload packages: its kind, the
// topology the old form gives it, the protocol stroppy speaks to it.
type workloadEngine struct {
	engine   string
	kind     catalog.DatabaseKind
	topo     catalog.Topology
	protocol string
}

// workloadEngines are the engines of the workload packages. CockroachDB,
// YDB, Picodata and the Greenplum family take stock tuning only (their own
// refusal of auto tuning is tested by the harness); the old form is given
// the same. The family stands its default release.
func workloadEngines(t *testing.T) []workloadEngine {
	t.Helper()

	ctx := t.Context()
	single := func(version string, extra map[string]any) catalog.Topology {
		params := map[string]any{"version": version, "tuning": "stock"}
		maps.Copy(params, extra)

		return catalog.Topology{ID: "single", Params: params}
	}

	out := []workloadEngine{
		{"postgres", catalog.Postgres, postgresSingle, "pg"},
		{"orioledb", catalog.OrioleDB, orioleSingle, "pg"},
		{"mysql", catalog.MySQL, single("8.4", nil), "mysql"},
		{"mariadb", catalog.MariaDB, single("11.4", nil), "mysql"},
		{"cockroach", catalog.Cockroach, single("25.4", nil), "cockroach"},
		{"ydb", catalog.YDB, single("26.2", nil), "ydb_grpc"},
	}

	// Picodata and the Greenplum family stand the catalog's own first
	// topology, at the default release, with stock tuning.
	stocks := []struct {
		engine string
		kind   catalog.DatabaseKind
	}{{"picodata", catalog.Picodata}}
	for _, release := range mppKinds() {
		stocks = append(stocks, struct {
			engine string
			kind   catalog.DatabaseKind
		}{string(release.kind), release.kind})
	}

	seen := map[catalog.DatabaseKind]bool{}
	for _, stock := range stocks {
		if seen[stock.kind] {
			continue
		}

		seen[stock.kind] = true
		topo := topologies(t, ctx, stock.kind)[0]
		topo.Params = maps.Clone(topo.Params)
		for key := range topo.Params {
			if key == "version" || key == "image_tag" {
				topo.Params[key] = defaultVersion(catalogDatabase(t, ctx, stock.kind))
			}
		}
		topo.Params["tuning"] = "stock"
		protocol := "pg"
		if stock.kind == catalog.Picodata {
			protocol = "picodata"
		}

		out = append(out, workloadEngine{stock.engine, stock.kind, topo, protocol})
	}

	return out
}

func remainingCases(t *testing.T) []workloadCase {
	t.Helper()

	type script struct {
		pack, id, workload, run, report string
		// key names the package test on an engine.
		key             func(engine string) string
		inputs          map[string]any
		vus             int
		present, absent []string
	}

	with := func(prefix string) func(string) string {
		return func(engine string) string { return prefix + engine }
	}
	tpcc := `{"vus":4,"duration":"30s"}`
	analytic := map[string]any{"scale_factor": 0.01}
	scripts := []script{
		{
			"postgres-tpcc", "tpcc/tx", `{"script":"tpcc/tx","scale_factor":1}`, tpcc, "run-report-v4.json", with("tpcc_"),
			map[string]any{"warehouses": 1},
			4,
			[]string{"tpmc", "tps"},
			[]string{"qphh"},
		},
		{
			"tpcc-procs", "tpcc/procs", `{"script":"tpcc/procs","scale_factor":1}`, tpcc, "tpcc-procs@v0/testdata/report.json", with("tpcc_procs_"),
			map[string]any{"warehouses": 1},
			4,
			[]string{"tpmc", "tps"},
			[]string{"qphh"},
		},
		{
			"postgres-tpcb", "tpcb/tx", `{"script":"tpcb/tx","scale_factor":1}`, tpcc, "postgres-tpcb@v0/testdata/report-tx.json", with("tpcb_"),
			map[string]any{"branches": 1},
			4,
			[]string{"tps"},
			[]string{"qphh"},
		},
		{
			"postgres-tpcb", "tpcb/procs", `{"script":"tpcb/procs","scale_factor":1}`, tpcc, "postgres-tpcb@v0/testdata/report-procs.json", with("tpcb_procs_"),
			map[string]any{"branches": 1},
			4,
			[]string{"tps"},
			[]string{"qphh"},
		},
		{
			"postgres-tpch", "tpch/tx", `{"script":"tpch/tx","scale_factor":0.01}`, forDuration, "postgres-tpch@v0/testdata/report-legacy.json", with("tpch_"),
			analytic, 1,
			[]string{"query_geomean_ms", "query_total_seconds"},
			[]string{"qphh", "power_seconds"},
		},
		{
			"postgres-tpcds", "tpcds", `{"script":"tpcds","scale_factor":0.01}`, forDuration, "postgres-tpcds@v0/testdata/report-legacy.json", with("tpcds_"),
			analytic, 1,
			[]string{"query_geomean_ms", "query_total_seconds"},
			[]string{"qphds", "power_seconds"},
		},
		{
			"simple", "simple", `{"script":"simple"}`, forDuration, "simple@v0/testdata/report.json", with("simple_"),
			nil, 1,
			[]string{"qps"},
			[]string{"tpmc"},
		},
		{
			"execute-sql", "execute_sql", `{"script":"execute_sql","sql_body":"--= probe\nSELECT 1;"}`, forDuration, "execute-sql@v0/testdata/report.json", with("execute_sql_"),
			map[string]any{"sql_body": "--= probe\nSELECT 1;"},
			1,
			[]string{"qps"},
			[]string{"tpmc"},
		},
		{
			"baseline", "baseline", `{"script":"baseline","rows":10000,"load_workers":2}`, forDuration, "baseline@v0/testdata/report.json", with("baseline_"),
			map[string]any{"rows": 10000, "load_workers": 2},
			1,
			[]string{"tps"},
			[]string{"tpmc"},
		},
		{
			"banking", "banking", `{"script":"banking","accounts":100}`, forDuration, "banking@v0/testdata/report.json", with("banking_"),
			map[string]any{"accounts": 100},
			1,
			[]string{"tps"},
			[]string{"tpmc"},
		},
	}

	family := []string{"greenplum", "greengage", "warehousepg", "opengpdb", "cloudberry"}
	singleNode := []string{"postgres", "orioledb", "mysql", "mariadb", "cockroach", "ydb", "picodata"}
	enginesOf := map[string][]string{
		"tpcc/tx":     {"orioledb", "mysql", "mariadb", "cockroach", "ydb", "picodata"},
		"tpcc/procs":  {"postgres", "orioledb", "mysql", "mariadb", "cockroach"},
		"tpcb/tx":     {"mysql", "mariadb", "cockroach", "ydb", "picodata"},
		"tpcb/procs":  {"mysql", "mariadb", "cockroach"},
		"tpch/tx":     append(slices.Clone(singleNode[2:]), family...),
		"tpcds":       append([]string{"mysql", "mariadb", "ydb", "picodata"}, family...),
		"simple":      append(slices.Clone(singleNode), family...),
		"execute_sql": append(slices.Clone(singleNode), family...),
		"baseline":    singleNode,
		"banking":     {"postgres", "orioledb", "mysql", "mariadb", "ydb", "picodata"},
	}

	engines := workloadEngines(t)
	out := make([]workloadCase, 0, 64)
	for _, sc := range scripts {
		for _, engine := range engines {
			if !slices.Contains(enginesOf[sc.id], engine.engine) {
				continue
			}

			// Picodata loads TPC-DS and runs no query, as the old catalog limited it.
			segment, present, report := oldSegment(t, sc.workload, sc.run), sc.present, sc.report
			if sc.id == "tpcds" && engine.kind == catalog.Picodata {
				segment = fmt.Sprintf(`{"name":"main","workload":%s,"run":%s,"no_steps":["validate_answers","workload"]}`, sc.workload, sc.run)
				present, report = []string{"load_duration_seconds"}, "report-load-only.json"
			}

			// The stand's own parameters as the old form had them.
			inputs := launch(sc.vus, 30*time.Second, sc.inputs)
			maps.Copy(inputs, engine.topo.Params)
			out = append(out, workloadCase{
				pack: sc.pack, key: sc.key(engine.engine), kind: engine.kind, topo: engine.topo, protocol: engine.protocol,
				segment: segment, inputs: inputs, report: report,
				present: present, absent: sc.absent,
			})
		}
	}

	return out
}

// sameStand is the old harness's stand check of an engine: the machines,
// containers, files, client entry and tuning the engine's own parity test
// compares. A script without a built-in population has no data volume: the
// package gives its disk the one-gigabyte floor, so only the roles and
// machines are compared there.
func sameStand(t *testing.T, kind catalog.DatabaseKind, old compile.Output, derived library.DatabaseDerived, estimate spec.DatasetEstimate, stand *packStand) {
	t.Helper()

	switch {
	// YDB sizes its storage disks by pdisks, not by the data volume alone.
	case kind == catalog.YDB:
		sameRoles(t, old, stand)
		sameYDBDisks(t, old, stand, derived.Plan, float64(library.DataDiskGB(derived.Plan, topology.RoleDB, estimate)))
	case estimate.DataGB == 0:
		sameRoles(t, old, stand)
	case dbkind.IsMPP(kind):
		sameMPPMachines(t, old, derived, estimate, stand)
	default:
		sameMachines(t, old, derived, estimate, stand)
	}

	switch kind {
	case catalog.Postgres, catalog.OrioleDB:
		sameContainers(t, old, stand)
		sameFiles(t, old, stand)
		sameClientEntry(t, old, stand)
		sameTuning(t, old, stand)
	case catalog.MySQL, catalog.MariaDB:
		sameMySQLContainers(t, old, stand)
		sameMySQLHostPrep(t, old, stand)
		sameMySQLClient(t, old, stand)
	case catalog.Cockroach, catalog.YDB:
		sameDistributedStand(t, old, stand)
	case catalog.Picodata:
		samePicodataStand(t, old, stand)
	case catalog.Greenplum, catalog.Greengage, catalog.WarehousePG, catalog.OpenGPDB, catalog.Cloudberry:
		release := mppReleaseOf(t, kind, old)
		// Tuning is compared on the same provider hardware: class labels in
		// the old presets and the package ladder are not shapes.
		for _, legacyMachine := range old.Spec.Machines {
			machine := stand.bound.Roles[packRole(legacyMachine.Role)][machineIndex(t, legacyMachine.Name)-1]
			machine.Value.CPU = legacyMachine.CPU
			machine.Value.RAMGB = float64(legacyMachine.MemoryGB)
		}
		stand.bound.RefreshStand()
		sameClientEntry(t, old, stand)
		sameMPPServices(t, release, old, stand, 0)
		sameMPPFiles(t, release, old, stand)
		sameMPPHostTuning(t, old, stand)
	default:
		t.Fatalf("no stand check for %s", kind)
	}
}

// mppReleaseOf is the release of a Greenplum-family kind the old stand
// deployed, by the image of its coordinator.
func mppReleaseOf(t *testing.T, kind catalog.DatabaseKind, old compile.Output) mppRelease {
	t.Helper()

	for _, machine := range old.Spec.Machines {
		if machine.Role != topology.RoleCoordinator {
			continue
		}
		for _, container := range old.Spec.Containers {
			if container.Machine == machine.Name {
				for _, release := range mppKinds() {
					if release.kind == kind && release.image == container.Image {
						return release
					}
				}
			}
		}
	}
	t.Fatalf("no release of %s among the old stand's containers", kind)

	return mppRelease{}
}

// samePicodataStand is the stock parity of the Picodata package: the
// server's image, restart policy and readiness, the proxy's image.
func samePicodataStand(t *testing.T, old compile.Output, stand *packStand) {
	t.Helper()

	database := stand.bound.Stand.Service("picodata")
	require.NotNil(t, stand.bound.Stand.Service("picodata"), "the picodata service")
	legacy := containerNamed(t, old, "db-1-picodata")
	require.Equal(t, legacy.Image, database.Image)
	require.Equal(t, legacy.Restart, database.Restart)
	require.Equal(t, legacy.Healthcheck.Cmd, mppStrings(t, database.Ready))
	if proxy := stand.bound.Stand.Service("haproxy"); proxy != nil {
		require.Equal(t, containerNamed(t, old, "proxy-1-haproxy").Image, proxy.Image)
	}

	sameClientEntry(t, old, stand)
}

// sameRoles: as many machines of each role as the old plan, each database
// machine with a data disk of at least the package's floor.
func sameRoles(t *testing.T, old compile.Output, stand *packStand) {
	t.Helper()

	counts := map[string]int{}
	for _, machine := range old.Spec.Machines {
		counts[machine.Role]++
	}
	// A role declared without machines is not a role of the stand.
	declared := map[string]int{}
	for role, machines := range stand.bound.Roles {
		if len(machines) == 0 {
			continue
		}
		declared[strings.ReplaceAll(role, "_", "-")] = len(machines)
	}
	require.Equal(t, counts, declared, "as many machines of each role as the old plan")
	for _, machine := range old.Spec.Machines {
		if machine.Role != topology.RoleDB && machine.Role != topology.RoleDBReplica {
			continue
		}
		packed := stand.bound.Roles[packRole(machine.Role)][machineIndex(t, machine.Name)-1]
		require.GreaterOrEqual(t, packed.Disks["data"], float64(1), "%s: the package's disk floor", machine.Name)
	}
}

// oldDerived is the old form's plan and data volume of a topology for a segment.
func oldDerived(t *testing.T, ctx context.Context, kind catalog.DatabaseKind, topo catalog.Topology, segment string) (library.DatabaseDerived, spec.DatasetEstimate) {
	t.Helper()

	reg := schemas.New()
	cat, err := catalog.New(ctx, reg, reg, dbkind.Databases())
	require.NoError(t, err)
	lib := library.NewService(nil, reg, cat, nil, nil, nil)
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
	params, err := json.Marshal(dbParams)
	require.NoError(t, err)
	_, derived, err := lib.DeriveDatabase(ctx, library.DatabaseSpec{Kind: kind, Version: dbVersion, Params: params})
	require.NoError(t, err)

	return derived, spec.EstimateDataset([]json.RawMessage{json.RawMessage(segment)})
}

// engineModule is the engine package's export, as the harness loads it.
func engineModule(t *testing.T, thread *starlark.Thread, kind catalog.DatabaseKind) starlark.StringDict {
	t.Helper()

	module, err := thread.Load(thread, engines[kind].address+"/"+engines[kind].export+".star")
	require.NoError(t, err)

	return module
}

// sameStroppyConfig reads the package's argv as the stroppy config the old
// pipeline wrote: script, driver, URL; the schedule, where an absent flag is
// stroppy's own default; every workload parameter the package names; and
// what it leaves out, equal to the schema's default. What the old form baked
// and the package deliberately leaves to stroppy is written down per case.
func sameStroppyConfig(t *testing.T, old compile.Output, pack *noopPack, left map[string]string) {
	t.Helper()

	workload := old.Spec.Workload
	var seg spec.Segment
	require.NoError(t, json.Unmarshal(workload.Segments[0], &seg))

	url := ipPlaceholder.ReplaceAllStringFunc(workload.URL, func(mark string) string {
		role := ipPlaceholder.FindStringSubmatch(mark)[1]
		require.Contains(t, pack.ips, role)

		return pack.ips[role]
	})
	config, err := stroppycfg.Config(stroppycfg.Input{
		RunID: "parity", Segment: seg, URL: url,
		Workload: spec.Workload{
			RunnerRole: workload.RunnerRole, StroppyImage: workload.StroppyImage, DriverType: workload.DriverType,
			URL: url, Driver: workload.Driver, Segments: workload.Segments,
		},
	})
	require.NoError(t, err)

	argv := pack.argv
	require.GreaterOrEqual(t, len(argv), 6)
	require.Equal(t, "run", argv[0])
	require.Equal(t, seg.Workload.Script, argv[1])
	require.Equal(t, "-d", argv[2])
	// The CLI names a driver preset; the old config named its type.
	require.Equal(t, workload.DriverType, stroppyDrivers[argv[3]], "the driver %s", argv[3])
	require.Equal(t, "-D", argv[4])
	require.Equal(t, secretDigest("url="+url), secretDigest(argv[5]), "the URL")

	flags := noopFlags(t, argv[6:])
	require.Equal(t, "production", flags["log-mode"])
	require.Equal(t, "/out/report.json", flags["report-file"])
	require.Equal(t, "true", flags["no-save-report"])
	for _, key := range []string{"log-mode", "report-file", "no-save-report"} {
		delete(flags, key)
	}

	// The schedule: a flag the package does not pass is stroppy's default.
	runConfig, _ := config["run"].(map[string]any)
	for _, key := range []string{"executor", "vus", "iterations", "duration"} {
		want, named := runConfig[key]
		if !named {
			want = stroppyDefaults[key]
		}
		got, given := flags[key]
		if !given {
			got = stroppyDefaults[key]
		}
		if key == "duration" {
			wantDuration, err := time.ParseDuration(scalarText(want))
			require.NoError(t, err)
			gotDuration, err := time.ParseDuration(got)
			require.NoError(t, err)
			require.Equal(t, wantDuration, gotDuration, "--duration")
			delete(flags, key)

			continue
		}
		require.True(t, sameScalar(want, got), "--%s: the package prints %s, the old config %s", key, got, scalarText(want))
		delete(flags, key)
	}
	// The old config could bound a statement's time; the shared schedule has no
	// such input, so a recorded bound is a written-down difference.
	if timeout, named := runConfig["queryTimeout"]; named && scalarText(timeout) != "0s" {
		t.Logf("query_timeout: the old config carried %s; the package has no input for it", scalarText(timeout))
	}
	require.NotContains(t, flags, "query-timeout")

	// Step selection is the config's own key, not a workload parameter.
	if noSteps, ok := config["noSteps"].([]string); ok {
		require.Equal(t, strings.Join(noSteps, ","), flags["no-steps"], "the steps the old config skipped")
	} else {
		require.NotContains(t, flags, "no-steps")
	}
	require.Empty(t, flags["steps"])
	delete(flags, "no-steps")

	params, _ := config["params"].(map[string]any)
	for key, value := range flags {
		configKey := lowerCamelFlag(key)
		oldValue, baked := params[configKey]
		require.True(t, baked, "the old config set %s", key)
		require.True(t, sameScalar(oldValue, value), "--%s: the package prints %s, the old config %s", key, value, scalarText(oldValue))
		delete(params, configKey)
	}
	for key, value := range params {
		if reason, written := left[key]; written {
			t.Logf("%s: the old config carried %s; %s", key, scalarText(value), reason)

			continue
		}
		def, known := pack.defaults[key]
		require.True(t, known, "%s: the old schema has no default for a parameter the old config set", key)
		require.True(t, sameScalar(def, scalarText(value)),
			"%s: the old launch set %s, the schema's default is %s, and the package passes nothing", key, scalarText(value), scalarText(def))
	}
}

// sameHeadline: what the run records is the old result's headline of the
// same report — the scores and the query pass when the report has them, and
// nothing in their place when it does not.
func sameHeadline(t *testing.T, raw []byte, pack *noopPack, present, absent []string) {
	t.Helper()

	doc, parsed, err := stroppycfg.ParseReport(raw)
	require.NoError(t, err)
	segments := []spec.SegmentResult{{
		Name: "main", Status: spec.SegmentCompleted, Metrics: parsed.Metrics, Errors: parsed.Errors,
		Compliance: parsed.Compliance, Steps: doc.Timings(), Workers: doc.Workers(),
	}}
	headline := run.ResultHeadline(spec.Result{
		Segments: segments, Summary: stroppycfg.Headline(segments), Metrics: stroppycfg.MergeMetrics(segments),
	})
	require.Len(t, pack.records, 1, "one milestone")
	recorded := pack.records[0]

	for _, key := range slices.Concat(headlineKeys, scoreKeys) {
		want, inHeadline := headline[key]
		got, isRecorded := recorded[key]
		if inHeadline {
			require.True(t, isRecorded, "%s: the old headline has it, the run does not record it", key)
			number, ok := starlark.AsFloat(got)
			require.True(t, ok, "%s is numeric", key)
			require.InDelta(t, want, number, 1e-9, key)

			continue
		}
		if slices.Contains(scoreKeys, key) {
			require.False(t, isRecorded, "%s: withheld on the old side, recorded on the new", key)
		}
	}
	for _, key := range present {
		require.Contains(t, recorded, key)
	}
	for _, key := range absent {
		require.NotContains(t, recorded, key)
	}
}

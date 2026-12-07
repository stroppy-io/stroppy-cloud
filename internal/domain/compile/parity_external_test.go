package compile_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/topology"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The external database of the old catalog (catalog.External: nothing is
// deployed, the runner measures through the protocol's exporter) against
// stroppy/external@v0: for every protocol the old test covered and every
// script the old catalog gave all protocols. A DSN is a tenant's secret:
// these are the old compiler's own examples, and no assertion prints one.
const externalAddress = "stroppy/external@v0"

// externalDSNs are invented logins of hosts that do not exist, the examples
// of the old compiler's own test (external_test.go).
var externalDSNs = map[string]string{
	"pg":        "postgres://test:example@db.internal:5432/bench",
	"mysql":     "test:example@tcp(db.internal:3306)/bench",
	"picodata":  "postgres://admin:example@db.internal:4327",
	"ydb_grpc":  "grpc://db.internal:2136/Root/bench",
	"ydb_grpcs": "grpcs://db.internal:2135/Root/bench",
	"cockroach": "postgres://test:example@db.internal:26257/bench",
}

// externalProtocols is the DSN protocol of each stroppy driver.
var externalProtocols = map[string]string{
	"postgres": "pg", "mysql": "mysql", "picodata": "picodata", "ydb": "ydb_grpc", "crdb": "cockroach",
}

// loadOnlyScripts are the scripts of a protocol without procedures: on
// Picodata TPC-DS is its load alone, as the old catalog limited it.
var loadOnlyScripts = []struct{ script, key string }{
	{"tpcc/tx", "tpcc"},
	{"tpcb/tx", "tpcb"},
	{"tpch/tx", "tpch"},
	{"tpcds", "tpcds"},
	{"simple", "simple"},
	{"execute_sql", "execute_sql"},
	{"baseline", "baseline"},
	{"banking", "banking"},
}

// externalScripts are the scripts each protocol took, and the package test
// that runs each: procedures only where the server has them, TPC-DS
// everywhere but CockroachDB, banking the same, and its fault injection on
// PostgreSQL only.
var externalScripts = map[string][]struct{ script, key string }{
	"postgres": {
		{"tpcc/tx", "tpcc"},
		{"tpcc/procs", "tpcc_procs"},
		{"tpcb/tx", "tpcb"},
		{"tpcb/procs", "tpcb_procs"},
		{"tpch/tx", "tpch"},
		{"tpcds", "tpcds"},
		{"simple", "simple"},
		{"execute_sql", "execute_sql"},
		{"baseline", "baseline"},
		{"banking", "banking"},
		{"banking/inject", "banking_inject"},
	},
	"mysql": {
		{"tpcc/tx", "tpcc"},
		{"tpcc/procs", "tpcc_procs"},
		{"tpcb/tx", "tpcb"},
		{"tpcb/procs", "tpcb_procs"},
		{"tpch/tx", "tpch"},
		{"tpcds", "tpcds"},
		{"simple", "simple"},
		{"execute_sql", "execute_sql"},
		{"baseline", "baseline"},
		{"banking", "banking"},
	},
	"picodata": loadOnlyScripts,
	"ydb":      loadOnlyScripts,
	"crdb": {
		{"tpcc/tx", "tpcc"},
		{"tpcc/procs", "tpcc_procs"},
		{"tpcb/tx", "tpcb"},
		{"tpcb/procs", "tpcb_procs"},
		{"tpch/tx", "tpch"},
		{"simple", "simple"},
		{"execute_sql", "execute_sql"},
		{"baseline", "baseline"},
	},
}

func TestExternalPackMatchesTheRunSpec(t *testing.T) {
	t.Parallel()

	for _, proto := range sortedKeysOf(externalDSNs) {
		for _, script := range externalScripts[proto] {
			t.Run(proto+"/"+script.key, func(t *testing.T) {
				t.Parallel()

				segment, inputs := externalLaunch(t, script.script, externalDSNs[proto], 2, 30*time.Second, proto == "picodata")
				old, pack := oldAndPackIn(t, t.Context(), externalAddress, "external@v0", catalog.External,
					catalog.Topology{ID: "dsn", Params: map[string]any{"protocol": proto, "dsn": externalDSNs[proto]}},
					map[string]library.RoleSize{topology.RoleRunner: {Size: "S"}}, proto,
					segment, script.key+"_"+proto, inputs)

				sameExternalStand(t, old, pack, proto)
				sameNoopSegment(t, old, pack)
			})
		}
	}
}

// TestExternalPackMatchesRecordedRuns replays the external RunSpecs a live
// YC run accepted (pipelines/live/tests/external/**/runs/*/input.json): every
// distinct one, once. The DSN is read at run time and never written anywhere.
func TestExternalPackMatchesRecordedRuns(t *testing.T) {
	t.Parallel()

	for _, recorded := range recordedExternalRuns(t) {
		t.Run(recorded.name, func(t *testing.T) {
			t.Parallel()

			old, pack := oldAndPackIn(t, t.Context(), externalAddress, "external@v0", catalog.External,
				catalog.Topology{ID: "dsn", Params: map[string]any{"protocol": recorded.proto, "dsn": recorded.dsn}},
				map[string]library.RoleSize{topology.RoleRunner: {Size: "S"}}, recorded.proto,
				recorded.segment, recorded.key+"_"+recorded.proto, recorded.inputs)

			sameExternalStand(t, old, pack, recorded.proto)
			sameNoopSegment(t, old, pack)
		})
	}
}

// externalLaunch is the old form's segment of a script against a DSN and
// the package inputs of the same launch; on the picodata protocol TPC-DS is
// its load alone.
func externalLaunch(
	t *testing.T, script, dsn string, vus int, duration time.Duration, picodata bool,
) (string, map[string]any) {
	t.Helper()

	workload := map[string]any{"script": script}
	inputs := map[string]any{
		"runner_size": "s", "warmup": time.Duration(0), "vus": vus, "duration": duration, "dsn": dsn,
	}
	switch script {
	case "tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "tpcds":
		workload["scale_factor"] = 1
	case "execute_sql":
		workload["sql_body"] = "--= smoke\nSELECT 1;"
		inputs["sql_body"] = "--= smoke\nSELECT 1;"
	}

	segment := map[string]any{
		"name": "main", "workload": workload, "run": map[string]any{"vus": vus, "duration": duration.String()},
	}
	if script == "tpcds" && picodata {
		segment["no_steps"] = []string{"validate_answers", "workload"}
	}

	raw, err := json.Marshal(segment)
	require.NoError(t, err)

	return string(raw), inputs
}

// recordedExternal is a distinct recorded external run: its segment, the
// DSN it read and the package inputs of the same launch.
type recordedExternal struct {
	name    string
	proto   string
	dsn     string
	key     string
	segment string
	inputs  map[string]any
}

func recordedExternalRuns(t *testing.T) []recordedExternal {
	t.Helper()

	var paths []string
	for _, pattern := range []string{"*/*/*/*/runs/*/input.json", "*/*/*/*/*/runs/*/input.json"} {
		found, err := filepath.Glob(filepath.Join("..", "..", "..", "pipelines", "live", "tests", "external", pattern))
		require.NoError(t, err)
		paths = append(paths, found...)
	}
	require.NotEmpty(t, paths, "no recorded external runs")

	seen := map[string]bool{}
	out := make([]recordedExternal, 0, 2)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)

		var input struct {
			Workload struct {
				DriverType string            `json:"driver_type"`
				URL        string            `json:"url"`
				Segments   []json.RawMessage `json:"segments"`
			} `json:"workload"`
		}
		require.NoError(t, json.Unmarshal(raw, &input))
		require.Len(t, input.Workload.Segments, 1, path)

		segment := string(input.Workload.Segments[0])
		if seen[segment] {
			continue
		}
		seen[segment] = true

		proto := externalProtocols[input.Workload.DriverType]
		if proto == "ydb_grpc" && strings.HasPrefix(input.Workload.URL, "grpcs://") {
			proto = "ydb_grpcs"
		}

		var seg spec.Segment
		require.NoError(t, json.Unmarshal(input.Workload.Segments[0], &seg))

		inputs := map[string]any{
			"runner_size": "s", "vus": seg.Run.VUs, "duration": seg.Run.Duration.Std(), "warmup": seg.Warmup.Std(),
			"dsn": input.Workload.URL,
		}
		if body, ok := seg.Workload.Params["sql_body"]; ok {
			inputs["sql_body"] = body
		}
		name := seg.Workload.Script + "_" + proto + "_" + strconv.FormatInt(seg.Run.VUs, 10) + "vu_" + seg.Run.Duration.Std().String()
		out = append(out, recordedExternal{
			name: name, proto: proto, dsn: input.Workload.URL, key: noopTestOf(seg.Workload.Script), segment: segment, inputs: inputs,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })

	return out
}

func sortedKeysOf[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	return keys
}

// sameExternalStand: one runner machine, and the exporter the old compiler
// placed on it for PostgreSQL and MySQL — image, port, scrape, restart,
// environment and command — as the package's one service. The other
// protocols deploy nothing.
func sameExternalStand(t *testing.T, old compile.Output, pack *noopPack, proto string) {
	t.Helper()

	require.Len(t, old.Spec.Machines, 1)
	require.Equal(t, topology.RoleRunner, old.Spec.Machines[0].Role)
	require.Len(t, pack.bound.Roles, 1)
	require.Len(t, pack.bound.Roles[topology.RoleRunner], 1)
	require.Empty(t, pack.bound.Stand.Jobs)

	var exporters []spec.Container
	for _, container := range old.Spec.Containers {
		if !platformContainer(container.Image) {
			exporters = append(exporters, container)
		}
	}

	if proto != "pg" && proto != "mysql" {
		require.Empty(t, exporters, "%s: only the platform's own exporter", proto)
		require.Empty(t, pack.bound.Stand.Services, "%s: the package deploys nothing", proto)

		return
	}

	require.Len(t, exporters, 1, "%s: one exporter on the runner", proto)
	require.Len(t, pack.bound.Stand.Services, 1)
	service := pack.bound.Stand.Services[0]
	require.Equal(t, topology.RoleRunner, service.On.Role.Key)

	sameContainers(t, old, &packStand{kind: catalog.External, thread: pack.thread, bound: pack.bound, inputs: pack.inputs})

	require.Equal(t, exporters[0].Image, service.Image)
	require.Equal(t, exporters[0].Ports[0].Container, service.Ports[0])
	require.Equal(t, "always", service.Restart)
	require.Equal(t, fmt.Sprintf(":%d/metrics", exporters[0].Ports[0].Container), service.Scrape)

	env := stringMap(t, service.Env)
	names := sortedKeysOf(env)
	require.Equal(t, sortedKeysOf(exporters[0].Env), names)
	for _, name := range names {
		// As digests: an environment value is a DSN or a password.
		require.Equal(t, secretDigest(env[name]), secretDigest(exporters[0].Env[name]), "the exporter's %s", name)
	}

	machine := pack.bound.Roles[topology.RoleRunner][0]
	require.Equal(t, exporters[0].Cmd, mysqlArgv(t, pack.thread, service.Cmd, decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)))
}

// stringMap reads a service's environment as given: a plain dict.
func stringMap(t *testing.T, value starlark.Value) map[string]string {
	t.Helper()

	dict, ok := value.(*starlark.Dict)
	require.True(t, ok, "a dict of strings, got %s", value.Type())

	out := map[string]string{}
	for _, item := range dict.Items() {
		key, _ := starlark.AsString(item[0])
		text, _ := starlark.AsString(item[1])
		out[key] = text
	}

	return out
}

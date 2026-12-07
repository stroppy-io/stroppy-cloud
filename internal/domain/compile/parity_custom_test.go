package compile_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/dbkind"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/topology"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/schemas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The custom image of the old catalog (catalog.Custom: the tenant's Docker
// image on the db machines) against stroppy/custom@v0: the catalog's own
// example, the official postgres image, for every protocol and every script
// the old catalog gave all of them; and the shape of the old compiler's own
// test, two machines and a metrics port.
// customAddress is the package under test.
const customAddress = "stroppy/custom@v0"

// customProtocols are the protocols a custom image speaks to stroppy.
var customProtocols = []string{"pg", "mysql", "picodata", "ydb_grpc", "ydb_grpcs", "cockroach"}

// customScripts are the scripts each protocol took, as the external database's.
var customScripts = map[string][]string{
	"pg": {
		"tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline",
		"banking", "banking/inject",
	},
	"mysql": {
		"tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking",
	},
	"picodata":  {"tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"},
	"ydb_grpc":  {"tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"},
	"ydb_grpcs": {"tpcc/tx", "tpcb/tx", "tpch/tx", "tpcds", "simple", "execute_sql", "baseline", "banking"},
	"cockroach": {"tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "simple", "execute_sql", "baseline"},
}

// customExample is the catalog's example of a custom image, as the old form
// named it: the official postgres image with the login it is told to make.
func customExample(t *testing.T) map[string]any {
	t.Helper()

	var example catalog.Topology
	for _, tpl := range dbkindTopologies(t, catalog.Custom) {
		example = tpl
	}

	params := map[string]any{}
	for key, value := range example.Params {
		params[key] = value
	}

	return params
}

func dbkindTopologies(t *testing.T, kind catalog.DatabaseKind) []catalog.Topology {
	t.Helper()

	reg := schemas.New()
	cat, err := catalog.New(t.Context(), reg, reg, dbkind.Databases())
	require.NoError(t, err)
	db, ok := cat.Database(kind)
	require.True(t, ok)

	return db.Topologies
}

func TestCustomPackMatchesTheRunSpec(t *testing.T) {
	t.Parallel()

	for _, proto := range customProtocols {
		for _, script := range customScripts[proto] {
			t.Run(proto+"/"+script, func(t *testing.T) {
				t.Parallel()

				params := customExample(t)
				params["protocol"] = proto
				sameCustomLaunch(t, params, map[string]any{"runner_size": "s", "warmup": time.Duration(0), "vus": 2, "duration": 30 * time.Second},
					proto, script, scriptLaunch(t, script, 2, 30*time.Second, proto == "picodata"))
			})
		}
	}
}

// TestCustomPackMatchesTheOldTest is the launch of the old compiler's own
// test: two db machines, the image's endpoint scraped on port 9187.
func TestCustomPackMatchesTheOldTest(t *testing.T) {
	t.Parallel()

	params := customExample(t)
	params["nodes"] = 2
	params["metrics_port"] = 9187
	sameCustomLaunch(t, params,
		map[string]any{"runner_size": "s", "warmup": time.Duration(0), "vus": 2, "duration": 30 * time.Second, "nodes": 2, "metrics_port": 9187},
		"pg", "simple", scriptLaunch(t, "simple", 2, 30*time.Second, false))
}

// scriptLaunch is the old form's segment of a script on a schedule and the
// package inputs of the same launch, beyond what the test adds.
// scriptLaunch is the old form's segment of a script; on the picodata
// protocol TPC-DS is its load alone.
func scriptLaunch(t *testing.T, script string, vus int, duration time.Duration, picodata bool) string {
	t.Helper()

	workload := map[string]any{"script": script}
	switch script {
	case "tpcc/tx", "tpcc/procs", "tpcb/tx", "tpcb/procs", "tpch/tx", "tpcds":
		workload["scale_factor"] = 1
	case "execute_sql":
		workload["sql_body"] = "--= smoke\nSELECT 1;"
	}

	segment := map[string]any{
		"name": "main", "workload": workload, "run": map[string]any{"vus": vus, "duration": duration.String()},
	}
	if script == "tpcds" && picodata {
		segment["no_steps"] = []string{"validate_answers", "workload"}
	}

	raw, err := json.Marshal(segment)
	require.NoError(t, err)

	return string(raw)
}

func sameCustomLaunch(t *testing.T, params map[string]any, inputs map[string]any, proto, script, segment string) {
	t.Helper()

	key := noopTestOf(script) + "_" + proto
	if script == "execute_sql" {
		inputs["sql_body"] = "--= smoke\nSELECT 1;"
	}
	// The old schema refuses a YDB protocol without a database path; the
	// package leaves that to stroppy's own connection error.
	if proto == "ydb_grpc" || proto == "ydb_grpcs" {
		params["database"] = "/Root/stroppy"
		inputs["database"] = "/Root/stroppy"
	}

	old, pack := oldAndPackIn(t, t.Context(), customAddress, "custom@v0", catalog.Custom,
		catalog.Topology{ID: "postgres-image", Params: params},
		map[string]library.RoleSize{topology.RoleDB: {Size: "S"}, topology.RoleRunner: {Size: "S"}}, proto,
		segment, key, inputs)

	sameCustomStand(t, old, pack, params, proto)
	sameCustomClient(t, old, pack)
	sameNoopSegment(t, old, pack)
}

// sameCustomStand: as many db machines as nodes and one runner; the image on
// every db machine — environment, command, port, data directory, ready
// check, scraped endpoint, restart — and the exporter of its protocol next
// to it, after it; nothing else.
func sameCustomStand(t *testing.T, old compile.Output, pack *noopPack, params map[string]any, proto string) {
	t.Helper()

	nodes := 1
	if count, ok := params["nodes"].(int); ok {
		nodes = count
	}
	require.Len(t, pack.bound.Roles[topology.RoleDB], nodes)
	require.Len(t, pack.bound.Roles[topology.RoleRunner], 1)
	require.Len(t, pack.bound.Roles, 2)
	require.Empty(t, pack.bound.Stand.Jobs)

	sameContainers(t, old, &packStand{kind: catalog.Custom, thread: pack.thread, bound: pack.bound, inputs: pack.inputs})

	var images, exporters []spec.Container
	for _, container := range old.Spec.Containers {
		switch {
		case platformContainer(container.Image):
		case container.Kind == spec.ContainerKindDatabase:
			images = append(images, container)
		case container.Kind == spec.ContainerKindExporter:
			exporters = append(exporters, container)
		default:
			t.Fatalf("the old stand deployed %s (%s)", container.Name, container.Kind)
		}
	}
	require.Len(t, images, nodes)

	image := pack.bound.Stand.Services[0]
	require.Equal(t, "custom", image.Key)

	port, _ := params["port"].(int)
	if port == 0 {
		port = 5432
	}
	require.Equal(t, images[0].Image, image.Image)
	require.Equal(t, []int{port}, image.Ports)
	require.Equal(t, "always", image.Restart)

	machine := pack.bound.Roles[topology.RoleDB][0]
	bound := decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)
	require.Len(t, mysqlArgv(t, pack.thread, image.Cmd, bound), len(images[0].Cmd))

	env := stringMap(t, image.Env)
	require.Equal(t, sortedKeysOf(images[0].Env), sortedKeysOf(env))
	for name, value := range env {
		require.Equal(t, secretDigest(value), secretDigest(images[0].Env[name]), "the image's %s", name)
	}

	// The old stand bound the data disk's "custom" directory under the image's
	// data directory; the package mounts the same directory, named by the
	// disk's key, which the platform mounts at /data.
	dataDir, _ := params["data_dir"].(string)
	if dataDir != "" {
		require.Equal(t, map[string]string{dataDir: "data/custom"}, image.Mounts)
		require.Equal(t, []spec.Mount{{Source: "/data/custom", Target: dataDir}}, images[0].Mounts)
	}

	// The old Docker healthcheck ran a shell; the package waits for the same
	// words as a readiness argv.
	check, _ := params["healthcheck"].(string)
	ready, ok := image.Ready.(*starlark.List)
	require.True(t, ok, "the ready check is an argv, got %s", image.Ready.Type())
	words := make([]string, ready.Len())
	for i := range words {
		words[i], _ = starlark.AsString(ready.Index(i))
	}
	if check != "" {
		require.Equal(t, strings.Fields(check), words)
		require.Equal(t, []string{"CMD-SHELL", check}, images[0].Healthcheck.Cmd)
	}

	metricsPort, _ := params["metrics_port"].(int)
	if metricsPort > 0 {
		require.Equal(t, fmt.Sprintf(":%d/metrics", metricsPort), image.Scrape)
		require.Equal(t, "/metrics", images[0].Scrape)
		require.Equal(t, metricsPort, images[0].ScrapePort)
	} else {
		require.Empty(t, image.Scrape)
	}

	// The exporter of a PostgreSQL or MySQL image comes after the image, on
	// the same machines; the other protocols have none.
	if proto != "pg" && proto != "mysql" {
		require.Empty(t, exporters)
		require.Len(t, pack.bound.Stand.Services, 1)

		return
	}

	require.Len(t, exporters, nodes)
	require.Len(t, pack.bound.Stand.Services, 2)
	exporter := pack.bound.Stand.Services[1]
	require.Equal(t, "exporter", exporter.Key)
	require.Equal(t, exporters[0].Image, exporter.Image)
	require.Equal(t, exporters[0].Ports[0].Container, exporter.Ports[0])
	require.Equal(t, "always", exporter.Restart)
	require.Equal(t, fmt.Sprintf(":%d/metrics", exporters[0].Ports[0].Container), exporter.Scrape)
	require.Equal(t, []abi.Named{{Kind: "service", Key: "custom"}}, exporter.After)
	require.Equal(t, []string{images[0].Name}, exporters[0].DependsOn)

	exporterEnv := stringMap(t, exporter.Env)
	require.Equal(t, sortedKeysOf(exporters[0].Env), sortedKeysOf(exporterEnv))
	for name, value := range exporterEnv {
		require.Equal(t, secretDigest(value), secretDigest(exporters[0].Env[name]), "the exporter's %s", name)
	}
	require.Equal(t, exporters[0].Cmd, mysqlArgv(t, pack.thread, exporter.Cmd, bound))
}

// sameCustomClient: the package's URL is the old client entry — scheme,
// login, port, database and options — with the first db machine for the
// old role placeholder. As digests: the login is the tenant's.
func sameCustomClient(t *testing.T, old compile.Output, pack *noopPack) {
	t.Helper()

	engine, err := pack.thread.Load(pack.thread, customAddress+"/custom.star")
	require.NoError(t, err)
	url, err := starlark.Call(pack.thread, engine["url"], starlark.Tuple{pack.bound.St, pack.inputs}, nil)
	require.NoError(t, err)
	text, ok := starlark.AsString(url)
	require.True(t, ok, "the engine's url is a string, got %s", url.Type())

	// The old entry named the role; the package names the first db machine.
	first := pack.bound.Roles[topology.RoleDB][0].Value.IP
	require.Contains(t, text, first)

	require.Equal(t, secretDigest(placeholder.ReplaceAllString(old.ClientURL, "machine")),
		secretDigest(strings.ReplaceAll(text, first, "machine")), "the client entry")
}

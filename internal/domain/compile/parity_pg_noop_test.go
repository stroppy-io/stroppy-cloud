package compile_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/topology"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// pg-noop of the old catalog (catalog.PgNoop: the PostgreSQL-protocol
// blackhole, the official images by digest) against stroppy/pg-noop@v0: the
// server container as the old compiler wrote it, the client entry, the
// stroppy invocation for every script the catalog gave the build, and the
// recorded result, with the same container settings for io_uring.
const (
	pgNoopAddress = "stroppy/pg-noop@v0"
	pgNoopModule  = "stroppy/pg-noop@v0/pg_noop.star"

	// pgNoopLogin is the old entry: any login, the PostgreSQL user and database.
	pgNoopLogin = "postgresql://postgres@%s:%d/postgres?sslmode=disable"
)

// pgNoopScripts are the scripts of the pg protocol, and where a real report
// of each lies (stroppy 6.6.0 against a local PostgreSQL).
var pgNoopScripts = []struct{ script, key, report string }{
	{"tpcc/tx", "tpcc", filepath.Join("..", "..", "..", "pipelines", "stroppycfg", "testdata", "run-report-v4.json")},
	{"tpcc/procs", "tpcc_procs", "tpcc-procs@v0/testdata/report.json"},
	{"tpcb/tx", "tpcb", "postgres-tpcb@v0/testdata/report-tx.json"},
	{"tpcb/procs", "tpcb_procs", "postgres-tpcb@v0/testdata/report-procs.json"},
	{"tpch/tx", "tpch", "postgres-tpch@v0/testdata/report-legacy.json"},
	{"tpcds", "tpcds", "postgres-tpcds@v0/testdata/report-legacy.json"},
	{"simple", "simple", "simple@v0/testdata/report.json"},
	{"execute_sql", "execute_sql", "execute-sql@v0/testdata/report.json"},
	{"baseline", "baseline", "baseline@v0/testdata/report.json"},
	{"banking", "banking", "banking@v0/testdata/report.json"},
	{"banking/inject", "banking_inject", "banking@v0/testdata/report-inject.json"},
}

// pgNoopBuilds are the builds of the server; the first cannot answer TPC-C
// nor the simple workload's bulk INSERTs, as the old catalog says.
var pgNoopBuilds = []string{"0.2.0", "0.1.2"}

func buildRuns(script, build string) bool {
	return build != "0.1.2" || script != "tpcc/tx" && script != "tpcc/procs" && script != "simple"
}

func pgNoopReport(t *testing.T, path string) string {
	t.Helper()

	if !strings.Contains(path, "@v0") {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)

		return string(raw)
	}
	raw, err := os.ReadFile(filepath.Join(append([]string{"..", "..", "..", "packs", "stroppy"}, strings.Split(path, "/")...)...))
	require.NoError(t, err)

	return string(raw)
}

func TestPgNoopPackMatchesTheRunSpec(t *testing.T) {
	t.Parallel()

	for _, sc := range pgNoopScripts {
		for _, build := range pgNoopBuilds {
			if !buildRuns(sc.script, build) {
				continue
			}

			t.Run(sc.key+"@"+build, func(t *testing.T) {
				t.Parallel()

				workload := map[string]any{"script": sc.script}
				if sc.script != "simple" && sc.script != "execute_sql" && sc.script != "banking" && sc.script != "banking/inject" && sc.script != "baseline" {
					workload["scale_factor"] = 1
				}
				inputs := launch(4, 30*time.Second, map[string]any{"workers": 4, "port": 6432, "version": build})
				if sc.script == "execute_sql" {
					workload = map[string]any{"script": sc.script, "sql_body": "--= probe\nSELECT 1;"}
					inputs["sql_body"] = "--= probe\nSELECT 1;"
				}
				if sc.script == "banking" || sc.script == "banking/inject" {
					workload = map[string]any{"script": sc.script, "accounts": 100}
					inputs["accounts"] = 100
				}
				if sc.script == "baseline" {
					workload = map[string]any{"script": sc.script, "rows": 10000}
					inputs["rows"] = 10000
				}
				raw, err := json.Marshal(workload)
				require.NoError(t, err)
				samePgNoop(t, catalog.Topology{ID: "single", Params: map[string]any{"version": build, "workers": 4, "port": 6432}},
					oldSegment(t, string(raw), `{"vus":4,"duration":"30s"}`), sc.key, inputs, pgNoopReport(t, sc.report))
			})
		}
	}

	// The defaults: no worker count named, the PostgreSQL port.
	t.Run("defaults", func(t *testing.T) {
		t.Parallel()

		samePgNoop(t, catalog.Topology{ID: "single", Params: map[string]any{"version": "0.2.0"}},
			oldSegment(t, `{"script":"tpcb/tx","scale_factor":1}`, `{"vus":1,"duration":"30s"}`), "tpcb",
			launch(1, 30*time.Second, nil), pgNoopReport(t, "postgres-tpcb@v0/testdata/report-tx.json"))
	})
}

// TestPgNoopPackMatchesRecordedRuns replays the pg-noop RunSpecs a live YC
// run accepted (pipelines/live/tests/pg_noop/**): build 0.1.2, execute_sql.
func TestPgNoopPackMatchesRecordedRuns(t *testing.T) {
	t.Parallel()

	paths, err := filepath.Glob(filepath.Join("..", "..", "..", "pipelines", "live", "tests", "pg_noop", "*/*/*/*/runs/*/input.json"))
	require.NoError(t, err)
	require.NotEmpty(t, paths, "no recorded pg-noop runs")

	seen := map[string]bool{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)

		var input struct {
			Machines []struct {
				Role  string `json:"role"`
				Image string `json:"image"`
			} `json:"machines"`
			Containers []struct {
				Name  string            `json:"name"`
				Image string            `json:"image"`
				Env   map[string]string `json:"env"`
			} `json:"containers"`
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

		var server struct{ Image string }
		for _, container := range input.Containers {
			if strings.HasSuffix(container.Name, "-pg-noop") {
				server.Image = container.Image
			}
		}
		require.NotEmpty(t, server.Image, path)
		version := "0.2.0"
		if strings.Contains(server.Image, "c35aea48") {
			version = "0.1.2"
		}
		var seg spec.Segment
		require.NoError(t, json.Unmarshal(input.Workload.Segments[0], &seg))

		t.Run(version+"_"+seg.Workload.Script+"_"+strings.ReplaceAll(seg.Run.Duration.Std().String(), "m0s", "m"), func(t *testing.T) {
			t.Parallel()

			inputs := map[string]any{
				"runner_size": "s", "warmup": seg.Warmup.Std(), "vus": seg.Run.VUs, "duration": seg.Run.Duration.Std(),
				"version": version, "port": 5432,
			}
			if body, ok := seg.Workload.Params["sql_body"]; ok {
				inputs["sql_body"] = body
			}
			samePgNoop(t, catalog.Topology{ID: "single", Params: map[string]any{"version": version}}, segment,
				noopTestOf(seg.Workload.Script), inputs, pgNoopReport(t, "execute-sql@v0/testdata/report.json"))
		})
	}
}

func samePgNoop(t *testing.T, topo catalog.Topology, segment, key string, inputs map[string]any, report string) {
	t.Helper()

	old, pack := oldAndPackWith(t, t.Context(), pgNoopAddress, "pg-noop@v0", catalog.PgNoop, topo, nil, "pg", segment, key, inputs, report)
	module, err := pack.thread.Load(pack.thread, pgNoopModule)
	require.NoError(t, err)
	stand := &packStand{kind: catalog.PgNoop, thread: pack.thread, bound: pack.bound, inputs: pack.inputs}

	// One server machine with no storage beyond the old preset's floor, and
	// nothing else on the stand.
	require.Len(t, pack.bound.Roles, 2)
	require.Len(t, pack.bound.Roles[topology.RoleDB], 1)
	require.Len(t, pack.bound.Roles[topology.RoleRunner], 1)
	require.Empty(t, pack.bound.Stand.Jobs)
	require.Len(t, pack.bound.Stand.Services, 1)
	server := pack.bound.Stand.Services[0]
	require.Equal(t, "pg_noop", server.Key)
	require.Equal(t, topology.RoleDB, server.On.Role.Key)
	sameContainers(t, old, stand)

	var oldServer spec.Container
	for _, container := range old.Spec.Containers {
		if container.Kind == spec.ContainerKindDatabase {
			oldServer = container
		}
	}
	require.Equal(t, oldServer.Image, server.Image, "the official image by digest")
	require.Equal(t, oldServer.Ports[0].Container, server.Ports[0])
	require.Equal(t, "always", server.Restart)
	require.Equal(t, "CMD-SHELL", oldServer.Healthcheck.Cmd[0])
	ready, ok := server.Ready.(*starlark.List)
	require.True(t, ok, "the ready check is an argv, got %s", server.Ready.Type())
	words := make([]string, ready.Len())
	for i := range words {
		words[i], _ = starlark.AsString(ready.Index(i))
	}
	require.Equal(t, strings.Fields(oldServer.Healthcheck.Cmd[1]), words, "the readiness argv is the old healthcheck's command")

	// The settings the server is told: host, port, and a worker count only
	// when one is named.
	env := stringMap(t, server.Env)
	require.Equal(t, oldServer.Env, env)
	require.Equal(t, "0.0.0.0", env["PGNOOP_HOST"])
	require.Contains(t, env, "PGNOOP_PORT")

	require.Equal(t, oldServer.SecurityOpt, server.SecurityOpt)
	require.Equal(t, oldServer.Ulimits, server.Ulimits)

	// The client entry: any login, the PostgreSQL user and database, the port.
	url, err := starlark.Call(pack.thread, module["url"], starlark.Tuple{pack.bound.St, pack.inputs}, nil)
	require.NoError(t, err)
	text, ok := starlark.AsString(url)
	require.True(t, ok)
	port := topo.Params["port"]
	if port == nil {
		port = 5432
	}
	first := pack.bound.Roles[topology.RoleDB][0].Value.IP
	require.Contains(t, text, first)
	require.Equal(t, secretDigest(fmt.Sprintf(pgNoopLogin, first, port)), secretDigest(text), "the client entry")

	sameStroppyConfig(t, old, pack, nil)
	sameHeadline(t, []byte(report), pack, nil, []string{"qphh"})
}

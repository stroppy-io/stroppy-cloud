package compile_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"gopkg.in/yaml.v3"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compile"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/topology"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/stroppycfg"
)

func distributedEngines() map[catalog.DatabaseKind]engine {
	return map[catalog.DatabaseKind]engine{
		catalog.Cockroach: {
			address: "stroppy/cockroach@v0", export: "cockroach", version: "0.1.0",
			inputs: []string{"version", "nodes", "haproxy", "init_sql", "tuning"},
		},
		catalog.YDB: {
			address: "stroppy/ydb@v0", export: "ydb", version: "0.1.0",
			inputs: []string{
				"version", "tuning", "fault_tolerance", "storage_nodes", "database_nodes",
				"pdisks_per_node", "disk_type", "storage_groups", "auto_size_pdisks", "database_path",
			},
		},
		catalog.Picodata: {address: "stroppy/picodata@v0", export: "picodata", version: "0.1.0", inputs: []string{"tuning", "version", "nodes", "replication_factor", "haproxy", "instances_per_machine", "memtx_memory_mb", "sql_vdbe_opcode_max", "default_bucket_count", "tiers"}},
	}
}

func TestCockroachStockPackMatchesTheRunSpec(t *testing.T) {
	t.Parallel()

	cases := append(everyVersion(t, t.Context(), catalog.Cockroach, topologies(t, t.Context(), catalog.Cockroach)), catalog.Topology{ID: "five-with-init", Params: map[string]any{
		"version": "24.1", "nodes": 5, "haproxy": 2, "init_sql": "CREATE TABLE receipt (id INT PRIMARY KEY);",
	}})
	cases = append(cases, catalog.Topology{ID: "single-auto", Params: map[string]any{"version": "25.4", "nodes": 1, "tuning": "auto"}}, catalog.Topology{ID: "cluster-auto", Params: map[string]any{"version": "25.4", "nodes": 3, "haproxy": 1, "tuning": "auto"}})
	for _, topo := range cases {
		t.Run(topo.ID, func(t *testing.T) {
			t.Parallel()

			old, derived, estimate, pack := stockDistributedStand(t, catalog.Cockroach, topo)
			sameMachines(t, old, derived, estimate, pack)
			sameDistributedStand(t, old, pack)
		})
	}
}

func TestYDBStockPackMatchesTheRunSpec(t *testing.T) {
	t.Parallel()

	cases := everyVersion(t, t.Context(), catalog.YDB, topologies(t, t.Context(), catalog.YDB))
	cases = append(cases,
		catalog.Topology{ID: "single-auto", Params: map[string]any{"tuning": "auto"}},
		catalog.Topology{ID: "block-4-2", Params: map[string]any{
			"version": "25.4", "fault_tolerance": "block-4-2", "storage_nodes": 8,
			"database_nodes": 2, "pdisks_per_node": 2, "disk_type": "NVME", "storage_groups": 2,
			"auto_size_pdisks": false, "database_path": "/Root/testdb",
		}},
		catalog.Topology{ID: "mirror-3-dc", Params: map[string]any{
			"version": "26.2", "fault_tolerance": "mirror-3-dc", "storage_nodes": 9, "database_nodes": 3, "pdisks_per_node": 3,
		}},
		catalog.Topology{ID: "rotational", Params: map[string]any{"disk_type": "HDD"}},
	)
	for _, topo := range cases {
		t.Run(topo.ID, func(t *testing.T) {
			t.Parallel()

			old, derived, estimate, pack := stockDistributedStand(t, catalog.YDB, topo)
			volume := library.DataDiskGB(derived.Plan, topology.RoleDB, estimate)
			sameYDBDisks(t, old, pack, derived.Plan, float64(volume))
			sameDistributedStand(t, old, pack)
		})
	}
}

func TestPicodataStockMatchesTheRunSpec(t *testing.T) {
	t.Parallel()
	for _, topo := range everyVersion(t, t.Context(), catalog.Picodata, topologies(t, t.Context(), catalog.Picodata)) {
		t.Run(topo.ID, func(t *testing.T) {
			t.Parallel()
			legacyTopology := topo
			legacyTopology.Params = maps.Clone(topo.Params)
			legacyTopology.Params["tuning"] = "stock"
			old, _, estimate := oldStand(t, t.Context(), catalog.Picodata, legacyTopology)
			packTopology := topo
			packTopology.Params = map[string]any{"version": topo.Params["version"], "tuning": "stock"}
			nodes, replicas, proxies := 1, 1, 0
			if strings.HasPrefix(topo.ID, "three-node") {
				nodes, replicas, proxies = 3, 3, 1
			}
			pack := newPackStandWith(t, t.Context(), catalog.Picodata, packTopology, old.Spec.RunID, map[string]any{
				"data_gb": estimate.RecommendedGB, "vus": 8, "nodes": nodes, "replication_factor": replicas, "haproxy": proxies,
			})
			require.Len(t, pack.bound.Roles["db"], nodes)
			require.Len(t, pack.bound.Roles["runner"], 1)
			database := pack.bound.Stand.Service("picodata")
			require.NotNil(t, database)
			legacy := containerNamed(t, old, "db-1-picodata")
			require.Equal(t, legacy.Image, database.Image)
			require.Equal(t, legacy.Restart, database.Restart)
			require.Equal(t, legacy.Healthcheck.Cmd, mppStrings(t, database.Ready))
			if proxies > 0 {
				proxy := pack.bound.Stand.Service("haproxy")
				require.NotNil(t, proxy)
				require.Equal(t, containerNamed(t, old, "proxy-1-haproxy").Image, proxy.Image)
			}
			sameClientEntry(t, old, pack)
		})
	}
}

func TestDistributedPacksRefuseBeforeBinding(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		kind   catalog.DatabaseKind
		inputs map[string]any
		why    string
	}{
		{"cockroach-even", catalog.Cockroach, map[string]any{"nodes": 2}, "odd number of nodes"},
		{"ydb-block-4-2-too-few-nodes", catalog.YDB, map[string]any{"fault_tolerance": "block-4-2", "storage_nodes": 7}, "at least eight storage nodes"},
		{"ydb-none-too-many-nodes", catalog.YDB, map[string]any{"storage_nodes": 2}, "one storage node"},
		{"ydb-mirror-3-dc", catalog.YDB, map[string]any{"fault_tolerance": "mirror-3-dc", "storage_nodes": 10}, "divisible by three"},
		{"ydb-managed", catalog.YDB, map[string]any{"version": "managed"}, "provider provisioning and IAM"},
		{"picodata-tier-unknown-field", catalog.Picodata, map[string]any{"tiers": []any{map[string]any{"name": "default", "shards": 4}}}, "unknown field shards"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			closure, pkg := parityClosure(t, t.Context(), tc.kind)
			h := host.New(nil, host.DefaultLimits(), nil)
			_, err := h.Load(t.Context(), closure, pkg, "x", tc.inputs)
			require.ErrorContains(t, err, tc.why)
		})
	}
}

func stockDistributedStand(t *testing.T, kind catalog.DatabaseKind, topo catalog.Topology) (compile.Output, library.DatabaseDerived, spec.DatasetEstimate, *packStand) {
	t.Helper()

	params := map[string]any{}
	maps.Copy(params, topo.Params)
	if _, ok := params["tuning"]; !ok {
		params["tuning"] = "stock"
	}
	topo.Params = params
	old, derived, estimate := oldStand(t, t.Context(), kind, topo)
	var segment spec.Segment
	require.NoError(t, json.Unmarshal(old.Spec.Workload.Segments[0], &segment))
	pack := newPackStandWith(t, t.Context(), kind, topo, old.Spec.RunID, map[string]any{
		"data_gb": estimate.RecommendedGB, "vus": 8, "raw_data_gb": estimate.DataGB, "segment_bound_s": int(stroppycfg.SegmentBound(segment).Seconds()),
	})
	if kind == catalog.YDB {
		placed, err := bind.NewMachines(&spec.PackRun{Provider: old.Spec.Provider, Machines: spec.MachineDefaults{DiskType: spec.YandexDiskSSD, Zone: "ru-central1-a"}}, pack.bound)
		require.NoError(t, err)
		placements := map[string]string{}
		for _, machine := range placed {
			placements[machine.Name] = machine.Location
		}
		for _, machine := range old.Spec.Machines {
			roleKey := packRole(machine.Role)
			item := pack.bound.Roles[roleKey][machineIndex(t, machine.Name)-1]
			require.Equal(t, machine.Location, placements[item.Name], machine.Name)
			item.Value.CPU = machine.CPU
			item.Value.RAMGB = float64(machine.MemoryGB)
		}
		pack.bound.RefreshStand()
	}

	return old, derived, estimate, pack
}

func sameYDBDisks(t *testing.T, old compile.Output, pack *packStand, plan topology.Plan, dataGB float64) {
	t.Helper()

	counts := map[string]int{}
	for _, m := range old.Spec.Machines {
		if m.Role == topology.RoleRunner {
			counts[packRole(m.Role)]++
			continue
		}
		packed := pack.bound.Roles[packRole(m.Role)]
		require.GreaterOrEqual(t, len(packed), machineIndex(t, m.Name))
		machine := packed[machineIndex(t, m.Name)-1]
		counts[packRole(m.Role)]++

		floor := plan.Requirements[m.Role].DiskGB
		want := floor
		if m.Role == topology.RoleDB {
			want = max(dataGB, floor)
		}
		require.InDelta(t, want, machine.Disks["data"], 0, m.Name)
	}
	for role, machines := range pack.bound.Roles {
		require.Len(t, machines, counts[role], role)
	}
}

func sameDistributedStand(t *testing.T, old compile.Output, pack *packStand) {
	t.Helper()

	resolver := mysqlResolver{pack: pack}
	defer decl.WithResolver(pack.thread, resolver)()
	sameContainers(t, old, pack)
	for _, ct := range old.Spec.Containers {
		switch {
		case platformContainer(ct.Image):
		case ct.Kind == spec.ContainerKindDatabase || ct.Kind == spec.ContainerKindProxy:
			sameDistributedService(t, old, resolver, ct)
		case ct.Kind == spec.ContainerKindAddon:
			sameDistributedInit(t, old, resolver, ct)
		default:
			t.Fatalf("unexpected legacy container: %s", ct.Name)
		}
	}

	sameDistributedClient(t, old, resolver)
}

func sameDistributedService(t *testing.T, old compile.Output, resolver mysqlResolver, ct spec.Container) {
	t.Helper()

	pack := resolver.pack
	index := slices.IndexFunc(pack.bound.Stand.Services, func(svc *abi.Service) bool {
		return svc.Image == ct.Image && svc.On.Role.Key == packRole(ct.Role)
	})
	require.NotEqual(t, -1, index, ct.Name)
	svc := pack.bound.Stand.Services[index]
	machines := resolver.machines(svc.On)
	index = slices.IndexFunc(machines, func(machine *bind.Machine) bool { return legacyMySQLMachine(machine) == ct.Machine })
	require.NotEqual(t, -1, index, ct.Name)
	m := mysqlMachineAtLegacySize(t, old, ct.Machine, machines[index])

	if pack.kind == catalog.YDB {
		sameYDBCommand(t, old, resolver, ct, svc, m)
	} else {
		require.True(t, slices.Equal(ct.Entrypoint, svc.Entrypoint), "%s entrypoint: got %q, want %q", ct.Name, svc.Entrypoint, ct.Entrypoint)
		require.Equal(t, renderDistributedArgv(resolver, ct.Cmd), mysqlArgv(t, pack.thread, svc.Cmd, m), ct.Name)
	}
	require.Equal(t, renderDistributedArgv(resolver, ct.Healthcheck.Cmd), mysqlArgv(t, pack.thread, svc.Ready, m), ct.Name)
	require.Equal(t, ct.Restart, svc.Restart, ct.Name)
	require.True(t, maps.Equal(ct.Ulimits, svc.Ulimits), "%s ulimits", ct.Name)
	require.Equal(t, distributedScrape(old, ct), svc.Scrape, ct.Name)
	for _, mount := range ct.Mounts {
		require.Equal(t, strings.TrimPrefix(mount.Source, "/"), svc.Mounts[mount.Target], ct.Name)
	}
	sameDistributedFiles(t, resolver, ct, fileContents(pack.thread, svc.Files, m))

	after := svc.After
	if ct.Kind == spec.ContainerKindProxy {
		// The pack waits for the init job too; its dependencies are the legacy proxy's direct dependencies.
		require.Len(t, pack.bound.Stand.Jobs, 1)
		init := pack.bound.Stand.Jobs[0]
		require.Equal(t, []abi.Named{{Kind: "job", Key: init.Key}}, after)
		after = init.After
	}
	sameDistributedOrder(t, old, resolver, after, ct)
}

func sameYDBCommand(t *testing.T, old compile.Output, resolver mysqlResolver, ct spec.Container, svc *abi.Service, m starlark.Value) {
	t.Helper()

	prep := ydbHostPrep(t, old, ct.Machine)
	prep = strings.TrimPrefix(prep, "mkdir -p /data/ydb\n")
	prep = strings.ReplaceAll(prep, "/data/ydb", "/ydb_data")
	want := append([]string{"-ec", prep + `exec /ydbd "$@"`, "--"}, renderDistributedArgv(resolver, ct.Cmd)...)
	require.Equal(t, []string{"/bin/sh"}, svc.Entrypoint)
	require.Equal(t, []string{"/ydbd"}, ct.Entrypoint)
	require.Equal(t, want, mysqlArgv(t, resolver.pack.thread, svc.Cmd, m), ct.Name)
}

func ydbHostPrep(t *testing.T, old compile.Output, machine string) string {
	t.Helper()

	for _, script := range old.Spec.HostPrep {
		if script.Machine == machine && strings.Contains(script.Content, "truncate") ||
			script.Machine == "" && script.Role == topology.RoleDBCompute && strings.HasPrefix(machine, "db-compute-") {
			return script.Content
		}
	}
	t.Fatalf("no YDB disk preparation for %s", machine)

	return ""
}

func distributedScrape(old compile.Output, ct spec.Container) string {
	for _, target := range old.Spec.Scrapes {
		if target.Job == ct.Name {
			return strings.TrimPrefix(target.URL, "http://127.0.0.1")
		}
	}
	if ct.ScrapePort != 0 {
		return ":" + strconv.Itoa(ct.ScrapePort) + ct.Scrape
	}

	return ct.Scrape
}

func sameDistributedInit(t *testing.T, old compile.Output, resolver mysqlResolver, ct spec.Container) {
	t.Helper()

	pack := resolver.pack
	require.Len(t, pack.bound.Stand.Jobs, 1)
	init := pack.bound.Stand.Jobs[0]
	require.Equal(t, ct.Entrypoint, init.Entrypoint)
	selected := resolver.machines(init.On)
	require.Len(t, selected, 1)
	require.Equal(t, ct.Machine, legacyMySQLMachine(selected[0]))
	m := mysqlMachineAtLegacySize(t, old, ct.Machine, selected[0])
	want, _, _ := strings.Cut(ct.Cmd[1], "touch /tmp/stroppy-init-done")
	require.Equal(t, []string{"-c", resolver.render(want)}, mysqlArgv(t, pack.thread, init.Cmd, m))
	sameDistributedFiles(t, resolver, ct, fileContents(pack.thread, init.Files, m))
	sameDistributedOrder(t, old, resolver, init.After, ct)
}

func sameDistributedOrder(t *testing.T, old compile.Output, resolver mysqlResolver, after []abi.Named, ct spec.Container) {
	t.Helper()

	stand := resolver.pack.bound.Stand
	var dependencies []string
	for _, dep := range after {
		for _, job := range stand.Jobs {
			if job.Key == dep.Key {
				dependencies = append(dependencies, legacyMySQLMachine(resolver.machines(job.On)[0])+"-init")
			}
		}
		for _, svc := range stand.Services {
			if svc.Key == dep.Key {
				dependencies = append(dependencies, distributedServiceContainers(old, resolver, svc)...)
			}
		}
	}
	require.ElementsMatch(t, ct.DependsOn, dependencies, ct.Name)
}

func distributedServiceContainers(old compile.Output, resolver mysqlResolver, svc *abi.Service) []string {
	var names []string
	for _, machine := range resolver.machines(svc.On) {
		for _, candidate := range old.Spec.Containers {
			if candidate.Machine == legacyMySQLMachine(machine) && candidate.Image == svc.Image && candidate.Kind == spec.ContainerKindDatabase {
				names = append(names, candidate.Name)
			}
		}
	}

	return names
}

func sameDistributedFiles(t *testing.T, resolver mysqlResolver, ct spec.Container, files map[string]string) {
	t.Helper()

	for _, f := range ct.Files {
		want := resolver.render(f.Content)
		switch {
		case resolver.pack.kind == catalog.YDB:
			var legacy, packed map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(want), &legacy))
			require.NoError(t, yaml.Unmarshal([]byte(files[f.Path]), &packed))
			require.Equal(t, legacy, packed, ct.Name)
		case ct.Kind == spec.ContainerKindProxy:
			require.Equal(t, mysqlConfigLines(want), mysqlConfigLines(files[f.Path]), ct.Name)
		default:
			require.Equal(t, want, files[f.Path], f.Path)
		}
	}
}

func sameDistributedClient(t *testing.T, old compile.Output, resolver mysqlResolver) {
	t.Helper()

	pack := resolver.pack
	switch engine := pack.engine[engines[pack.kind].export].(type) {
	case starlark.HasAttrs:
		driver, err := engine.Attr("driver")
		require.NoError(t, err)
		require.Equal(t, starlark.String(old.Spec.Workload.DriverType), driver)
		url, err := engine.Attr("url")
		require.NoError(t, err)
		entry, err := starlark.Call(pack.thread, url, starlark.Tuple{pack.bound.St, pack.inputs}, nil)
		require.NoError(t, err)
		raw, ok := starlark.AsString(entry)
		require.True(t, ok)
		require.Equal(t, resolver.render(old.ClientURL), raw)
	default:
		t.Fatal("engine export has no attributes")
	}
}

func renderDistributedArgv(resolver mysqlResolver, argv []string) []string {
	var out []string
	for _, arg := range argv {
		out = append(out, resolver.render(arg))
	}

	return out
}

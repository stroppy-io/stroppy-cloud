package compile_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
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
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	pipelinespec "github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// engine is an engine pack of the parity harness: its address, the name it
// exports, the version its dependents name, and the inputs the old launch
// form gave it.
type engine struct {
	address, export, version string
	inputs                   []string
}

// engines are the kinds the harness stands, by catalog kind.
var engines = parityEngines()

func parityEngines() map[catalog.DatabaseKind]engine {
	all := map[catalog.DatabaseKind]engine{
		catalog.Postgres: {
			address: "stroppy/postgres@v0", export: "postgres", version: "0.7.0",
			inputs: []string{"version", "replicas", "sync_replicas", "ha", "etcd_nodes", "haproxy", "pgbouncer", "locale", "init_sql", "tuning"},
		},
		catalog.OrioleDB: {
			address: "stroppy/orioledb@v0", export: "orioledb", version: "0.1.0",
			inputs: []string{"image_tag", "replicas", "haproxy", "main_buffers_mb", "initdb_locale", "default_table_access_method", "init_sql", "tuning"},
		},
	}
	maps.Copy(all, mysqlEngines())
	maps.Copy(all, mppEngines())
	maps.Copy(all, distributedEngines())
	return all
}

// parityModule is the test an engine pack runs through: the stand is the
// engine's, sized and tuned for the workload the old compiler was given.
func parityModule(kind catalog.DatabaseKind) string {
	return strings.NewReplacer("ADDRESS", engines[kind].address, "EXPORT", engines[kind].export).Replace(module)
}

const module = `
load("ADDRESS/EXPORT.star", "EXPORT")
data_gb = input.int("data_gb", min = 0, default = 3)
vus = input.int("vus", min = 1, default = 8)
raw_data_gb = input.float("raw_data_gb", min = 0, default = 0)
segment_bound_s = input.int("segment_bound_s", min = 0, default = 1800)
profile = input.choice("profile", ["oltp", "analytics"], default = "oltp")
s_run = step("run", expected = seconds(1))
m = measure("m", unit = "ms", better = "lower")
def stand(i, env):
    runner = role("runner", size = "s", generator = True)
    workload = struct(runner = runner, data_gb = i.data_gb, vus = i.vus, load_workers = i.vus, raw_data_gb = i.raw_data_gb, segment_bound_s = i.segment_bound_s, analytics = i.profile == "analytics", longest_step_s = 1800)
    return EXPORT.stand(i, env, workload) + [runner]
def run(ctx, i, st):
    ctx.step(s_run)
x = test("x", inputs = EXPORT.inputs + [data_gb, vus, profile, raw_data_gb, segment_bound_s], stand = stand,
         steps = [s_run], measures = [m], run = run)
`

// fileLines are the lines a stand's files carry, whoever wrote them: every
// file of the old stand whose path contains the key has each line, and the
// pack's file at the same path has it too.
var fileLines = map[string][]string{
	"/etc/stroppy/postgresql.conf": {"listen_addresses = '*'"},
	"/etc/stroppy/pg_hba.conf":     {"host replication replicator 0.0.0.0/0 scram-sha-256"},
	"/docker-entrypoint-initdb.d/00-stroppy.sql": {
		"CREATE ROLE replicator WITH REPLICATION LOGIN PASSWORD 'stroppy_replication'",
	},
	"/usr/local/etc/haproxy/haproxy.cfg": {":5000"},
	"/etc/pgbouncer/pgbouncer.ini":       {"listen_port = 6432", "pool_mode = transaction"},
	"/etc/stroppy/etcd.yml":              {"initial-cluster-state"},
	"/etc/stroppy/orioledb-queries.yaml": {"orioledb_pages"},
	"/etc/stroppy/patroni.yml":           {"restapi:", "0.0.0.0:8008", "etcd3:"},
}

// placeholder is the old compiler's machine in a client URL: ${ip:role:db}.
var placeholder = regexp.MustCompile(`\$\{ip[^}]*\}`)

// entry is a client URL without its machine: scheme, login, port, database
// and options — the parts that make the entry what it is.
func entry(t *testing.T, raw string) string {
	t.Helper()

	parsed, err := url.Parse(placeholder.ReplaceAllString(raw, "machine"))
	require.NoError(t, err, "the client URL parses: %s", raw)

	return parsed.Scheme + "://" + parsed.User.String() + "@<host>:" + parsed.Port() + parsed.Path + "?" + parsed.RawQuery
}

// The PostgreSQL topologies of the catalog, as the engine pack declares
// them, stand where the old compiler's RunSpec stood: the same roles with
// as many machines, the same data volume, the same containers — image,
// ports, mounts, files, environment — on the same machines, the same
// client entry, the same auto tuning and the same huge pages. What
// differs is written down here, as a checked relation.
func TestPacksMatchTheRunSpec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	for _, kind := range []catalog.DatabaseKind{catalog.Postgres, catalog.OrioleDB} {
		for _, topo := range everyVersion(t, ctx, kind, topologies(t, ctx, kind)) {
			t.Run(string(kind)+"/"+topo.ID, func(t *testing.T) {
				t.Parallel()

				old, derived, estimate := oldStand(t, ctx, kind, topo)
				pack := newPackStand(t, ctx, kind, topo, old, derived, estimate)

				sameMachines(t, old, derived, estimate, pack)
				sameContainers(t, old, pack)
				sameFiles(t, old, pack)
				sameClientEntry(t, old, pack)
				sameTuning(t, old, pack)
			})
		}
	}
}

// topologies is the catalog's list for a kind.
func topologies(t *testing.T, ctx context.Context, kind catalog.DatabaseKind) []catalog.Topology {
	t.Helper()

	reg := schemas.New()
	cat, err := catalog.New(ctx, reg, reg, dbkind.Databases())
	require.NoError(t, err)

	db, ok := cat.Database(kind)
	require.True(t, ok)

	return db.Topologies
}

// parityTexts is a text for every key the parity module passes on: the
// engine's inputs, its own three inputs, its step, measure and test.
func parityTexts(kind catalog.DatabaseKind) map[string]string {
	keys := []string{"inputs.data_gb", "inputs.vus", "inputs.profile", "inputs.raw_data_gb", "inputs.segment_bound_s", "steps.run", "measures.m", "tests.x", "roles.runner"}
	for _, key := range engines[kind].inputs {
		keys = append(keys, "inputs."+key)
	}

	out := map[string]string{}
	for _, key := range keys {
		out[key] = key
	}

	return out
}

// platformContainer tells a container the platform itself runs on every
// machine whatever the package declares: the node exporter is telemetry's
// (design §14), not the stand's.
func platformContainer(image string) bool { return strings.Contains(image, "node-exporter") }

// oldStand is the old compiler's run of a topology: the Output, the derived
// plan, and the data set of the workload it was compiled for.
func oldStand(t *testing.T, ctx context.Context, kind catalog.DatabaseKind, topo catalog.Topology) (compile.Output, library.DatabaseDerived, pipelinespec.DatasetEstimate) {
	t.Helper()

	return oldStandWith(t, ctx, kind, topo, []json.RawMessage{json.RawMessage(`{"name":"main","workload":{"script":"tpcc/tx","scale_factor":1},"run":{"vus":8,"duration":"1m"}}`)}, nil)
}

func oldStandWith(t *testing.T, ctx context.Context, kind catalog.DatabaseKind, topo catalog.Topology, segments []json.RawMessage, sizes map[string]library.RoleSize) (compile.Output, library.DatabaseDerived, pipelinespec.DatasetEstimate) {
	t.Helper()

	reg := schemas.New()
	cat, err := catalog.New(ctx, reg, reg, dbkind.Databases())
	require.NoError(t, err)

	lib := library.NewService(nil, reg, cat, nil, nil, nil)
	provider, _ := cat.Provider("yandex")
	db, ok := cat.Database(kind)
	require.True(t, ok)

	dbVersion := defaultVersion(db)
	dbParams := maps.Clone(topo.Params)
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

	dspec, derived, err := lib.DeriveDatabase(ctx, library.DatabaseSpec{
		Kind: kind, Version: dbVersion, Params: params,
	})
	require.NoError(t, err)

	wspec, baked, _, err := lib.DeriveWorkload(ctx, library.WorkloadSpec{
		StroppyVersion: catalog.StroppyRelease, Protocol: db.Protocols[0],
		Segments: segments,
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
		ProviderSettings:  json.RawMessage(`{"cloud_id":"b1glku4lgd6gabcdefgh","folder_id":"b1gia87mbaomkfvsleds","zone":"ru-central1-a","network":{"kind":"create"}}`),
		CredentialsSecret: "provider-x", ProviderConfigName: "t-acme", Keep: time.Hour, Catalog: cat,
	})
	require.NoError(t, err)

	return out, derived, pipelinespec.EstimateDataset(wspec.Segments)
}

// packStand is the engine pack's stand of a topology, loaded and bound as a
// run binds it, with the module of the engine at hand.
type packStand struct {
	kind   catalog.DatabaseKind
	thread *starlark.Thread
	bound  *bind.Bound
	engine starlark.StringDict
	inputs starlark.Value
}

// newPackStand loads the engine pack with the parity module and binds the
// stand for the topology's inputs and the old run's data volume.
func newPackStand(t *testing.T, ctx context.Context, kind catalog.DatabaseKind, topo catalog.Topology, old compile.Output, derived library.DatabaseDerived, estimate pipelinespec.DatasetEstimate) *packStand {
	t.Helper()

	return newPackStandWith(t, ctx, kind, topo, old.Spec.RunID, map[string]any{"data_gb": library.DataDiskGB(derived.Plan, topology.RoleDB, estimate), "vus": 8, "profile": "oltp"})
}

func newPackStandWith(t *testing.T, ctx context.Context, kind catalog.DatabaseKind, topo catalog.Topology, runID string, overrides map[string]any) *packStand {
	t.Helper()

	closure, pkg := parityClosure(t, ctx, kind)
	values := map[string]any{}
	for key, value := range topo.Params {
		// The old form chose etcd's size among numbers; a pack chooses among texts.
		if key == "etcd_nodes" {
			value = fmt.Sprint(value)
		}

		values[key] = value
	}

	maps.Copy(values, overrides)

	h := host.New(nil, host.DefaultLimits(), nil)
	evaluated, err := h.Evaluate(ctx, closure, pkg)
	require.NoError(t, err)

	// Log publication diagnostics separately; loading the test fails only on errors.
	for _, diag := range evaluated.Diagnostics {
		if diag.Severity == "error" {
			t.Logf("the parity module's own diagnostic: %s", diag)
		}
	}

	loaded, err := h.Load(ctx, closure, pkg, "x", values)
	require.NoError(t, err)
	t.Cleanup(loaded.Stop)

	bound, err := bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs, bind.Profile{
		RunID: runID, Provider: "yandex", Name: "parity", Region: "ru-central1-a", DiskClasses: map[string]string{"ssd": "network-ssd"},
	}, pipelinespec.DefaultLineup(), nil, pipelinespec.Binding{}, 100)
	require.NoError(t, err)

	// The machines are bound; the harness gives each its address, as the
	// platform does once the machine runs.
	for index, machine := range bound.All {
		machine.Value.IP = fmt.Sprintf("10.0.0.%d", index+1)
	}

	bound.RefreshStand()

	engineModule, err := loaded.Thread.Load(loaded.Thread, engines[kind].address+"/"+engines[kind].export+".star")
	require.NoError(t, err)

	return &packStand{kind: kind, thread: loaded.Thread, bound: bound, engine: engineModule, inputs: loaded.Inputs}
}

func parityClosure(t *testing.T, ctx context.Context, kind catalog.DatabaseKind) (host.Closure, version.Module) {
	t.Helper()

	root := filepath.Join("..", "..", "..", "packs")
	engine, err := version.ParseModule(engines[kind].address)
	require.NoError(t, err)

	files, err := resolve.ReadDir(filepath.Join(root, strings.ReplaceAll(engines[kind].address, "/", string(filepath.Separator))))
	require.NoError(t, err)

	resolved, err := resolve.Resolve(ctx, resolve.DirSource{Root: root}, engine, files, nil)
	require.NoError(t, err)

	pkg, err := version.ParseModule("acme/parity@v0")
	require.NoError(t, err)

	ver, err := version.Parse("0.1.0")
	require.NoError(t, err)

	// A test owes a text for every key it passes on, the engine's inputs
	// included: the harness carries a text for each, in both languages.
	texts, err := json.Marshal(parityTexts(kind))
	require.NoError(t, err)

	module := map[string]host.File{}
	for name, content := range map[string]string{
		"pack.star": fmt.Sprintf(`pack(name = "acme/parity", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "0.12.0", %q: %q}, exports = ["x.star"], locales = "locales")`,
			engines[kind].address, engines[kind].version),
		"x.star": parityModule(kind), "locales/en.json": string(texts), "locales/ru.json": string(texts),
	} {
		file, err := host.NewFile(name, []byte(content))
		require.NoError(t, err)
		module[name] = file
	}

	resolved.Closure.Put(pkg, ver, module)

	return resolved.Closure, pkg
}

// packRole is a role's key as a package declares it: the old compiler
// named roles with hyphens, a pack key is [a-z][a-z0-9_]*.
func packRole(role string) string { return strings.ReplaceAll(role, "-", "_") }

// machineIndex is a machine's place in its role: db-3 is 3, db-replica-2 is 2.
func machineIndex(t *testing.T, name string) int {
	t.Helper()

	n, err := strconv.Atoi(name[strings.LastIndex(name, "-")+1:])
	require.NoError(t, err, "a machine of the old compiler is role-N, got %q", name)

	return n
}

// sameMachines: every role has as many machines as the old plan, and each
// database machine's data disk is the workload's data volume. The old
// ladder started every data disk at the preset's floor; the new lineup
// has none, so the old disk may only be larger — never smaller — and is
// equal wherever the floor is below the volume.
func sameMachines(t *testing.T, old compile.Output, derived library.DatabaseDerived, estimate pipelinespec.DatasetEstimate, pack *packStand) {
	t.Helper()

	counts := map[string]int{}
	for _, machine := range old.Spec.Machines {
		counts[machine.Role]++
	}

	for role, machines := range pack.bound.Roles {
		require.Len(t, machines, counts[strings.ReplaceAll(role, "_", "-")], "role %q: as many machines as the old plan", role)
	}

	volume := float64(library.DataDiskGB(derived.Plan, topology.RoleDB, estimate))

	for _, machine := range old.Spec.Machines {
		if machine.Role != topology.RoleDB && machine.Role != topology.RoleDBReplica {
			continue
		}

		index := machineIndex(t, machine.Name) - 1
		packed := pack.bound.Roles[packRole(machine.Role)][index]

		var oldGB int
		for _, disk := range machine.Disks {
			if disk.Name == "data" {
				oldGB = disk.GB
			}
		}

		require.InDelta(t, volume, packed.Disks["data"], 0, "%s: the data disk is the workload's data volume", machine.Name)
		require.GreaterOrEqual(t, float64(oldGB), volume, "%s: the old disk started at the preset's floor", machine.Name)

		if float64(oldGB) != volume {
			t.Logf("%s: the old preset floor was %d GB over the data volume of %.0f GB", machine.Name, oldGB, volume)
		}
	}
}

// placementOf is how a selector places a service: the first machine, the
// rest, one index, or all.
func placementOf(selector *abi.Selector) string {
	switch {
	case selector == nil || selector.Role == nil:
		return "none"
	case selector.First:
		return "first"
	case selector.Rest:
		return "rest"
	}

	// A role given as it is runs on every machine of the role.
	return "all"
}

// sameMachinePlacement names a placement of a role with one machine the way
// the old compiler names it: its one machine is all of the role, whichever
// of first or all the package wrote.
func sameMachinePlacement(placement string, count int) string {
	if count == 1 && (placement == "first" || placement == "all") {
		return "all"
	}

	return placement
}

// placementFromIndices is the placement the old compiler's machines show,
// given every machine the role has.
func placementFromIndices(indices []int, count int) string {
	slices.Sort(indices)
	switch {
	case len(indices) == count:
		return "all"
	case len(indices) == 1 && indices[0] == 1:
		return "first"
	case len(indices) > 0 && slices.Min(indices) >= 2:
		return "rest"
	}

	return "mixed"
}

// keysOf evaluates a service's dictionary-valued argument on a machine and
// lists its keys; a value that is not a dictionary lists nothing.
func keysOf(thread *starlark.Thread, value starlark.Value, machine starlark.Value) []string {
	if value == nil || builtins.IsNone(value) {
		return nil
	}

	if callable, ok := value.(starlark.Callable); ok {
		called, err := starlark.Call(thread, callable, starlark.Tuple{machine}, nil)
		if err != nil {
			return []string{"error: " + err.Error()}
		}

		value = called
	}

	dict, ok := value.(*starlark.Dict)
	if !ok {
		return nil
	}

	out := make([]string, 0, dict.Len())
	for _, item := range dict.Items() {
		key, _ := starlark.AsString(item[0])
		out = append(out, key)
	}

	slices.Sort(out)

	return out
}

// quoted joins sorted strings for a fact.
func quoted(items []string) string {
	return strings.Join(slices.Sorted(slices.Values(items)), ",")
}

// oldFacts is every container of the old stand as a fact.
func oldFacts(t *testing.T, old compile.Output) []string {
	t.Helper()

	groups := map[string][]int{}
	counts := map[string]int{}
	for _, machine := range old.Spec.Machines {
		counts[machine.Role]++
	}

	for _, container := range old.Spec.Containers {
		key := container.Role + "|" + container.Image + "|" + portsText(container.Ports)
		groups[key] = append(groups[key], machineIndex(t, container.Machine))
	}

	facts := make([]string, 0, len(old.Spec.Containers))
	for _, container := range old.Spec.Containers {
		if platformContainer(container.Image) {
			continue
		}

		key := container.Role + "|" + container.Image + "|" + portsText(container.Ports)

		var mounts, files, env []string
		for _, mount := range container.Mounts {
			mounts = append(mounts, mount.Target)
		}
		for _, file := range container.Files {
			files = append(files, file.Path)
		}
		for name := range container.Env {
			env = append(env, name)
		}

		facts = append(facts, strings.Join([]string{
			container.Role, placementFromIndices(groups[key], counts[container.Role]), container.Image,
			portsText(container.Ports), quoted(mounts), quoted(files), quoted(env),
		}, " | "))
	}

	slices.Sort(facts)

	return facts
}

// portsOf renders ports as container/host, sorted.
func portsText(ports []pipelinespec.Port) string {
	out := make([]string, 0, len(ports))
	for _, port := range ports {
		out = append(out, fmt.Sprintf("%d/%d", port.Container, port.Host))
	}

	slices.Sort(out)

	return strings.Join(out, ",")
}

// packFacts is every service and job of the pack's stand as a fact, its
// files and environment read on the first machine it runs on.
func packFacts(pack *packStand) []string {
	facts := make([]string, 0, len(pack.bound.Stand.Services)+len(pack.bound.Stand.Jobs))

	read := func(key, image string, selector *abi.Selector, ports []int, mounts map[string]string, env, files starlark.Value) {
		machines := pack.bound.Roles["db"]
		if selector != nil && selector.Role != nil {
			machines = pack.bound.Roles[selector.Role.Key]
		}

		if len(machines) == 0 {
			facts = append(facts, strings.Join([]string{key, "no machines"}, " | "))

			return
		}

		machine := decl.MachineValue(machines[0].Value, machines[0].Role, machines[0].Role.Disks)

		portStrings := make([]string, 0, len(ports))
		for _, port := range ports {
			portStrings = append(portStrings, fmt.Sprintf("%d/%d", port, port))
		}

		targets := make([]string, 0, len(mounts))
		for target := range mounts {
			targets = append(targets, target)
		}

		role := ""
		if selector != nil && selector.Role != nil {
			role = strings.ReplaceAll(selector.Role.Key, "_", "-")
		}

		facts = append(facts, strings.Join([]string{
			role, sameMachinePlacement(placementOf(selector), len(machines)), image, quoted(portStrings), quoted(targets),
			quoted(keysOf(pack.thread, files, machine)), quoted(keysOf(pack.thread, env, machine)),
		}, " | "))
	}

	for _, svc := range pack.bound.Stand.Services {
		read(svc.Key, svc.Image, svc.On, svc.Ports, svc.Mounts, svc.Env, svc.Files)
	}

	for _, job := range pack.bound.Stand.Jobs {
		read(job.Key, job.Image, job.On, nil, job.Mounts, job.Env, job.Files)
	}

	slices.Sort(facts)

	return facts
}

// sameContainers: the old stand's containers and the pack's services and
// jobs are the same set of facts. The old compiler lists a container per
// machine and a package declares a service per role: a fact that holds on
// every machine is one fact.
func sameContainers(t *testing.T, old compile.Output, pack *packStand) {
	t.Helper()

	require.Equal(t, slices.Compact(oldFacts(t, old)), slices.Compact(packFacts(pack)), "the containers of the stand")
}

// sameFiles: the lines every configuration carries are in the pack's files
// where they are in the old stand's.
func sameFiles(t *testing.T, old compile.Output, pack *packStand) {
	t.Helper()

	packFiles := map[string]string{}
	for _, svc := range pack.bound.Stand.Services {
		machines := pack.bound.Roles[svc.On.Role.Key]
		if len(machines) == 0 {
			continue
		}

		machine := decl.MachineValue(machines[0].Value, machines[0].Role, machines[0].Role.Disks)

		for path, content := range fileContents(pack.thread, svc.Files, machine) {
			packFiles[path] = content
		}
	}

	for _, container := range old.Spec.Containers {
		for _, file := range container.Files {
			for path, lines := range fileLines {
				if !strings.Contains(file.Path, path) {
					continue
				}

				for _, line := range lines {
					require.Contains(t, squash(file.Content), line, "the old stand's %s carries %q", file.Path, line)
					require.Contains(t, squash(packFiles[file.Path]), line, "the pack's %s carries %q", file.Path, line)
				}
			}
		}
	}
}

// squash collapses whitespace, so a line matches however a template
// aligned it.
func squash(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// fileContents evaluates a service's files on a machine: path -> content.
func fileContents(thread *starlark.Thread, value starlark.Value, machine starlark.Value) map[string]string {
	out := map[string]string{}
	if value == nil || builtins.IsNone(value) {
		return out
	}

	if callable, ok := value.(starlark.Callable); ok {
		called, err := starlark.Call(thread, callable, starlark.Tuple{machine}, nil)
		if err != nil {
			return out
		}

		value = called
	}

	dict, ok := value.(*starlark.Dict)
	if !ok {
		return out
	}

	for _, item := range dict.Items() {
		key, _ := starlark.AsString(item[0])
		content, _ := starlark.AsString(item[1])
		out[key] = content
	}

	return out
}

// sameClientEntry: the client URL is the same scheme, login, database and
// port; the machine differs by naming only.
func sameClientEntry(t *testing.T, old compile.Output, pack *packStand) {
	t.Helper()

	// The client entry is each engine's export: a pack's public surface is
	// its struct, whatever it loads from its family.
	engine, ok := pack.engine[engines[pack.kind].export].(starlark.HasAttrs)
	require.True(t, ok, "the engine exports its struct")

	url, err := engine.Attr("url")
	require.NoError(t, err)

	packed, err := starlark.Call(pack.thread, url, starlark.Tuple{pack.bound.St, pack.inputs}, nil)
	require.NoError(t, err)

	text, ok := starlark.AsString(packed)
	require.True(t, ok, "the engine's url is a string, got %s", packed.Type())

	require.Equal(t, entry(t, old.ClientURL), entry(t, text), "the client entry")
}

// settingOf is a recorded setting's line in the pack's conf: a parameter of
// the storage engine is recorded under its schema's name, orioledb_name,
// and written with the engine's dot, orioledb.name.
func settingOf(settings map[string]string, key string) (string, bool) {
	if value, found := settings[key]; found {
		return value, true
	}

	if engine, name, split := strings.Cut(key, "_"); split {
		value, present := settings[engine+"."+name]

		return value, present
	}

	return "", false
}

// sameTuning: the auto tuning the old compiler recorded for each database
// role is what the pack writes into that role's postgresql.conf for the
// same machine — CPUs, memory and data disk — and the huge pages it asks
// of the kernel are the same.
func sameTuning(t *testing.T, old compile.Output, pack *packStand) {
	t.Helper()

	synthetics := map[string]starlark.Value{}

	for _, role := range []string{topology.RoleDB, topology.RoleDBReplica} {
		if len(old.Tuned[role]) == 0 {
			continue
		}

		var oldMachine pipelinespec.Machine
		for _, machine := range old.Spec.Machines {
			if machine.Role == role {
				oldMachine = machine

				break
			}
		}

		dataGB := 0.0
		for _, disk := range oldMachine.Disks {
			if disk.Name == "data" {
				dataGB = float64(disk.GB)
			}
		}

		tuned := map[string]any{}
		for schemaID, values := range old.Tuned[role] {
			if strings.Contains(schemaID, "postgresql.conf") {
				for key, value := range values {
					tuned[key] = value
				}
			}
		}

		packed := pack.bound.Roles[packRole(role)][0]
		synthetic := decl.MachineValue(&decl.Machine{
			Name: oldMachine.Name, CPU: oldMachine.CPU, RAMGB: float64(oldMachine.MemoryGB), DiskGB: map[string]float64{"data": dataGB},
		}, packed.Role, packed.Role.Disks)
		synthetics[role] = synthetic

		conf := ""
		for _, svc := range pack.bound.Stand.Services {
			if svc.On == nil || svc.On.Role == nil || svc.On.Role.Key != packRole(role) {
				continue
			}

			for path, content := range fileContents(pack.thread, svc.Files, synthetic) {
				if strings.HasSuffix(path, "postgresql.conf") {
					conf = content
				}
			}
		}

		require.NotEmpty(t, conf, "the pack writes a postgresql.conf for the %s", role)

		settings := map[string]string{}
		for _, line := range strings.Split(conf, "\n") {
			key, value, found := strings.Cut(line, " = ")
			if found {
				settings[key] = strings.Trim(value, "'")
			}
		}

		for key, value := range tuned {
			written, found := settingOf(settings, key)
			require.True(t, found, "the pack's postgresql.conf for the %s sets %s", role, key)

			switch expected := value.(type) {
			case int:
				require.InDelta(t, float64(expected), leadingNumber(t, written), 0, "%s: %s", role, key)
			case float64:
				require.InDelta(t, expected, leadingNumber(t, written), 0, "%s: %s", role, key)
			default:
				require.Equal(t, fmt.Sprint(value), written, "%s: %s", role, key)
			}
		}
	}

	requireSameHugePages(t, old, pack, synthetics)
}

// fixtureResolver resolves references against the bound stand as the
// engine's resolver does.
type fixtureResolver struct {
	stand *packStand
}

// InstanceIP is the address of the service's instance on the selection.
func (f *fixtureResolver) InstanceIP(service string, sel *abi.Selector) (string, error) {
	instances, err := f.Instances(service, sel)
	if err != nil {
		return "", err
	}

	return instances[0].IP, nil
}

// Instances is the service's instance on every machine of the selection.
func (f *fixtureResolver) Instances(_ string, sel *abi.Selector) ([]decl.Instance, error) {
	machines := f.stand.bound.Roles[sel.Role.Key]
	out := make([]decl.Instance, 0, len(machines))
	for _, machine := range machines {
		out = append(out, decl.Instance{IP: machine.Value.IP, Machine: machine.Value, Role: machine.Role})
	}

	return out, nil
}

// leadingNumber is the number a setting's value starts with.
func leadingNumber(t *testing.T, value string) float64 {
	t.Helper()

	digits := value
	for i, r := range value {
		if (r < '0' || r > '9') && r != '.' {
			digits = value[:i]

			break
		}
	}

	n, err := strconv.ParseFloat(digits, 64)
	require.NoError(t, err, "the setting's value %q starts with a number", value)

	return n
}

// requireSameHugePages: for each database role, the old stand's sysctl
// drop-in and the pack's host setting ask the kernel for as many huge pages.
func requireSameHugePages(t *testing.T, old compile.Output, pack *packStand, synthetics map[string]starlark.Value) {
	t.Helper()

	hugePages := regexp.MustCompile(`vm\.nr_hugepages\s*=\s*(\d+)`)

	for role, machine := range synthetics {
		oldPages := ""
		for _, prep := range old.Spec.HostPrep {
			if prep.Kind == pipelinespec.HostPrepSysctl && prep.Role == role {
				if found := hugePages.FindStringSubmatch(prep.Content); found != nil {
					oldPages = found[1]
				}
			}
		}

		packed := ""
		for _, setting := range pack.bound.Stand.Hosts {
			if setting.Kind != "sysctl" || setting.On == nil || setting.On.Role == nil || setting.On.Role.Key != packRole(role) {
				continue
			}

			if setting.ValuesFn == nil {
				packed = setting.Values["vm.nr_hugepages"]

				continue
			}

			restore := decl.WithResolver(pack.thread, &fixtureResolver{stand: pack})
			value, err := starlark.Call(pack.thread, setting.ValuesFn.(starlark.Callable), starlark.Tuple{machine}, nil)
			restore()
			require.NoError(t, err)

			dict, ok := value.(*starlark.Dict)
			require.True(t, ok, "the function answers a dict")

			if pages, _, _ := dict.Get(starlark.String("vm.nr_hugepages")); pages != nil && pages != starlark.None {
				packed = decl.Text(pages)
			}
		}

		if oldPages == "" {
			oldPages = "0"
		}

		if packed == "" {
			packed = "0"
		}

		require.Equal(t, oldPages, packed, "the huge pages asked of the %s machine's kernel", role)
	}
}

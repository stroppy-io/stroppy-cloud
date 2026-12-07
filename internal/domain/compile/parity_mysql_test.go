package compile_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compile"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func mysqlEngines() map[catalog.DatabaseKind]engine {
	return map[catalog.DatabaseKind]engine{
		catalog.MySQL: {
			address: "stroppy/mysql@v0", export: "mysql", version: "0.1.0",
			inputs: []string{"version", "replicas", "replication", "single_primary", "semi_sync_wait_for_slave_count", "buffer_pool", "buffer_pool_mb", "proxysql", "init_sql", "tuning"},
		},
		catalog.MariaDB: {
			address: "stroppy/mysql@v0", export: "mariadb", version: "0.1.0",
			inputs: []string{"version", "replicas", "replication", "galera_nodes", "buffer_pool", "buffer_pool_mb", "proxysql", "maxscale", "init_sql", "tuning"},
		},
	}
}

func TestMySQLPacksMatchTheRunSpec(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	for _, kind := range []catalog.DatabaseKind{catalog.MySQL, catalog.MariaDB} {
		for _, topo := range append(everyVersion(t, ctx, kind, topologies(t, ctx, kind)), mysqlAdditionalTopologies(kind)...) {
			t.Run(string(kind)+"/"+topo.ID, func(t *testing.T) {
				t.Parallel()

				old, derived, estimate := oldStand(t, ctx, kind, topo)
				pack := newPackStand(t, ctx, kind, topo, old, derived, estimate)
				sameMachines(t, old, derived, estimate, pack)
				sameMySQLContainers(t, old, pack)
				sameMySQLHostPrep(t, old, pack)
				sameMySQLClient(t, old, pack)
			})
		}
	}
}

func mysqlAdditionalTopologies(kind catalog.DatabaseKind) []catalog.Topology {
	params := func(id string, values map[string]any) catalog.Topology {
		return catalog.Topology{ID: id, Params: values}
	}
	if kind == catalog.MySQL {
		return []catalog.Topology{
			params("single-stock", map[string]any{"version": "8.0", "tuning": "stock"}),
			params("single-proxysql", map[string]any{"proxysql": 1}),
			params("async-direct", map[string]any{"version": "8.0", "replicas": 2, "init_sql": "CREATE TABLE fixture (id INT);"}),
			params("async-proxysql", map[string]any{"replicas": 8, "proxysql": 2, "buffer_pool": "fixed", "buffer_pool_mb": 2048}),
			params("semi-sync-proxysql", map[string]any{"version": "8.0", "replicas": 2, "replication": "semi_sync", "semi_sync_wait_for_slave_count": 2, "proxysql": 1}),
			params("group-direct", map[string]any{"version": "8.0", "replicas": 8, "replication": "group"}),
			params("group-multi-primary", map[string]any{"replicas": 2, "replication": "group", "single_primary": false, "proxysql": 2}),
		}
	}

	return []catalog.Topology{
		params("single-stock", map[string]any{"version": "10.11", "buffer_pool": "stock"}),
		params("single-proxysql", map[string]any{"proxysql": 1}),
		params("single-maxscale", map[string]any{"maxscale": true}),
		params("async-direct", map[string]any{"version": "11.8", "replicas": 2, "init_sql": "CREATE TABLE fixture (id INT);"}),
		params("async-proxysql", map[string]any{"version": "10.11", "replicas": 2, "proxysql": 2}),
		params("async-maxscale", map[string]any{"version": "11.8", "replicas": 2, "maxscale": true}),
		params("semi-sync-direct", map[string]any{"version": "10.11", "replicas": 1, "replication": "semi_sync"}),
		params("semi-sync-proxysql", map[string]any{"replicas": 2, "replication": "semi_sync", "proxysql": 1}),
		params("semi-sync-maxscale", map[string]any{"version": "11.8", "replicas": 1, "replication": "semi_sync", "maxscale": true}),
		params("galera-direct", map[string]any{"version": "11.8", "replication": "galera", "galera_nodes": 5}),
		params("galera-maxscale", map[string]any{"version": "10.11", "replication": "galera", "galera_nodes": 7, "maxscale": true}),
	}
}

// Compare every instantiated service, not just the first machine of each
// role: cluster members have individual readiness, files and dependencies.
func sameMySQLContainers(t *testing.T, old compile.Output, pack *packStand) {
	t.Helper()

	resolver := mysqlResolver{pack: pack}
	defer decl.WithResolver(pack.thread, resolver)()

	type instance struct {
		service *abi.Service
		machine *bind.Machine
	}

	instances := map[string]instance{}
	for _, svc := range pack.bound.Stand.Services {
		for _, machine := range resolver.machines(svc.On) {
			key := legacyMySQLMachine(machine) + " " + svc.Image
			require.NotContains(t, instances, key, "one container per machine and image")
			instances[key] = instance{service: svc, machine: machine}
		}
	}
	require.Empty(t, pack.bound.Stand.Jobs)

	for _, ct := range old.Spec.Containers {
		if platformContainer(ct.Image) {
			continue
		}

		key := ct.Machine + " " + ct.Image
		got, ok := instances[key]
		require.True(t, ok, "missing %s", key)
		delete(instances, key)
		sameMySQLContainer(t, ct, old, resolver, got.service, got.machine)
	}

	require.Empty(t, instances, "unexpected pack containers")
}

func sameMySQLContainer(t *testing.T, ct spec.Container, old compile.Output, resolver mysqlResolver, svc *abi.Service, machine *bind.Machine) {
	t.Helper()

	thread := resolver.pack.thread
	packedMachine := mysqlMachineAtLegacySize(t, old, ct.Machine, machine)
	ports := make([]int, 0, len(ct.Ports))
	for _, port := range ct.Ports {
		require.Equal(t, port.Host, port.Container, ct.Name)
		ports = append(ports, port.Host)
	}
	require.Equal(t, ports, svc.Ports, "%s: ports in scrape order", ct.Name)

	mounts := map[string]string{}
	for _, mount := range ct.Mounts {
		require.False(t, mount.RO, ct.Name)
		mounts[mount.Target] = strings.TrimPrefix(mount.Source, "/")
	}
	require.True(t, maps.Equal(mounts, svc.Mounts), "%s: mounts %v != %v", ct.Name, mounts, svc.Mounts)
	require.Equal(t, ct.Entrypoint, svc.Entrypoint, ct.Name)
	require.Equal(t, ct.ShmSizeMB, svc.ShmSizeMB, ct.Name)
	require.Equal(t, ct.Restart, svc.Restart, ct.Name)
	require.Equal(t, ct.Scrape, svc.Scrape, ct.Name)

	env, err := builtins.StringDictOf(mysqlField(t, thread, svc.Env, packedMachine))
	require.NoError(t, err, ct.Name)
	require.True(t, maps.Equal(ct.Env, env), "%s: env %v != %v", ct.Name, ct.Env, env)
	require.Equal(t, ct.Cmd, mysqlArgv(t, thread, svc.Cmd, packedMachine), ct.Name)

	var ready []string
	if ct.Healthcheck != nil {
		ready = slices.Clone(ct.Healthcheck.Cmd)
		for index, arg := range ready {
			ready[index] = resolver.render(arg)
		}
	}
	require.Equal(t, ready, mysqlArgv(t, thread, svc.Ready, packedMachine), "%s: readiness", ct.Name)

	files, err := builtins.StringDictOf(mysqlField(t, thread, svc.Files, packedMachine))
	require.NoError(t, err, ct.Name)
	require.Len(t, files, len(ct.Files), "%s: files", ct.Name)
	for _, file := range ct.Files {
		want := resolver.render(file.Content)
		if strings.HasSuffix(file.Path, ".cnf") {
			require.Equal(t, mysqlConfigLines(want), mysqlConfigLines(files[file.Path]), "%s: %s", ct.Name, file.Path)
		} else {
			require.Equal(t, want, files[file.Path], "%s: %s", ct.Name, file.Path)
		}
	}

	var depends []string
	for _, dependency := range svc.After {
		for _, other := range resolver.pack.bound.Stand.Services {
			if other.Key == dependency.Key {
				for _, target := range resolver.machines(other.On) {
					index := slices.IndexFunc(old.Spec.Containers, func(candidate spec.Container) bool {
						return candidate.Machine == legacyMySQLMachine(target) && candidate.Image == other.Image
					})
					require.NotEqual(t, -1, index, "%s: dependency %s", ct.Name, dependency.Key)
					depends = append(depends, old.Spec.Containers[index].Name)
				}
			}
		}
	}
	require.ElementsMatch(t, ct.DependsOn, depends, ct.Name)

	require.True(t, slices.Equal(ct.SecurityOpt, svc.SecurityOpt), "%s: security options %v != %v", ct.Name, ct.SecurityOpt, svc.SecurityOpt)
	require.True(t, maps.Equal(ct.Ulimits, svc.Ulimits), "%s: limits %v != %v", ct.Name, ct.Ulimits, svc.Ulimits)
}

func sameMySQLHostPrep(t *testing.T, old compile.Output, pack *packStand) {
	t.Helper()

	want := map[string]map[string]string{}
	for _, step := range old.Spec.HostPrep {
		switch {
		case step.Kind == spec.HostPrepSysctl:
			settings := map[string]string{}
			for _, line := range mysqlConfigLines(step.Content) {
				key, value, ok := strings.Cut(line, " = ")
				require.True(t, ok, "%s: %s", step.Machine, line)
				settings[key] = value
			}
			want[step.Machine+" sysctl"] = settings
		case step.Kind == spec.HostPrepScript && strings.HasPrefix(step.Content, "thp="):
			path, _, _ := strings.Cut(strings.TrimPrefix(step.Content, "thp="), "\n")
			for _, line := range mysqlConfigLines(step.Content) {
				command, ok := strings.CutPrefix(line, "echo ")
				if ok {
					value, leaf, found := strings.Cut(command, ` > "$thp/`)
					require.True(t, found, "%s: %s", step.Machine, line)
					want[step.Machine+" sysfs "+path+"/"+strings.TrimSuffix(leaf, `"`)] = map[string]string{"value": value}
				}
			}
		case step.Kind == spec.HostPrepScript:
			// Data disks are mounted by the platform, not a pack script.
			require.Contains(t, step.Content, "target='/data'", step.Machine)
			machine := slices.IndexFunc(pack.bound.All, func(machine *bind.Machine) bool {
				return legacyMySQLMachine(machine) == step.Machine
			})
			require.NotEqual(t, -1, machine, step.Machine)
			require.Len(t, pack.bound.All[machine].Role.Disks, 1, step.Machine)
			require.Equal(t, "/data", pack.bound.All[machine].Role.Disks[0].Mount, step.Machine)
		default:
			t.Fatalf("unexpected legacy host step: %s %s", step.Machine, step.Kind)
		}
	}

	got := map[string]map[string]string{}
	resolver := mysqlResolver{pack: pack}
	for _, setting := range pack.bound.Stand.Hosts {
		for _, machine := range resolver.machines(setting.On) {
			key := legacyMySQLMachine(machine) + " " + setting.Kind
			if setting.Kind == "sysfs" {
				got[key+" "+setting.Path] = map[string]string{"value": setting.Value}
			} else {
				got[key] = setting.Values
			}
		}
	}

	require.Equal(t, want, got, "host prep settings per database machine")
}

func mysqlField(t *testing.T, thread *starlark.Thread, value, machine starlark.Value) starlark.Value {
	t.Helper()

	if callable, ok := value.(starlark.Callable); ok {
		result, err := starlark.Call(thread, callable, starlark.Tuple{machine}, nil)
		require.NoError(t, err)

		return result
	}

	return value
}

func mysqlArgv(t *testing.T, thread *starlark.Thread, value, machine starlark.Value) []string {
	t.Helper()

	value = mysqlField(t, thread, value, machine)
	if value == nil || builtins.IsNone(value) {
		return nil
	}

	args, err := builtins.StrList(value)
	require.NoError(t, err)
	if len(args) == 0 {
		return nil
	}

	return args
}

func mysqlConfigLines(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}

	return out
}

func mysqlMachineAtLegacySize(t *testing.T, old compile.Output, name string, packed *bind.Machine) starlark.Value {
	t.Helper()

	index := slices.IndexFunc(old.Spec.Machines, func(machine spec.Machine) bool { return machine.Name == name })
	require.NotEqual(t, -1, index)
	legacy := old.Spec.Machines[index]
	machine := *packed.Value
	machine.CPU, machine.RAMGB = legacy.CPU, float64(legacy.MemoryGB)
	machine.DiskGB = map[string]float64{}
	for _, disk := range legacy.Disks {
		machine.DiskGB[disk.Name] = float64(disk.GB)
	}

	return decl.MachineValue(&machine, packed.Role, packed.Role.Disks)
}

func sameMySQLClient(t *testing.T, old compile.Output, pack *packStand) {
	t.Helper()

	engine, ok := pack.engine[mysqlEngines()[pack.kind].export].(starlark.HasAttrs)
	require.True(t, ok)
	driver, err := engine.Attr("driver")
	require.NoError(t, err)
	require.Equal(t, starlark.String(old.Spec.Workload.DriverType), driver)
	url, err := engine.Attr("url")
	require.NoError(t, err)
	got, err := starlark.Call(pack.thread, url, starlark.Tuple{pack.bound.St, pack.inputs}, nil)
	require.NoError(t, err)
	dsn, ok := starlark.AsString(got)
	require.True(t, ok)
	require.Equal(t, mysqlResolver{pack: pack}.render(old.ClientURL), dsn)
}

// mysqlResolver resolves the selected machine, including indexed members,
// and replaces only legacy address placeholders, never config values.
type mysqlResolver struct{ pack *packStand }

func (r mysqlResolver) InstanceIP(service string, sel *abi.Selector) (string, error) {
	machines := r.machines(sel)
	if len(machines) == 0 {
		return "", fmt.Errorf("%s: no machine for selector", service)
	}

	return machines[0].Value.IP, nil
}

func (r mysqlResolver) Instances(_ string, sel *abi.Selector) ([]decl.Instance, error) {
	out := make([]decl.Instance, 0)
	for _, machine := range r.machines(sel) {
		out = append(out, decl.Instance{IP: machine.Value.IP, Machine: machine.Value, Role: machine.Role})
	}

	return out, nil
}

func (r mysqlResolver) machines(sel *abi.Selector) []*bind.Machine {
	machines := r.pack.bound.Roles[sel.Role.Key]
	switch {
	case sel.First:
		return machines[:1]
	case sel.Rest:
		return machines[1:]
	case sel.Index >= 0:
		return machines[sel.Index : sel.Index+1]
	default:
		return machines
	}
}

func (r mysqlResolver) render(text string) string {
	for _, machine := range r.pack.bound.All {
		value := machine.Value.IP
		text = strings.ReplaceAll(text, "${ip:"+legacyMySQLMachine(machine)+"}", value)
		if machine.Index == 1 {
			text = strings.ReplaceAll(text, "${ip:role:"+strings.ReplaceAll(machine.Role.Key, "_", "-")+"}", value)
		}
	}

	return text
}

func legacyMySQLMachine(machine *bind.Machine) string {
	return fmt.Sprintf("%s-%d", strings.ReplaceAll(machine.Role.Key, "_", "-"), machine.Index)
}

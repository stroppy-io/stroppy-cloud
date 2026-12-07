package compile_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"gopkg.in/yaml.v3"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/topology"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Picodata of the old catalog beyond the stock single-instance stands
// (TestPicodataStockMatchesTheRunSpec): several instances on a machine,
// dealt out over the machines in slots of their own, with the auto tuning of
// the old form (memtx per machine, the SQL settings of the init sidecar),
// against stroppy/picodata@v0.
type picodataCase struct {
	name     string
	version  string
	tuning   string
	machines int
	perHost  int
	rf       int
	haproxy  int
	// perCore: the launch names no count, and under auto tuning the CPUs of
	// the machine class decide — four on the S class of both the old preset
	// and the lineup.
	perCore bool
	// tpch is TPC-H at SF 0.1 with one query at a time: under auto tuning
	// its motion rows are the rows of lineitem at that scale.
	tpch bool
}

func picodataCases() []picodataCase {
	var out []picodataCase
	// Every series of the catalog; 25.3 takes stock tuning only.
	for _, version := range []string{"26.1", "26.2"} {
		for _, tuning := range []string{"stock", "auto"} {
			out = append(out,
				picodataCase{name: version + "/" + tuning + "/four-on-one", version: version, tuning: tuning, machines: 1, perHost: 4, rf: 1},
				picodataCase{name: version + "/" + tuning + "/twelve-on-three", version: version, tuning: tuning, machines: 3, perHost: 4, rf: 3, haproxy: 1},
			)
		}
		out = append(out,
			picodataCase{name: version + "/auto/tpch-on-one", version: version, tuning: "auto", machines: 1, perHost: 4, rf: 1, tpch: true},
			picodataCase{name: version + "/stock/tpch-on-one", version: version, tuning: "stock", machines: 1, perHost: 4, rf: 1, tpch: true},
			picodataCase{name: version + "/auto/per-core-on-one", version: version, tuning: "auto", machines: 1, perHost: 4, rf: 1, perCore: true},
			picodataCase{name: version + "/auto/per-core-on-three", version: version, tuning: "auto", machines: 3, perHost: 4, rf: 3, haproxy: 1, perCore: true},
		)
	}

	return out
}

// newPackTest stands a test of a workload package on its inputs, bound as a
// run binds it.
func newPackTest(
	t *testing.T, ctx context.Context, kind catalog.DatabaseKind, address, key, runID string, values map[string]any,
) *packStand {
	t.Helper()

	closure, pkg := packClosure(t, ctx, address, strings.SplitN(address, "/", 2)[1])
	h := host.New(nil, host.DefaultLimits(), nil)
	loaded, err := h.Load(ctx, closure, pkg, key, values)
	require.NoError(t, err)
	t.Cleanup(loaded.Stop)

	bound, err := bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs, bind.Profile{
		RunID: runID, Provider: "yandex", Name: "parity", Region: "ru-central1-a", DiskClasses: map[string]string{"ssd": "network-ssd"},
	}, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.NoError(t, err)
	for index, machine := range bound.All {
		machine.Value.IP = fmt.Sprintf("10.0.0.%d", index+1)
	}
	bound.RefreshStand()

	return &packStand{kind: kind, thread: loaded.Thread, bound: bound, inputs: loaded.Inputs}
}

func TestPicodataInstancesMatchTheRunSpec(t *testing.T) {
	t.Parallel()

	for _, tc := range picodataCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// TPC-C at 10 warehouses, as the old tuning tests: it fits the
			// smallest memtx they pick; the default 100 does not.
			segment := oldSegment(t, `{"script":"tpcc/tx","scale_factor":10}`, `{"executor":"constant-vus","vus":128,"duration":"10m"}`)
			vus := 128
			if tc.tpch {
				segment = oldSegment(t, `{"script":"tpch/tx","scale_factor":0.1}`, `{"executor":"constant-vus","vus":1,"duration":"10m"}`)
				vus = 1
			}
			instances := tc.machines * tc.perHost
			// The old form names a tier's instances; per core, its machines.
			oldInstances := instances
			if tc.perCore {
				oldInstances = tc.machines
			}
			oldParams := map[string]any{
				"version": tc.version, "tuning": tc.tuning, "instances_per_machine": tc.perHost, "haproxy": tc.haproxy, "pgproto": true,
				"tiers": []any{map[string]any{"name": "default", "instances": oldInstances, "replication_factor": tc.rf}},
			}
			inputs := map[string]any{
				"version": tc.version, "tuning": tc.tuning, "nodes": tc.machines, "replication_factor": tc.rf, "haproxy": tc.haproxy,
				"instances_per_machine": tc.perHost, "vus": vus,
			}
			named := tc.perHost
			if tc.perCore {
				named = 0
			}
			oldParams["instances_per_machine"] = named
			inputs["instances_per_machine"] = named
			old, _, _ := oldStandWith(t, t.Context(), catalog.Picodata, catalog.Topology{ID: "single", Params: oldParams},
				[]json.RawMessage{json.RawMessage(segment)}, nil)

			var pack *packStand
			if tc.tpch {
				// The workload package itself: its TPC-H names the script and
				// the scale factor the auto tuning sizes the motion rows on.
				pack = newPackTest(t, t.Context(), catalog.Picodata, "stroppy/postgres-tpch@v0", "tpch_picodata", old.Spec.RunID,
					map[string]any{
						"scale_factor": 0.1, "vus": vus, "duration": 10 * time.Minute, "runner_size": "s", "warmup": time.Duration(0),
						"version": tc.version, "tuning": tc.tuning, "nodes": tc.machines, "replication_factor": tc.rf, "haproxy": tc.haproxy,
						"instances_per_machine": named,
					})
			} else {
				// The engine package has no test of its own: the harness's parity
				// module stands it, as the stock parity does.
				pack = newPackStandWith(t, t.Context(), catalog.Picodata, catalog.Topology{ID: "single", Params: inputs}, old.Spec.RunID,
					map[string]any{"data_gb": 5, "profile": "oltp"})
			}

			require.Len(t, pack.bound.Roles[topology.RoleDB], tc.machines)
			// The configurations read the bound machines through the resolver,
			// as the engine resolves them at deploy.
			defer decl.WithResolver(pack.thread, &fixtureResolver{stand: pack})()
			servers := picodataServices(pack)
			require.Len(t, servers, instances, "one service per instance")

			// Every instance as the old compiler wrote it, found by its
			// machine and slot.
			oldMachines := map[string]spec.Machine{}
			for _, m := range old.Spec.Machines {
				oldMachines[m.Name] = m
			}
			for n, svc := range servers {
				machine := oldMachines[machineName(n%tc.machines)]
				name := machine.Name + "-picodata"
				if tc.perHost > 1 {
					name = machine.Name + "-picodata-" + strconv.Itoa(n/tc.machines+1)
				}
				legacy := containerNamed(t, old, name)
				slot := n / tc.machines

				require.Equal(t, legacy.Image, svc.Image)
				require.Equal(t, "always", svc.Restart)
				require.Equal(t, legacy.Healthcheck.Cmd, mppStrings(t, svc.Ready))
				require.Len(t, svc.Ports, 3)
				for i, port := range []int{3301 + slot, 4327 + slot, 8081 + slot} {
					require.Equal(t, spec.Port{Container: port, Host: port}, legacy.Ports[i])
					require.Equal(t, port, svc.Ports[i])
				}
				require.Equal(t, map[string]string{"PICODATA_ADMIN_PASSWORD": "T0psecret", "PICODATA_PG_LISTEN": "0.0.0.0:" + strconv.Itoa(4327+slot)}, legacy.Env)
				env := stringMap(t, svc.Env)
				require.Equal(t, legacy.Env, env)

				// The data directory of the slot: the old bind and the package's mount under the platform's data disk.
				dir := "/data/picodata"
				if tc.perHost > 1 {
					dir = "/data/picodata/" + strconv.Itoa(slot+1)
				}
				require.Equal(t, []spec.Mount{{Source: dir, Target: "/var/lib/picodata"}}, legacy.Mounts)
				require.Equal(t, map[string]string{"/var/lib/picodata": strings.TrimPrefix(dir, "/")}, svc.Mounts)

				// The configuration, read on the bound machine: the package's
				// small class is the old S preset (4 vCPU, 16 GB), so the auto
				// tuning sees the same hardware.
				require.Equal(t, machine.CPU, packedCPU(pack, n%tc.machines), "the old machine's CPUs")
				packed := pack.bound.Roles[topology.RoleDB][n%tc.machines]
				files := fileContents(pack.thread, svc.Files, decl.MachineValue(packed.Value, packed.Role, packed.Role.Disks))
				samePicodataConfig(t, fileOf(old, name, "/etc/stroppy/picodata.yaml"), files["/etc/stroppy/picodata.yaml"], tc.perHost > 1)
			}

			// The directories, created as uid/gid 1000 on every db machine: the
			// package's under the platform's data mount, one per slot; the old
			// form's under /data, the base directory beside them.
			var dirs []string
			for _, h := range pack.bound.Stand.Hosts {
				if h.Kind == "dir" {
					require.Equal(t, "0750", h.Mode)
					require.Equal(t, "1000:1000", h.Owner)
					require.Equal(t, topology.RoleDB, h.On.Role.Key)
					dirs = append(dirs, h.Path)
				}
			}
			// A slot of several has a directory of its own on both sides; the
			// base directory is the single-instance layout (the stock parity).
			var wantDirs, oldDirs []string
			for k := 1; k <= tc.perHost; k++ {
				wantDirs = append(wantDirs, "/data/stroppy/picodata/"+strconv.Itoa(k))
			}
			oldDirs = append(oldDirs, "/data/picodata")
			for k := 1; k <= tc.perHost; k++ {
				oldDirs = append(oldDirs, "/data/picodata/"+strconv.Itoa(k))
			}
			sort.Strings(dirs)
			sort.Strings(wantDirs)
			require.Equal(t, wantDirs, dirs)
			found := false
			for _, prep := range old.Spec.HostPrep {
				if prep.Role != topology.RoleDB || !strings.Contains(prep.Content, "install -d") {
					continue
				}
				found = true
				require.Equal(t, "install -d -m 0750 -o 1000 -g 1000 "+strings.Join(oldDirs, " ")+"\n", prep.Content)
			}
			require.True(t, found, "the old form created the directories")

			// The init sidecar: the same statements, after every instance,
			// on the first instance's directory.
			init := pack.bound.Stand.Service("picodata_init")
			require.NotNil(t, init)
			require.Len(t, init.After, instances)
			firstDir := "/data/picodata"
			if tc.perHost > 1 {
				firstDir = "/data/picodata/1"
			}
			require.Equal(t, map[string]string{"/var/lib/picodata": strings.TrimPrefix(firstDir, "/")}, init.Mounts)
			var legacyInit spec.Container
			for _, c := range old.Spec.Containers {
				if strings.HasSuffix(c.Name, "-init") {
					legacyInit = c
				}
			}
			require.Len(t, legacyInit.DependsOn, instances)
			require.Equal(t, []spec.Mount{{Source: firstDir, Target: "/var/lib/picodata"}}, legacyInit.Mounts)
			initCmd := mppStrings(t, init.Cmd)
			require.Equal(t, statementsOf(legacyInit.Cmd[1]), statementsOf(initCmd[1]))

			// HAProxy: a server per instance on its own pgproto port, after
			// all of them.
			if tc.haproxy == 0 {
				require.Nil(t, pack.bound.Stand.Service("haproxy"))

				return
			}
			proxy := pack.bound.Stand.Service("haproxy")
			require.Len(t, proxy.After, instances)
			legacyProxy := containerNamed(t, old, "proxy-1-haproxy")
			require.Len(t, legacyProxy.DependsOn, instances)
			synthetic := decl.MachineValue(pack.bound.Roles["proxy"][0].Value, pack.bound.Roles["proxy"][0].Role, nil)
			require.Equal(t,
				haproxyServers(fileOf(old, "proxy-1-haproxy", "/usr/local/etc/haproxy/haproxy.cfg")),
				haproxyServers(fileContents(pack.thread, proxy.Files, synthetic)["/usr/local/etc/haproxy/haproxy.cfg"]))
		})
	}
}

// packedCPU is the vCPU of a bound machine of the db role.
func packedCPU(pack *packStand, index int) int {
	machine := decl.MachineValue(pack.bound.Roles[topology.RoleDB][index].Value, pack.bound.Roles[topology.RoleDB][index].Role, nil)
	hw, ok := machine.(starlark.HasAttrs)
	if !ok {
		return 0
	}
	cpu, err := hw.Attr("hardware")
	if err != nil {
		return 0
	}
	value, err := cpu.(starlark.HasAttrs).Attr("cpu")
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(value.String())

	return n
}

// instanceKey is a numbered instance service (the init sidecar is not one).
var instanceKey = regexp.MustCompile(`^picodata_\d+$`)

// picodataServices are the instance services in deal order: picodata, then
// picodata_2, picodata_3, …
func picodataServices(pack *packStand) []*abi.Service {
	services := map[string]*abi.Service{}
	for _, svc := range pack.bound.Stand.Services {
		if svc.Key == "picodata" || instanceKey.MatchString(svc.Key) {
			services[svc.Key] = svc
		}
	}
	out := make([]*abi.Service, len(services))
	for n := range out {
		out[n] = services[picodataKey(n)]
	}
	return out
}

// picodataKey is the service key of the n-th instance (from zero).
func picodataKey(n int) string {
	if n == 0 {
		return "picodata"
	}
	return "picodata_" + strconv.Itoa(n+1)
}

func statementsOf(script string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`ALTER SYSTEM SET ([^]]+)`).FindAllStringSubmatch(script, -1) {
		out = append(out, m[1])
	}

	return out
}

// haproxyServers reads the server lines of a config: name, port.
func haproxyServers(config string) [][2]string {
	var out [][2]string
	for _, m := range regexp.MustCompile(`(?m)^\s+server (\S+) \S+:(\d+) check`).FindAllStringSubmatch(config, -1) {
		out = append(out, [2]string{m[1], m[2]})
	}

	return out
}

// samePicodataConfig reads both configurations as YAML (the package writes
// JSON, a subset of YAML) and compares what the old compiler wrote.
func samePicodataConfig(t *testing.T, legacy, packed string, several bool) {
	t.Helper()

	var oldMap, newMap map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(legacy), &oldMap))
	require.NoError(t, yaml.Unmarshal([]byte(packed), &newMap))

	require.Equal(t, oldMap["cluster"].(map[string]any)["name"], newMap["cluster"].(map[string]any)["name"])
	oldTier := oldMap["cluster"].(map[string]any)["tier"].(map[string]any)["default"]
	newTier := newMap["cluster"].(map[string]any)["tier"].(map[string]any)["default"]
	require.Equal(t, oldTier, newTier)

	oldInstance := oldMap["instance"].(map[string]any)
	newInstance := newMap["instance"].(map[string]any)
	for _, key := range []string{"name", "tier", "instance_dir", "admin_socket"} {
		require.Equal(t, oldInstance[key], newInstance[key], key)
	}
	// memtx: the same arena (the old template prints a whole gibibyte as 2G)
	// and the same other keys.
	oldMemtx := oldInstance["memtx"].(map[string]any)
	newMemtx := newInstance["memtx"].(map[string]any)
	require.Equal(t, sizeMB(oldMemtx["memory"].(string)), sizeMB(newMemtx["memory"].(string)), "memtx memory")
	delete(oldMemtx, "memory")
	delete(newMemtx, "memory")
	require.Equal(t, oldMemtx, newMemtx)
	// The peers: one per machine, on the first slot's iproto port; the old
	// entry names the machine, the package its bound address.
	oldPeers := oldInstance["peer"].([]any)
	newPeers := newInstance["peer"].([]any)
	require.Len(t, newPeers, len(oldPeers), "the peers: old %v, new %v", oldPeers, newPeers)
	for i, peer := range oldPeers {
		require.Equal(t, hostPort(peer.(string)), hostPort(newPeers[i].(string)))
	}
	for _, key := range []string{"iproto", "pgproto", "pg", "http", "failure_domain"} {
		oldValue, oldHas := oldInstance[key]
		newValue, newHas := newInstance[key]
		if !oldHas {
			require.False(t, newHas, key)

			continue
		}
		require.Equal(t, addressesOf(oldValue), addressesOf(newValue), "%s: old %v, new %v", key, oldValue, newValue)
	}
	if several {
		require.Contains(t, newMap["instance"], "failure_domain")
	}
}

// sizeMB reads a memtx size such as 2560M or 2G in mebibytes.
func sizeMB(size string) int {
	n, err := strconv.Atoi(strings.TrimRight(size, "MG"))
	if err != nil {
		return 0
	}
	if strings.HasSuffix(size, "G") {
		n *= 1024
	}

	return n
}

// hostPort is the port of a host:port entry; an old placeholder keeps its
// place.
func hostPort(addr string) string {
	return addr[strings.LastIndex(addr, ":")+1:]
}

// addressesOf replaces every old machine placeholder by its port, so a
// configuration compares whoever named the machine.
func addressesOf(value any) any {
	switch v := value.(type) {
	case string:
		if strings.HasPrefix(v, "${ip:") {
			return "${ip}" + v[strings.LastIndex(v, ":"):]
		}

		// A function, not a template: ${ip} in a template would read as a group.
		return regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+`).ReplaceAllStringFunc(v, func(string) string { return "${ip}" })
	case map[string]any:
		out := map[string]any{}
		for key, item := range v {
			out[key] = addressesOf(item)
		}

		return out
	default:
		return value
	}
}

func machineName(n int) string { return "db-" + strconv.Itoa(n+1) }

// TestLocalPicodataSlotPackageConfig runs the configuration of a second
// slot — its own ports, data directory and failure domain — on the cached
// official image, alone, without a network: the server must come Online.
func TestLocalPicodataSlotPackageConfig(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	pack := newPackStandWith(t, ctx, catalog.Picodata, catalog.Topology{ID: "single", Params: map[string]any{
		"version": "26.1", "tuning": "stock", "memtx_memory_mb": 128, "instances_per_machine": 2,
	}}, "local-picodata-slot", map[string]any{"data_gb": 20, "vus": 1})
	svc := pack.bound.Stand.Service("picodata_2")
	require.NotNil(t, svc)
	if err := exec.CommandContext(ctx, "docker", "image", "inspect", svc.Image).Run(); err != nil {
		t.Skipf("requires the cached image %s: %v", svc.Image, err)
	}

	machine := pack.bound.Roles["db"][0]
	machine.Value.IP = "127.0.0.1"
	const target = "/etc/stroppy/picodata.yaml"
	files := fileContents(pack.thread, svc.Files, decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks))
	require.NotEmpty(t, files[target])
	require.Contains(t, files[target], `"name":"db-1-2"`)
	require.Contains(t, files[target], `"host":"db-1"`)
	config := filepath.Join(t.TempDir(), "picodata.yaml")
	require.NoError(t, os.WriteFile(config, []byte(files[target]), 0o644))

	ready := mppStrings(t, svc.Ready)
	command := `picodata run --config ` + target + ` & pid=$!; trap 'kill "$pid" 2>/dev/null || true' EXIT
for i in $(seq 1 30); do
  if ` + ready[1] + `; then exit 0; fi
  kill -0 "$pid" || exit 1
  sleep 1
done
exit 1`
	output, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--pull=never", "--network=none",
		"--tmpfs=/var/lib/picodata:uid=1000,gid=1000,mode=0750", "--volume="+config+":"+target+":ro",
		"--entrypoint=/bin/sh", svc.Image, "-ec", command).CombinedOutput()
	require.NoError(t, err, "%s", output)
}

package compile_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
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

func mppEngines() map[catalog.DatabaseKind]engine {
	out := map[catalog.DatabaseKind]engine{}
	for _, release := range mppKinds() {
		kind := string(release.kind)
		out[release.kind] = engine{
			address: "stroppy/" + kind + "@v0", export: kind, version: "0.1.0",
			inputs: []string{"version", "segment_hosts", "segments_per_host", "optimizer", "tuning"},
		}
	}

	return out
}

func TestMPPPacksMatchTheRunSpec(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	for _, release := range mppKinds() {
		for _, preset := range topologies(t, ctx, release.kind) {
			for _, tc := range []struct {
				name, script, tuning, optimizer string
				hosts, perHost                  int
			}{
				{name: preset.ID, script: "tpch/tx", tuning: "auto", optimizer: "orca", hosts: 4},
				{name: "single-host", script: "tpcds", tuning: "auto", optimizer: "postgres", hosts: 1, perHost: 1},
				{name: "explicit-stock", script: "tpch/tx", tuning: "stock", optimizer: "postgres", hosts: 2, perHost: 6},
			} {
				t.Run(fmt.Sprintf("%s/%s/%s", release.kind, release.version, tc.name), func(t *testing.T) {
					t.Parallel()
					topo := catalog.Topology{ID: tc.name, Params: map[string]any{
						"version": release.version, "segment_hosts": tc.hosts, "segments_per_host": tc.perHost,
						"tuning": tc.tuning, "optimizer": tc.optimizer,
					}}
					segments := []json.RawMessage{json.RawMessage(fmt.Sprintf(
						`{"name":"main","workload":{"script":%q,"scale_factor":100},"run":{"vus":8,"duration":"1m"}}`, tc.script,
					))}
					sizes := map[string]library.RoleSize{
						topology.RoleCoordinator: {Size: "M"}, topology.RoleDB: {Size: "XL"}, topology.RoleRunner: {Size: "S"},
					}
					old, derived, estimate := oldStandWith(t, ctx, release.kind, topo, segments, sizes)
					pack := newPackStandWith(t, ctx, release.kind, topo, old.Spec.RunID, map[string]any{
						"data_gb": estimate.RecommendedGB, "vus": 8, "profile": "analytics",
					})

					sameMPPMachines(t, old, derived, estimate, pack)
					// Compare tuning on the same provider hardware; class labels
					// in the old presets and the package ladder are not shapes.
					for _, legacyMachine := range old.Spec.Machines {
						machine := pack.bound.Roles[packRole(legacyMachine.Role)][machineIndex(t, legacyMachine.Name)-1]
						machine.Value.CPU = legacyMachine.CPU
						machine.Value.RAMGB = float64(legacyMachine.MemoryGB)
					}
					pack.bound.RefreshStand()
					sameClientEntry(t, old, pack)
					sameMPPServices(t, release, old, pack, tc.perHost)
					sameMPPFiles(t, release, old, pack)
					sameMPPHostTuning(t, old, pack)
				})
			}
		}
	}
}

func sameMPPMachines(t *testing.T, old compile.Output, derived library.DatabaseDerived, estimate spec.DatasetEstimate, pack *packStand) {
	t.Helper()

	counts := map[string]int{}
	for _, machine := range old.Spec.Machines {
		counts[machine.Role]++
		machines := pack.bound.Roles[machine.Role]
		require.GreaterOrEqual(t, len(machines), counts[machine.Role], machine.Role)
		if machine.Role == topology.RoleRunner {
			continue
		}
		packed := machines[counts[machine.Role]-1]
		volume := library.DataDiskGB(derived.Plan, machine.Role, estimate)
		require.InDelta(t, volume, packed.Disks["data"], 0, machine.Name)
		for _, disk := range machine.Disks {
			if disk.Name == "data" {
				require.GreaterOrEqual(t, disk.GB, volume, machine.Name)
			}
		}
	}

	require.Len(t, pack.bound.Roles, len(counts))
	for role, count := range counts {
		require.Len(t, pack.bound.Roles[role], count, role)
	}
}

func sameMPPServices(t *testing.T, release mppRelease, old compile.Output, pack *packStand, perHost int) {
	t.Helper()

	require.Empty(t, pack.bound.Stand.Jobs)
	require.Len(t, pack.bound.Stand.Services, 3)
	for _, svc := range pack.bound.Stand.Services {
		role := svc.On.Role.Key
		oldName := role + "-1-" + string(release.kind)
		if svc.Key == "exporter" {
			oldName = "coordinator-1-postgres-exporter"
		}
		legacy := containerNamed(t, old, oldName)
		require.Equal(t, legacy.Role, role)
		require.Equal(t, legacy.Image, svc.Image)
		require.Equal(t, legacy.Restart, svc.Restart)
		require.True(t, maps.Equal(legacy.Ulimits, svc.Ulimits), "%s ulimits: want %v, got %v", svc.Key, legacy.Ulimits, svc.Ulimits)
		for _, mount := range legacy.Mounts {
			require.Equal(t, strings.TrimPrefix(mount.Source, "/"), svc.Mounts[mount.Target], svc.Key)
		}
		if legacy.Healthcheck != nil {
			require.Equal(t, legacy.Healthcheck.Cmd, mppStrings(t, svc.Ready), svc.Key)
			gap := svc.ReadyInterval
			if gap == 0 {
				gap = 5 * time.Second
			}
			require.Equal(t, time.Duration(legacy.Healthcheck.Interval), gap, svc.Key)
			require.Equal(t, legacy.Healthcheck.Retries, svc.ReadyAttempts, svc.Key)
		}
		require.Equal(t, legacy.Cmd, mppStrings(t, svc.Cmd), svc.Key)
		if svc.Key == "exporter" {
			require.Equal(t, ":9187"+legacy.Scrape, svc.Scrape)
		}
	}
}

func mppStrings(t *testing.T, value starlark.Value) []string {
	t.Helper()

	switch list := value.(type) {
	case *starlark.List:
		if list.Len() == 0 {
			return nil
		}

		out := make([]string, 0, list.Len())
		for i := range list.Len() {
			text, ok := starlark.AsString(list.Index(i))
			require.True(t, ok)
			out = append(out, text)
		}

		return out
	case nil, starlark.NoneType:
		return nil
	default:
		t.Fatalf("expected command argv, got %s", value.Type())

		return nil
	}
}

func sameMPPHostTuning(t *testing.T, old compile.Output, pack *packStand) {
	t.Helper()

	restore := decl.WithResolver(pack.thread, &fixtureResolver{stand: pack})
	defer restore()

	if len(old.Spec.HostPrep) == 0 {
		require.Empty(t, pack.bound.Stand.Hosts, "stock changes no host settings")

		return
	}
	for _, h := range pack.bound.Stand.Hosts {
		role := h.On.Role.Key
		if h.Kind == "sysfs" {
			require.Equal(t, "never", h.Value)

			continue
		}
		require.Equal(t, "sysctl", h.Kind)
		packed := pack.bound.Roles[role][0]
		var conf string
		for _, prep := range old.Spec.HostPrep {
			if prep.Role == role && prep.Kind == spec.HostPrepSysctl {
				conf = prep.Content

				break
			}
		}
		require.NotEmpty(t, conf, role)

		switch callable := h.ValuesFn.(type) {
		case starlark.Callable:
			value, err := starlark.Call(pack.thread, callable, starlark.Tuple{
				decl.MachineValue(packed.Value, packed.Role, packed.Role.Disks),
			}, nil)
			require.NoError(t, err)
			requireMPPSettingValues(t, value, conf)
		default:
			t.Fatalf("expected sizing callback for role %s", role)
		}
	}
}

func requireMPPSettingValues(t *testing.T, value starlark.Value, conf string) {
	t.Helper()

	switch dict := value.(type) {
	case *starlark.Dict:
		for _, item := range dict.Items() {
			key, ok := starlark.AsString(item[0])
			require.True(t, ok)
			want := decl.Text(item[1])
			if n, err := strconv.Atoi(want); err == nil {
				want = strconv.Itoa(n)
			}
			require.Contains(t, conf, key+" = "+want+"\n")
		}
	default:
		t.Fatalf("expected sysctl dict, got %s", value.Type())
	}
}

// Compare the declared service files against the legacy container on the same
// machine. Never print key material in assertion diagnostics.
func sameMPPFiles(t *testing.T, release mppRelease, old compile.Output, pack *packStand) {
	t.Helper()
	restore := decl.WithResolver(pack.thread, &fixtureResolver{stand: pack})
	defer restore()
	for _, svc := range pack.bound.Stand.Services {
		for _, m := range pack.bound.Roles[svc.On.Role.Key] {
			name := m.Name + "-" + string(release.kind)
			if svc.Key == "exporter" {
				name = m.Name + "-postgres-exporter"
			}
			legacy := containerNamed(t, old, name)
			got := fileContents(pack.thread, svc.Files, decl.MachineValue(m.Value, m.Role, m.Role.Disks))
			var files int
			for _, file := range legacy.Files {
				if strings.HasPrefix(file.Path, "/etc/mpp/ssh/") {
					continue
				}
				files++
			}
			require.Len(t, got, files, name)
			for _, file := range legacy.Files {
				if strings.HasPrefix(file.Path, "/etc/mpp/ssh/") {
					require.Equal(t, "mpp", svc.SSHGroup)
					require.Equal(t, "/etc/mpp/ssh", svc.SSHDir)
					continue
				}
				content, ok := got[file.Path]
				require.True(t, ok, "missing %s on %s", file.Path, name)
				want := file.Content
				for _, node := range pack.bound.All {
					want = strings.ReplaceAll(want, "${ip:"+node.Name+"}", node.Value.IP)
				}
				want = strings.ReplaceAll(want, "${ip:role:runner}", pack.bound.Roles["runner"][0].Value.IP)
				if strings.HasSuffix(file.Path, ".sh") {
					want, content = uncommentedMPP(want), uncommentedMPP(content)
				}
				require.Equal(t, want, content, "different content at %s on %s", file.Path, name)
			}
		}
	}
}

func uncommentedMPP(script string) string {
	lines := strings.Split(script, "\n")
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool { return strings.HasPrefix(line, "# ") }), "\n")
}

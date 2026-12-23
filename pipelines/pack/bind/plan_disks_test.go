package bind

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestPreviewDiskDemand(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		class       string
		defaultType string
		classes     map[string]string
		// requested is the size the launch names; zero with unnamed: it names none.
		requested float64
		unnamed   bool
		wantType  string
		wantGB    int
		refused   bool
	}{
		{name: "default type", defaultType: "network-hdd", requested: 1, wantType: "network-hdd", wantGB: 4},
		// The fixture's database machine has 8 vCPU: 800 MB/s, ten blocks.
		{
			name: "builtin SSD is nonreplicated at the machine's ceiling", class: "ssd", defaultType: "network-hdd", unnamed: true,
			wantType: "network-ssd-nonreplicated", wantGB: 930,
		},
		{
			name: "a size the launch names is not grown", class: "ssd", requested: 100,
			wantType: "network-ssd-nonreplicated", wantGB: 186,
		},
		{
			name: "data above the ceiling takes its own size", class: "ssd", requested: 1000,
			wantType: "network-ssd-nonreplicated", wantGB: 1023,
		},
		{
			name: "an installation maps ssd to network-ssd", class: "ssd", classes: map[string]string{"ssd": "network-ssd"},
			requested: 10, wantType: "network-ssd", wantGB: 12,
		},
		{
			name: "profile class and fractional size", class: "ssd", classes: map[string]string{"ssd": "network-ssd-io-m3"},
			requested: 93.5, wantType: "network-ssd-io-m3", wantGB: 186,
		},
		{
			name: "a mapped nonreplicated class reaches the ceiling too", class: "fast", classes: map[string]string{"fast": "network-ssd-nonreplicated"},
			unnamed: true, wantType: "network-ssd-nonreplicated", wantGB: 930,
		},
		{name: "unknown class", class: "network-ssd", defaultType: "network-ssd", requested: 100, refused: true},
		{name: "empty mapping", class: "ssd", classes: map[string]string{"ssd": ""}, requested: 1, refused: true},
		{name: "unknown default type", defaultType: "typo", requested: 100, refused: true},
		{name: "unknown physical type", class: "ssd", classes: map[string]string{"ssd": "typo"}, requested: 100, refused: true},
		{name: "just over an increment", defaultType: "network-ssd", requested: math.Nextafter(4, 5), wantType: "network-ssd", wantGB: 8},
		{name: "largest fast increment", defaultType: "network-ssd-io-m3", requested: 262074, wantType: "network-ssd-io-m3", wantGB: 262074},
		{name: "exact maximum", defaultType: "network-ssd", requested: 262144, wantType: "network-ssd", wantGB: 262144},
		{name: "past maximum", defaultType: "network-ssd", requested: 262145, refused: true},
		{name: "rounded beyond maximum", defaultType: "network-ssd-io-m3", requested: 262144, refused: true},
		{name: "zero", defaultType: "network-ssd", refused: true},
		{name: "not finite", defaultType: "network-ssd", requested: math.NaN(), refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			l, _ := loaded(t, nil)

			named := map[string]float64{"data": tc.requested}
			if tc.unnamed {
				named = nil
			}

			in := &spec.PackRun{
				Provider: spec.Provider{Kind: spec.ProviderYandex},
				Machines: spec.MachineDefaults{DiskType: tc.defaultType, DiskClasses: tc.classes},
				Limits:   spec.PackLimits{MaxMachines: 10},
				Binding: spec.Binding{Machines: map[string]spec.MachineBinding{
					"db":     {VCPU: 8, RAMGB: 32, Disks: named},
					"runner": {VCPU: 4, RAMGB: 16},
				}},
			}
			stand := l.Test.Stand
			l.Test.Stand = starlark.NewBuiltin("stand", func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
				value, err := starlark.Call(thread, stand, args, kwargs)
				if err != nil {
					return nil, err
				}

				parsed, err := decl.StandOf(value)
				if err != nil {
					return nil, err
				}

				parsed.Roles[0].Disks[0].Cls = tc.class

				return value, nil
			})

			plan, err := Preview(l.Thread, l.Test, l.Inputs, in)
			if tc.refused {
				require.Error(t, err)
				require.Empty(t, plan.Machines)

				return
			}

			require.NoError(t, err)
			require.Equal(t, []spec.Disk{{Name: "data", GB: tc.wantGB, Type: tc.wantType, Mount: "/data", Filesystem: "ext4"}}, plan.Machines[0].Disks)
		})
	}
}

// A nonreplicated disk is sized to its machine's own write ceiling, not to
// its data: 100 MB/s per vCPU up to 1 GB/s a machine, 82 MB/s per 93 GB
// block, the blocks shared by the machine's nonreplicated disks. Then the
// disk is no slower on a small test than on a large one of the same class.
func TestCeilingBlocks(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		cpu   int
		disks int
		want  int
	}{
		{name: "2 vCPU", cpu: 2, disks: 1, want: 3},
		{name: "4 vCPU", cpu: 4, disks: 1, want: 5},
		{name: "8 vCPU", cpu: 8, disks: 1, want: 10},
		{name: "16 vCPU reach the machine's 1 GB/s", cpu: 16, disks: 1, want: 13},
		{name: "64 vCPU stay at the machine's 1 GB/s", cpu: 64, disks: 1, want: 13},
		{name: "four disks share the ceiling", cpu: 8, disks: 4, want: 3},
		{name: "a disk is never under a block", cpu: 2, disks: 8, want: 1},
		{name: "no CPU known", cpu: 0, disks: 1, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, ceilingBlocks(tc.cpu, tc.disks))
		})
	}
}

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
		requested   float64
		wantType    string
		wantGB      int
		refused     bool
	}{
		{name: "default type", defaultType: "network-hdd", requested: 1, wantType: "network-hdd", wantGB: 4},
		{name: "builtin SSD", class: "ssd", defaultType: "network-hdd", requested: 10, wantType: "network-ssd", wantGB: 12},
		{
			name: "profile class and fractional size", class: "ssd", classes: map[string]string{"ssd": "network-ssd-io-m3"},
			requested: 93.5, wantType: "network-ssd-io-m3", wantGB: 186,
		},
		{
			name: "exact fast increment", class: "fast", classes: map[string]string{"fast": "network-ssd-nonreplicated"},
			requested: 93, wantType: "network-ssd-nonreplicated", wantGB: 93,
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
			in := &spec.PackRun{
				Provider: spec.Provider{Kind: spec.ProviderYandex},
				Machines: spec.MachineDefaults{DiskType: tc.defaultType, DiskClasses: tc.classes},
				Lineup:   spec.DefaultLineup(), Limits: spec.PackLimits{MaxMachines: 10},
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
				parsed.Roles[0].Disks[0].GB = starlark.Float(tc.requested)

				return value, nil
			})

			plan, err := Preview(l.Thread, l.Test, l.Inputs, in)
			if tc.refused {
				require.Error(t, err)
				require.Empty(t, plan.Machines)

				return
			}

			require.NoError(t, err)
			require.Equal(t, []spec.Disk{{Name: "data", GB: tc.wantGB, Type: tc.wantType, Mount: "/data"}}, plan.Machines[0].Disks)
		})
	}
}

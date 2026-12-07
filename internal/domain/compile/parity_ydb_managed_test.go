package compile_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestManagedYDBPackagesMatchProviderDemand(t *testing.T) {
	t.Parallel()

	closure, pkg := packClosure(t, t.Context(), "stroppy/ydb-managed@v0", "ydb-managed@v0")
	evaluated, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).Evaluate(t.Context(), closure, pkg)
	require.NoError(t, err)
	for _, diag := range evaluated.Diagnostics {
		require.NotEqual(t, check.SevError, diag.Severity, "%+v", diag)
	}

	for _, tc := range []struct {
		name, kind string
		values     map[string]any
	}{
		{"tpcb_dedicated", "dedicated", map[string]any{"placement": "three-zones", "node_count": 6, "storage_groups": 2}},
		{"tpcb_serverless", "serverless", map[string]any{"throttling_rcu_limit": 800, "storage_size_limit_gb": 60}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()

			legacy := map[string]any{"type": tc.kind}
			for key, value := range tc.values {
				legacy[key] = value
			}

			old, _, _ := oldStandWith(t, t.Context(), catalog.YDBManaged, catalog.Topology{ID: tc.kind, Params: legacy},
				[]json.RawMessage{json.RawMessage(`{"name":"main","workload":{"script":"tpcb/tx","scale_factor":1},"run":{"vus":8,"duration":"1m"}}`)}, nil)
			loaded := loadParityWorkload(t, "stroppy/ydb-managed@v0", tc.name, tc.values)
			input := &spec.PackRun{
				Provider: old.Spec.Provider, Machines: spec.MachineDefaults{Zone: "ru-central1-a"},
				Lineup: spec.DefaultLineup(), Limits: spec.PackLimits{MaxMachines: 10},
			}
			preview, err := bind.Preview(loaded.Thread, loaded.Test, loaded.Inputs, input)
			require.NoError(t, err)
			require.Empty(t, preview.Refusals)
			require.Equal(t, old.Spec.ManagedYDB, preview.ManagedYDB)
			require.Len(t, preview.Machines, 1)
			got, err := spec.YandexZones(spec.Run{Provider: input.Provider, ManagedYDB: preview.ManagedYDB, Machines: preview.Machines})
			require.NoError(t, err)
			want, err := spec.YandexZones(old.Spec)
			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}
}

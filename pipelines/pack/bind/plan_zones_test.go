package bind

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestNewMachinesUsesProfileZones(t *testing.T) {
	t.Parallel()
	role := &abi.Role{Key: "db", ZoneSpread: 3}
	bound := &Bound{}
	for index := range 4 {
		bound.All = append(bound.All, &Machine{Index: index + 1, Role: role, Value: &decl.Machine{}})
	}
	in := &spec.PackRun{
		Provider: spec.Provider{Kind: spec.ProviderYandex, Settings: json.RawMessage(`{"zones":["ru-central1-a","ru-central1-b","ru-central1-d"]}`)},
		Machines: spec.MachineDefaults{Zone: "ru-central1-d"},
	}
	machines, err := NewMachines(in, bound)
	require.NoError(t, err)
	var got []string
	for idx, machine := range machines {
		got = append(got, machine.Location)
		require.Equal(t, machine.Location, bound.All[idx].Value.Zone)
	}
	require.Equal(t, []string{"ru-central1-a", "ru-central1-b", "ru-central1-d", "ru-central1-a"}, got)

	in.Provider.Settings = json.RawMessage(`{"zones":["ru-central1-a","ru-central1-a","ru-central1-d"]}`)
	_, err = NewMachines(in, bound)
	require.Error(t, err)
}

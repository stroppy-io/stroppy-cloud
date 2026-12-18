package api

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A machine of the overview shows what the launch ordered while the run
// goes, and what its agent and calibration measured once the result is in.
func TestOverviewMachinesShowTheirHardware(t *testing.T) {
	t.Parallel()

	r := run.Run{Status: run.StatusRunning}
	r.Snapshot.Pack = &run.PackSnapshot{Machines: []spec.Machine{
		{Name: "db-1", Role: "db", CPU: 16, MemoryGB: 64, InstanceType: "standard-v3"},
	}}
	r.State.Machines = map[string]run.MachineState{
		"db-1": {Role: "db", Status: "ready"}, "lab-a": {Role: "runner", Status: "ready"},
	}

	ordered := overviewOf(r, false).Machines
	require.Len(t, ordered, 2)
	require.Equal(t, 16, ordered[0].Vcpu.Value)
	require.InDelta(t, 64.0, ordered[0].RAMGB.Value, 1e-9)
	require.Equal(t, "standard-v3", ordered[0].Platform.Value)
	require.False(t, ordered[1].Vcpu.Set, "a brought machine without facts shows no numbers")

	result, err := json.Marshal(spec.PackResult{Machines: []spec.MachineReport{{
		Name: "db-1", Role: "db", VCPU: 16, RAMGB: 62.8, Platform: "standard-v3",
		Facts: &spec.MachineFacts{Model: "Intel Xeon Platinum 8380"},
		Calib: &spec.Calib{EffectiveClass: "l"},
	}}})
	require.NoError(t, err)

	r.Status, r.Result = run.StatusCompleted, result

	measured := overviewOf(r, false).Machines
	require.InDelta(t, 62.8, measured[0].RAMGB.Value, 1e-9)
	require.Equal(t, "Intel Xeon Platinum 8380", measured[0].CPUModel.Value)
	require.Equal(t, "l", measured[0].HwClass.Value)
}

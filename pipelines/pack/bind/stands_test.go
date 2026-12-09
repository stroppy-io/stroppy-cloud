package bind

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// perfLab is a stand of six machines: three of the database tier (two in
// zone a), three proxies half their size; pg-1 keeps a database service
// an earlier run deployed with the package's image.
func perfLab() map[string]spec.BroughtStand {
	lab := spec.BroughtStand{ID: "perf-lab"}
	for _, pg := range []struct{ name, zone string }{{"pg-1", "a"}, {"pg-2", "a"}, {"pg-3", "b"}} {
		machine := spec.BroughtMachine{
			Name: pg.name, Labels: map[string]string{"tier": "db", "zone": pg.zone}, IP: "10.0.0.1" + pg.name[3:],
			Facts: &spec.MachineFacts{VCPU: 8, RAMGB: 32},
		}
		if pg.name == "pg-1" {
			machine.Services = []spec.BroughtService{{Name: "old-pg", Key: "svc", Image: "img:1"}}
		}
		lab.Machines = append(lab.Machines, machine)
	}
	for _, px := range []string{"px-1", "px-2", "px-3"} {
		lab.Machines = append(lab.Machines, spec.BroughtMachine{
			Name: px, Labels: map[string]string{"tier": "proxy"}, IP: "10.0.0.2" + px[3:], Facts: &spec.MachineFacts{VCPU: 4, RAMGB: 16},
		})
	}

	return map[string]spec.BroughtStand{"perf-lab": lab}
}

// A role bound to a stand's machines by name runs on them: the bound
// machines carry the stand's names and addresses, nothing is created.
func TestBindStandMachinesByName(t *testing.T) {
	t.Parallel()

	l := load(t)

	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), perfLab(), spec.Binding{
		Stands: map[string]spec.StandBinding{"db": {Stand: "perf-lab", Machines: []string{"pg-1", "pg-2"}}},
	}, 100)
	require.NoError(t, err)

	require.Len(t, bound.Roles["db"], 2)
	require.Equal(t, "pg-1", bound.Roles["db"][0].Name)
	require.Equal(t, "pg-2", bound.Roles["db"][1].Name)
	require.NotNil(t, bound.Roles["db"][0].Brought)
	require.Equal(t, "10.0.0.11", bound.Roles["db"][0].Value.IP)
	// The role's class is what it was declared as, wherever it runs.
	require.Equal(t, 8, bound.Roles["db"][0].CPU)
	// The unbound roles are created as before.
	require.Len(t, bound.Roles["runner"], 3)
	require.Nil(t, bound.Roles["runner"][0].Brought)
}

// A role bound by labels takes the first machines that match; several roles
// may share one machine of the stand.
func TestBindStandMachinesByLabels(t *testing.T) {
	t.Parallel()

	l := load(t)

	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), perfLab(), spec.Binding{
		Stands: map[string]spec.StandBinding{
			"db":     {Stand: "perf-lab", Select: map[string]string{"tier": "db", "zone": "a"}},
			"runner": {Stand: "perf-lab", Select: map[string]string{"tier": "proxy"}},
		},
	}, 100)
	require.NoError(t, err)

	// The two zone-a database machines, by name; the three proxies.
	require.Len(t, bound.Roles["db"], 2)
	require.Equal(t, "pg-1", bound.Roles["db"][0].Name)
	require.Equal(t, "pg-2", bound.Roles["db"][1].Name)
	require.Len(t, bound.Roles["runner"], 3)
	require.Equal(t, "px-1", bound.Roles["runner"][0].Name)
	// The proxies are a quarter of the runner's class: warned, not refused.
	require.Len(t, bound.Warnings, 3)

	// One machine, two roles.
	sharedL := load(t)
	shared, err := Bind(sharedL.Thread, sharedL.Test, sharedL.Inputs, profile, spec.DefaultLineup(), perfLab(), spec.Binding{
		Stands: map[string]spec.StandBinding{
			"db":     {Stand: "perf-lab", Machines: []string{"px-1", "px-2"}},
			"runner": {Stand: "perf-lab", Select: map[string]string{"tier": "proxy"}},
		},
	}, 100)
	require.NoError(t, err)
	require.Equal(t, "px-1", shared.Roles["db"][0].Name)
	require.Equal(t, "px-1", shared.Roles["runner"][0].Name)
}

// A stand that is not there, a machine that is not on it, too few matches:
// the binding names what it wanted.
func TestBindStandRefuses(t *testing.T) {
	t.Parallel()

	cases := map[string]spec.Binding{
		"unknown stand":     {Stands: map[string]spec.StandBinding{"db": {Stand: "nope", Machines: []string{"pg-1"}}}},
		"unknown machine":   {Stands: map[string]spec.StandBinding{"db": {Stand: "perf-lab", Machines: []string{"ghost"}}}},
		"too few by labels": {Stands: map[string]spec.StandBinding{"runner": {Stand: "perf-lab", Select: map[string]string{"tier": "db", "zone": "a"}}}},
		"wrong count":       {Stands: map[string]spec.StandBinding{"db": {Stand: "perf-lab", Machines: []string{"pg-1"}}}},
		"nothing named":     {Stands: map[string]spec.StandBinding{"db": {Stand: "perf-lab"}}},
	}
	for name, binding := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			l := load(t)

			_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), perfLab(), binding, 100)
			require.ErrorIs(t, err, ErrStandNotBound)
		})
	}
}

// A brought machine below the role's nominal class is a warning, not a
// refusal: the run goes on.
func TestBindStandBelowNominal(t *testing.T) {
	t.Parallel()

	l := load(t)

	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), perfLab(), spec.Binding{
		Stands: map[string]spec.StandBinding{"runner": {Stand: "perf-lab", Machines: []string{"px-1", "px-2", "px-3"}}},
	}, 100)
	require.NoError(t, err)
	require.Len(t, bound.Warnings, 3)
	require.Equal(t, "runner", bound.Warnings[0].Role)
	require.Equal(t, "px-1", bound.Warnings[0].Machine)
	require.Equal(t, 4, bound.Warnings[0].ActualVCPU)
	require.Greater(t, bound.Warnings[0].NominalVCPU, 4)
}

// With reuse, a service the stand keeps is compared with the declaration:
// the same image and ports attach, a different one refuses with the diff.
func TestBindStandReuse(t *testing.T) {
	t.Parallel()

	l := load(t)
	same := spec.Binding{Stands: map[string]spec.StandBinding{"db": {Stand: "perf-lab", Machines: []string{"pg-1", "pg-2"}, Reuse: true}}}
	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), perfLab(), same, 100)
	require.NoError(t, err)
	require.Len(t, bound.Reuse, 1)
	require.Equal(t, "svc", bound.Reuse[0].Service.Key)
	require.Equal(t, "old-pg", bound.Reuse[0].Name)

	other := perfLab()
	lab := other["perf-lab"]
	lab.Machines[0].Services[0].Image = "img:2"
	other["perf-lab"] = lab
	_, err = Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), other, same, 100)
	require.ErrorIs(t, err, ErrSpecMismatch)
	require.Contains(t, err.Error(), "svc")
	require.Contains(t, err.Error(), "img:2")
	require.Contains(t, err.Error(), "img:1")
}

// load is the package under test, loaded on a thread of this test's own:
// the stand functions run on one thread and two bindings at once refuse.
func load(t *testing.T) *host.Loaded {
	t.Helper()

	l, _ := loaded(t, map[string]any{"warehouses": 3})

	return l
}

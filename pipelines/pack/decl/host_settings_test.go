package decl

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// hostSrc declares a sysctl setting whose values are a function of the
// machine and one with fixed values.
const hostSrc = `
db = role("db")
tuned = host.sysctl(lambda m: {"vm.nr_hugepages": m.hardware.cpu * 10}, on = db)
fixed = host.sysctl({"vm.swappiness": 1, "kernel.shmmax": 2}, on = db)
d = {"vm.nr_hugepages": 4, "kernel.domainname": "db-1"}
`

// A sysctl setting's values are a dict or a function of the machine: the
// dict is read at once, the function stays for the deploy.
func TestSysctlValuesOfTheMachine(t *testing.T) {
	t.Parallel()

	g := exec(t, hostSrc)

	tuned, ok := builtins.AsPayload[*abi.HostSetting](g["tuned"])
	require.True(t, ok)
	require.Nil(t, tuned.Values)
	require.NotNil(t, tuned.ValuesFn)

	fixed, ok := builtins.AsPayload[*abi.HostSetting](g["fixed"])
	require.True(t, ok)
	require.Equal(t, map[string]string{"vm.swappiness": "1", "kernel.shmmax": "2"}, fixed.Values)
	require.Nil(t, fixed.ValuesFn)

	values, err := SysctlValues(g["d"])
	require.NoError(t, err)
	require.Equal(t, map[string]string{"vm.nr_hugepages": "4", "kernel.domainname": "db-1"}, values)
}

// A value that is not a sysctl setting is refused: a dict of another
// shape, a key that is not a kernel parameter's name, a value of another
// type, a value of more than one line.
func TestSysctlValuesRefused(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, src string
		want      error
	}{
		{"not a dict", `d = 7`, errSysctlDict},
		{"a key that is not a parameter's name", `d = {"Bad Key": 1}`, errSysctlKey},
		{"a value of another type", `d = {"vm.x": [1]}`, errSysctlValue},
		{"a value of two lines", `d = {"vm.x": "a\nb"}`, errSysctlLine},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			_, err := SysctlValues(exec(t, c.src)["d"])
			require.ErrorIs(t, err, c.want)
		})
	}
}

// A stand's plain form shows a function of the machine as one, and a fixed
// dict as before.
func TestStandPlainHostValuesOfTheMachine(t *testing.T) {
	t.Parallel()

	g := exec(t, hostSrc)
	tuned, ok := builtins.AsPayload[*abi.HostSetting](g["tuned"])
	require.True(t, ok)
	fixed, ok := builtins.AsPayload[*abi.HostSetting](g["fixed"])
	require.True(t, ok)

	plain := StandPlain(&abi.Stand{Hosts: []*abi.HostSetting{tuned, fixed}}, nil)
	hosts, ok := plain["hosts"].([]any)
	require.True(t, ok)
	require.Len(t, hosts, 2)

	first, ok := hosts[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "fn", first["values_fn"])
	require.Nil(t, first["values"])

	second, ok := hosts[1].(map[string]any)
	require.True(t, ok)
	_, has := second["values_fn"]
	require.False(t, has, "a fixed dict has no function in its plain form")
	require.Equal(t, fixed.Values, second["values"])
}

package bind

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// What a launch has to give before it binds: every role with its count,
// whether it generates the load, and its disks with what the workload
// needs — read with the machines the launch gives so far.
func TestDeclare(t *testing.T) {
	t.Parallel()

	const declared = `
def stand(i, env):
    per = env.machine("db").vcpu or 4
    return [
        role("db", count = 16 // per, disks = [disk("data", need = 10 * i.n, cls = "ssd", mount = "/data"), disk("wal", cls = "ssd", mount = "/wal")]),
        role("runner", generator = True),
    ]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("acme/x", "0.1.0", inputs = [input.int("n", default = 3)], stand = stand, run = run)
`
	l, _ := loadedWith(t, declared, nil)

	roles, err := Declare(l.Thread, l.Test, l.Inputs, profile, nil, spec.Binding{})
	require.NoError(t, err)
	require.Equal(t, []RoleNeed{
		{Key: "db", Count: 4, Disks: []DiskNeed{{Key: "data", NeedGB: 30, Class: "ssd"}, {Key: "wal", Class: "ssd"}}},
		{Key: "runner", Count: 1, Generator: true, Disks: []DiskNeed{}},
	}, roles)

	ordered, err := Declare(l.Thread, l.Test, l.Inputs, profile, nil,
		spec.Binding{Machines: map[string]spec.MachineBinding{"db": {VCPU: 8, RAMGB: 32}}})
	require.NoError(t, err)
	require.Equal(t, 2, ordered[0].Count, "the stand reads the machine the launch gives")
}

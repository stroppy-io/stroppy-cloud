package bind

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestContainerAccessRequiresDisposableMachines(t *testing.T) {
	t.Parallel()

	role := &abi.Role{Key: "db"}
	machine := &Machine{Name: "db-1", Role: role}
	bound := &Bound{
		Stand: &abi.Stand{Services: []*abi.Service{{
			Key: "server", On: &abi.Selector{Role: role, Index: -1},
			Ulimits: map[string]int64{"memlock": -1}, SecurityOpt: []string{"seccomp=unconfined"},
		}}},
		All:   []*Machine{machine},
		Roles: map[string][]*Machine{"db": {machine}},
	}
	in := &spec.PackRun{}
	require.NoError(t, CheckDedicatedContainers(in, bound))

	in.Keep = spec.Duration(time.Minute)
	require.ErrorIs(t, CheckDedicatedContainers(in, bound), ErrDedicatedContainer)
	in.Keep = 0
	machine.Brought = &spec.BroughtMachine{Name: "external-db"}
	require.ErrorIs(t, CheckDedicatedContainers(in, bound), ErrDedicatedContainer)
}

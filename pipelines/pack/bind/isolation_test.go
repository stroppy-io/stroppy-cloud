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
	require.NoError(t, CheckContainerRequirements(in, bound))

	in.Keep = spec.Duration(time.Minute)
	require.ErrorIs(t, CheckContainerRequirements(in, bound), ErrDedicatedContainer)
	in.Keep = 0
	machine.Brought = &spec.BroughtMachine{Name: "external-db"}
	err := CheckContainerRequirements(in, bound)
	require.ErrorIs(t, err, ErrDedicatedContainer)

	// The launch is answered with the reason and what it names.
	var refused *BindingError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, spec.BindContainersDisposable, refused.Reason)
	require.Equal(t, map[string]string{"key": "server", "machine": "db-1"}, refused.Params)
}

// A member of a run's TLS group gets certificates made for this run and
// mounted into a container this run creates: a service of a reused role
// keeps the certificates of an earlier run. A brought machine takes them as
// a created one does: its agent writes the files, and the run creates the
// containers they are mounted into.
func TestTLSMembersNeedContainersThisRunCreates(t *testing.T) {
	t.Parallel()

	role := &abi.Role{Key: "db"}
	machine := &Machine{Name: "db-1", Role: role}
	bound := &Bound{
		Stand: &abi.Stand{Services: []*abi.Service{{
			Key: "server", On: &abi.Selector{Role: role, Index: -1}, TLS: abi.TLS{Group: "crdb", Dir: "/certs"},
		}}},
		All:   []*Machine{machine},
		Roles: map[string][]*Machine{"db": {machine}},
	}
	in := &spec.PackRun{Keep: spec.Duration(time.Minute)}
	require.NoError(t, CheckContainerRequirements(in, bound))

	machine.Reuse = true
	err := CheckContainerRequirements(in, bound)
	require.ErrorIs(t, err, ErrTLSContainer)

	var refused *BindingError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, spec.BindTLSContainer, refused.Reason)
	require.Equal(t, map[string]string{"key": "server", "machine": "db-1"}, refused.Params)
	machine.Brought = &spec.BroughtMachine{Name: "external-db"}
	machine.Reuse = false
	require.NoError(t, CheckContainerRequirements(in, bound))
}

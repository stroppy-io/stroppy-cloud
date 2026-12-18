package bind

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind/bindtest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// bindT binds as a launch that gives every role it leaves out a 4 vCPU /
// 16 GB machine: the tests of other rules need some machine, and the
// platform itself has no default.
func bindT(
	t *testing.T, thread *starlark.Thread, test *abi.Test, inputs starlark.Value, launch Profile,
	stands map[string]spec.BroughtStand, binding spec.Binding, maxMachines int,
) (*Bound, error) {
	t.Helper()

	full, err := bindtest.Every(thread, test, inputs, launch.Provider, binding, bindtest.Reference())
	require.NoError(t, err)

	return Bind(thread, test, inputs, launch, stands, full, maxMachines)
}

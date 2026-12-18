package decl

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// env is the launch profile and the machine the launch gives a role, read
// by the package and never chosen by it: no class of a ladder to ask for.
func TestEnvReadsTheLaunchsMachine(t *testing.T) {
	t.Parallel()

	env, err := Env("yandex", "profile", "ru-central1", "run", map[string]string{"ssd": "network-ssd"}, func(string) RoleMachine { return RoleMachine{VCPU: 8, RAMGB: 32} })
	require.NoError(t, err)

	object, ok := builtins.AsObject(env, abi.TEnv)
	require.True(t, ok)
	require.Equal(t, `"yandex"`, object.Field("provider").String())
	require.Equal(t, `"run"`, object.Field("run_id").String())

	require.NotContains(t, object.AttrNames(), "cpu")
	require.NotContains(t, object.AttrNames(), "ram_gb")

	machine, err := object.Attr("machine")
	require.NoError(t, err)
	db, err := starlark.Call(&starlark.Thread{Name: "env"}, machine, starlark.Tuple{starlark.String("db")}, nil)
	require.NoError(t, err)
	got, ok := builtins.AsObject(db, abi.TRoleMachine)
	require.True(t, ok)
	require.Equal(t, "8", got.Field("vcpu").String())
	require.Equal(t, "32.0", got.Field("ram_gb").String())

	unknown, err := Env("yandex", "profile", "ru-central1", "", nil, nil)
	require.NoError(t, err)
	reference, _ := builtins.AsObject(unknown, abi.TEnv)
	machine, err = reference.Attr("machine")
	require.NoError(t, err)
	db, err = starlark.Call(&starlark.Thread{Name: "env"}, machine, starlark.Tuple{starlark.String("db")}, nil)
	require.NoError(t, err)
	got, _ = builtins.AsObject(db, abi.TRoleMachine)
	require.Equal(t, starlark.None, got.Field("vcpu"), "no launch: unknown")
}

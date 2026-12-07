package yandex

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

func TestManagedYDBDeclaration(t *testing.T) {
	t.Parallel()
	reg := abi.NewRegistry(abi.Modules(), map[string]*abi.Module{Name: Module()})
	module, err := builtins.Module(reg, Impls(), "@provider/yandex")
	require.NoError(t, err)
	thread := &starlark.Thread{Name: "managed-ydb"}
	got, err := starlark.Call(thread, module["ydb_dedicated"], starlark.Tuple{starlark.String("db")}, nil)
	require.NoError(t, err)
	obj, ok := builtins.AsObject(got, TYDBDedicated)
	require.True(t, ok)
	db, err := builtins.PayloadAs[*Database](obj)
	require.NoError(t, err)
	require.Equal(t, "dedicated", db.Spec.Type)
	require.Equal(t, 2, db.ZoneCount)
	require.Equal(t, 3, db.Spec.NodeCount)
}

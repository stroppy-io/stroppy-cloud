package yandex

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// The module's descriptors: two builtins making resources, each an object
// type the stand keeps.
func TestModule(t *testing.T) {
	t.Parallel()

	module := Module()
	require.Equal(t, "@provider/yandex", module.Name)

	bucket, ok := module.Builtin("bucket")
	require.True(t, ok)
	require.Equal(t, TBucket, bucket.Result.Ref)
	require.Len(t, bucket.Params, 2)

	database, ok := module.Builtin("ydb_serverless")
	require.True(t, ok)
	require.Equal(t, TYDBServerless, database.Result.Ref)

	require.True(t, abi.IsResourceType(TBucket))
	require.True(t, abi.IsResourceType(TYDBServerless))
	require.False(t, abi.IsResourceType(abi.TRole))
}

// Every builtin has a body and every object type its attributes.
func TestImpls(t *testing.T) {
	t.Parallel()

	module := Module()
	impls := Impls()

	for _, builtin := range module.Builtins {
		require.Contains(t, impls, builtins.Key(builtin), builtin.Name)
	}

	for _, object := range module.Objects {
		require.True(t, abi.IsResourceType(object.Name))
		require.NotEmpty(t, object.Attrs)
	}
}

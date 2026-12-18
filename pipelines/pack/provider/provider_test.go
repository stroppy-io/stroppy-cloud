// Package provider tests the built-in providers as the evaluators take
// them: the module in a registry, the resources of a stand.
package provider_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider/yandex"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A package declares the resources in stand; the stand keeps them with
// their payloads, and the st reads them as any object.
const src = `
load("@provider/yandex", "bucket", "ydb_serverless")
def stand(i, env):
    db = role("db", count = 1)
    return [db, bucket("artifacts"), ydb_serverless("warehouse"), bucket("named", name = "acme-shared")]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("x", inputs = [], stand = stand, run = run)
`

func TestResourcesInAStand(t *testing.T) {
	t.Parallel()

	files := map[string]host.File{}
	for name, content := range map[string]string{
		"pack.star": `pack(name = "acme/x", version = "0.1.0", abi = 1, exports = ["x.star"])`, "x.star": src,
	} {
		file, err := host.NewFile(name, []byte(content))
		require.NoError(t, err)
		files[name] = file
	}

	mod, err := version.ParseModule("acme/x@v0")
	require.NoError(t, err)
	ver, err := version.Parse("0.1.0")
	require.NoError(t, err)

	closure := host.Closure{}
	closure.Put(mod, ver, files)

	h := host.New(provider.Builtin(), host.DefaultLimits(), nil)
	loaded, err := h.Load(context.Background(), closure, mod, "x", nil)
	require.NoError(t, err)
	defer loaded.Stop()

	env, err := decl.Env("yandex", "default", "ru-central1", "", nil, nil)
	require.NoError(t, err)
	decls, err := starlark.Call(loaded.Thread, loaded.Test.Stand, starlark.Tuple{loaded.Inputs, env}, nil)
	require.NoError(t, err)

	stand, err := decl.StandOf(decls)
	require.NoError(t, err)
	require.Len(t, stand.Roles, 1)
	require.Len(t, stand.Resources, 3)

	require.Equal(t, yandex.TBucket, stand.Resources[0].Type)
	bucket, ok := builtins.AsObject(stand.Resources[0].Value, yandex.TBucket)
	require.True(t, ok)
	declared, err := builtins.PayloadAs[*yandex.Bucket](bucket)
	require.NoError(t, err)
	require.Equal(t, &yandex.Bucket{Key: "artifacts"}, declared)

	require.Equal(t, yandex.TYDBServerless, stand.Resources[1].Type)
	database, ok := builtins.AsObject(stand.Resources[1].Value, yandex.TYDBServerless)
	require.True(t, ok)
	serverless, err := builtins.PayloadAs[*yandex.Database](database)
	require.NoError(t, err)
	// The declaration's defaults are the catalog's; the endpoint and the
	// zone demand are filled in when the run binds.
	require.Equal(t, &yandex.Database{Key: "warehouse", Spec: spec.ManagedYDB{
		Type: "serverless", LocationID: "ru-central1", StorageSizeLimitGB: 50,
	}}, serverless)

	named, ok := builtins.AsObject(stand.Resources[2].Value, yandex.TBucket)
	require.True(t, ok)
	require.Equal(t, "named", named.Key())

	// The endpoint is a field the interpreter fills in: empty until then.
	endpoint, _ := starlark.AsString(bucket.Field("endpoint"))
	require.Empty(t, endpoint)
}

// The registry of the whole ABI knows the provider beside the core modules.
func TestRegistryKnowsProviders(t *testing.T) {
	t.Parallel()

	registry := abi.NewRegistry(abi.Modules(), provider.Modules())
	_, ok := registry.Module("@provider/yandex")
	require.True(t, ok)
	require.Contains(t, provider.Builtin(), "yandex")
}

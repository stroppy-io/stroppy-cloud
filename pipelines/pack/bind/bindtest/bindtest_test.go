package bindtest_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind/bindtest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const packSrc = `pack(name = "acme/x", version = "0.1.0", abi = 1, exports = ["x.star"])`

const src = `
load("@stand", "role")
load("@test", "seconds", "step")
def stand(i, env):
    return [role("db", count = 2), role("runner", generator = True), role("lab")]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = step("run"))
x = test("x", inputs = [], stand = stand, run = run)
`

// Every orders the machine for each role left unordered, keeps what the
// binding orders and leaves a stand's role to the stand.
func TestEvery(t *testing.T) {
	t.Parallel()

	files := map[string]host.File{}
	for name, content := range map[string]string{"pack.star": packSrc, "x.star": src} {
		file, err := host.NewFile(name, []byte(content))
		require.NoError(t, err)
		files[name] = file
	}

	pkg, err := version.ParseModule("acme/x@v0")
	require.NoError(t, err)
	ver, err := version.Parse("0.1.0")
	require.NoError(t, err)

	closure := host.Closure{}
	closure.Put(pkg, ver, files)

	loaded, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).Load(t.Context(), closure, pkg, "x", nil)
	require.NoError(t, err)
	t.Cleanup(loaded.Stop)

	big := spec.MachineBinding{VCPU: 32, RAMGB: 64}
	binding, err := bindtest.Every(loaded.Thread, loaded.Test, loaded.Inputs, "yandex", spec.Binding{
		Machines: map[string]spec.MachineBinding{"runner": big},
		Stands:   map[string]spec.StandBinding{"lab": {Stand: "lab"}},
	}, bindtest.Reference())
	require.NoError(t, err)
	require.Equal(t, map[string]spec.MachineBinding{"db": bindtest.Reference(), "runner": big}, binding.Machines)
}

package decl

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// A disk is sized by the launch (`gb`) or by what the workload needs
// (`need`, then also its least size). A disk with neither has no size.
func TestDiskSize(t *testing.T) {
	t.Parallel()

	require.ErrorContains(t, execErr(t, `d = disk("data", mount = "/data")`), `disk "data": give gb or need`)

	for _, tc := range []struct {
		name string
		src  string
		gb   float64
		need float64
	}{
		{name: "the need alone is the size", src: `d = disk("data", need = 30)`, gb: 30, need: 30},
		{name: "a size alone has no least", src: `d = disk("data", gb = 45)`, gb: 45},
		{name: "the launch's size over the need", src: `d = disk("data", gb = 45, need = 30)`, gb: 45, need: 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			globals, err := starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "test"}, "x.star", tc.src, predeclared(t))
			require.NoError(t, err)

			object, ok := builtins.AsObject(globals["d"], abi.TDisk)
			require.True(t, ok)

			disk, err := of[*abi.DiskDecl](object)
			require.NoError(t, err)

			gb, _ := builtins.Number(disk.GB)
			require.InDelta(t, tc.gb, gb, 0)

			if tc.need == 0 {
				require.True(t, builtins.IsNone(disk.Need))

				return
			}

			need, _ := builtins.Number(disk.Need)
			require.InDelta(t, tc.need, need, 0)
		})
	}
}

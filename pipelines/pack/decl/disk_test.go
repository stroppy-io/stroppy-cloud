package decl

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// A disk names what the workload needs, or nothing: the launch sizes it.
// A package gives no size of its own.
func TestDiskNeed(t *testing.T) {
	t.Parallel()

	require.ErrorContains(t, execErr(t, `d = disk("data", gb = 45)`), "gb")

	for _, tc := range []struct {
		name string
		src  string
		need float64
	}{
		{name: "the need", src: `d = disk("data", need = 30)`, need: 30},
		{name: "no need: the launch sizes it", src: `d = disk("data", mount = "/data")`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			globals, err := starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "test"}, "x.star", tc.src, predeclared(t))
			require.NoError(t, err)

			object, ok := builtins.AsObject(globals["d"], abi.TDisk)
			require.True(t, ok)

			disk, err := of[*abi.DiskDecl](object)
			require.NoError(t, err)

			if tc.need == 0 {
				require.True(t, builtins.IsNone(disk.Need))

				return
			}

			need, _ := builtins.Number(disk.Need)
			require.InDelta(t, tc.need, need, 0)
		})
	}
}

// A new disk is formatted with ext4 unless the package names xfs.
func TestDiskFilesystem(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]string{
		`d = disk("data", mount = "/data")`:             "ext4",
		`d = disk("data", mount = "/data", fs = "xfs")`: "xfs",
	} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()

			globals, err := starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "test"}, "x.star", src, predeclared(t))
			require.NoError(t, err)

			object, ok := builtins.AsObject(globals["d"], abi.TDisk)
			require.True(t, ok)

			disk, err := of[*abi.DiskDecl](object)
			require.NoError(t, err)
			require.Equal(t, want, disk.FS)
		})
	}

	require.ErrorContains(t, execErr(t, `d = disk("data", fs = "btrfs")`), "fs")
}

// A role names no machine: the launch gives it.
func TestRoleNamesNoMachine(t *testing.T) {
	t.Parallel()

	require.ErrorContains(t, execErr(t, `r = role("db", size = "m")`), "size")
	require.ErrorContains(t, execErr(t, `r = role("db", mem = "highcpu")`), "mem")
}

// The disks of a created role: the launch's size, else the need; a size
// below the need is the platform's refusal on the binding's disk; a disk
// with neither is ErrDiskNotSized, naming the disk.
func TestDiskSizes(t *testing.T) {
	t.Parallel()

	role := &abi.Role{Key: "db", Disks: []*abi.DiskDecl{
		{Key: "data", Need: starlark.MakeInt(30)},
		{Key: "wal", Need: starlark.None},
	}}
	thread := &starlark.Thread{Name: "test"}

	sizes, refusals, err := DiskSizes(thread, role, starlark.None, map[string]float64{"wal": 10})
	require.NoError(t, err)
	require.Equal(t, map[string]float64{"data": 30, "wal": 10}, sizes)
	require.Empty(t, refusals)

	_, refusals, err = DiskSizes(thread, role, starlark.None, map[string]float64{"data": 20, "wal": 10})
	require.NoError(t, err)
	require.Len(t, refusals, 1)
	require.Equal(t, "machines.db.disks.data", refusals[0].Field)
	require.Equal(t, map[string]string{"role": "db", "disk": "data", "need_gb": "30", "have_gb": "20"}, refusals[0].Params)

	_, _, err = DiskSizes(thread, role, starlark.None, nil)
	require.ErrorIs(t, err, ErrDiskNotSized)
	require.Equal(t, "wal", UnsizedDisk(err))
}

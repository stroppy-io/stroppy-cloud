package bind

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// mountsSrc declares a role with a data disk and a service mounting a
// directory under it.
const mountsSrc = `
s = step("run", expected = minutes(1))
m = measure("m", unit = "ms", better = "lower")
def stand(i, env):
    db = role("db", disks = [disk("data", gb = 10, mount = "/data")])
    ok = service("ok", on = db.first(), image = "x", mounts = {"/var/lib/d": "data/d"})
    return [db, ok]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s)
x = test("x", inputs = [], stand = stand, steps = [s], measures = [m], run = run)
`

// loadedSrc loads a test module beside the fixture package's manifest.
func loadedSrc(t *testing.T, src string) (*host.Loaded, *host.Host) {
	t.Helper()

	file, err := host.NewFile("x.star", []byte(src))
	require.NoError(t, err)
	manifest, err := host.NewFile("pack.star", []byte(packSrc))
	require.NoError(t, err)

	mod, err := version.ParseModule("acme/x@v0")
	require.NoError(t, err)
	ver, err := version.Parse("0.1.0")
	require.NoError(t, err)

	closure := host.Closure{}
	closure.Put(mod, ver, map[string]host.File{"pack.star": manifest, "x.star": file})

	h := host.New(nil, host.DefaultLimits(), nil)
	l, err := h.Load(context.Background(), closure, mod, "x", map[string]any{})
	require.NoError(t, err)
	t.Cleanup(l.Stop)

	return l, h
}

// A mount of a disk the role has binds on created machines.
func TestMountsOfTheRoleBind(t *testing.T) {
	t.Parallel()

	l, _ := loadedSrc(t, mountsSrc)

	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.NoError(t, err)
	require.Len(t, bound.Roles["db"], 1)
	require.Nil(t, bound.Roles["db"][0].Brought)
}

// A mount of a disk the role lacks is refused before anything is created.
func TestMountOfUnknownDiskRefused(t *testing.T) {
	t.Parallel()

	src := withMount(t, mountsSrc, `"data/d"`, `"other/d"`)
	l, _ := loadedSrc(t, src)

	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.ErrorIs(t, err, ErrMount)
}

// A mount on a brought machine whose owner gave no data directory is
// refused: the platform owns the host side of a mount and has no place for
// it there.
func TestMountOnBroughtMachineRefused(t *testing.T) {
	t.Parallel()

	l, _ := loadedSrc(t, mountsSrc)

	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), perfLab(), spec.Binding{
		Stands: map[string]spec.StandBinding{"db": {Stand: "perf-lab", Machines: []string{"pg-1"}}},
	}, 100)
	require.ErrorIs(t, err, ErrMount)
}

// A mount on a brought machine binds when its owner gave the platform a
// data directory at enrollment.
func TestMountOnBroughtMachineWithDataDirBinds(t *testing.T) {
	t.Parallel()

	l, _ := loadedSrc(t, mountsSrc)

	lab := perfLab()
	given := lab["perf-lab"]
	given.Machines[0].DataDir = "/srv/stroppy"
	lab["perf-lab"] = given

	bound, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), lab, spec.Binding{
		Stands: map[string]spec.StandBinding{"db": {Stand: "perf-lab", Machines: []string{"pg-1"}}},
	}, 100)
	require.NoError(t, err)
	require.Equal(t, "/srv/stroppy", bound.Roles["db"][0].Brought.DataDir)
}

// withMount swaps one occurrence in a source.
func withMount(t *testing.T, source, old, replacement string) string {
	t.Helper()

	require.Equal(t, 1, strings.Count(source, old))

	return strings.Replace(source, old, replacement, 1)
}

// overlapSrc declares two services of one role whose mounts nest.
const overlapSrc = `
s = step("run", expected = minutes(1))
m = measure("m", unit = "ms", better = "lower")
def stand(i, env):
    db = role("db", disks = [disk("data", gb = 10, mount = "/data")])
    whole = service("whole", on = db.first(), image = "x", mounts = {"/var/lib/whole": "data"})
    part = service("part", on = db.first(), image = "x", mounts = {"/var/lib/part": "data/pg"})
    return [db, whole, part]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s)
x = test("x", inputs = [], stand = stand, steps = [s], measures = [m], run = run)
`

// rolesSrc declares two roles with a data disk each: paths that would nest
// within one role do not across two.
const rolesSrc = `
s = step("run", expected = minutes(1))
m = measure("m", unit = "ms", better = "lower")
def stand(i, env):
    db = role("db", disks = [disk("data", gb = 10, mount = "/data")])
    px = role("px", disks = [disk("data", gb = 10, mount = "/data")])
    whole = service("whole", on = db.first(), image = "x", mounts = {"/var/lib/whole": "data"})
    part = service("part", on = px.first(), image = "x", mounts = {"/var/lib/part": "data/pg"})
    return [db, px, whole, part]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s)
x = test("x", inputs = [], stand = stand, steps = [s], measures = [m], run = run)
`

// sharedSrc declares two services sharing one leaf.
const sharedSrc = `
s = step("run", expected = minutes(1))
m = measure("m", unit = "ms", better = "lower")
def stand(i, env):
    db = role("db", disks = [disk("data", gb = 10, mount = "/data")])
    one = service("one", on = db.first(), image = "x", mounts = {"/var/lib/one": "data/pg"})
    two = service("two", on = db.first(), image = "x", mounts = {"/var/lib/two": "data/pg"})
    return [db, one, two]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s)
x = test("x", inputs = [], stand = stand, steps = [s], measures = [m], run = run)
`

// A mount under another mount of the same role is refused: a container
// writing the upper directory could redirect the lower one's path.
func TestMountsOverlapRefused(t *testing.T) {
	t.Parallel()

	l, _ := loadedSrc(t, overlapSrc)

	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.ErrorIs(t, err, ErrMountOverlap)
}

// Each role has its own disks: the same paths on two roles do not nest.
func TestMountsOfDifferentRolesDoNotOverlap(t *testing.T) {
	t.Parallel()

	l, _ := loadedSrc(t, rolesSrc)

	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.NoError(t, err)
}

// The same leaf may be shared: a bind of a real directory exposes nothing
// beyond it.
func TestSharedLeafMountsBind(t *testing.T) {
	t.Parallel()

	l, _ := loadedSrc(t, sharedSrc)

	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.NoError(t, err)
}

// A mount under what a kept service of the stand still writes is refused.
func TestKeptServiceMountOverlapRefused(t *testing.T) {
	t.Parallel()

	l, _ := loadedSrc(t, withMount(t, mountsSrc, `"data/d"`, `"data/pg/x"`))

	lab := perfLab()
	kept := lab["perf-lab"]
	kept.Machines[0].Services[0].Mounts = []string{"data/pg"}
	lab["perf-lab"] = kept

	_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), lab, spec.Binding{
		Stands: map[string]spec.StandBinding{"db": {Stand: "perf-lab", Machines: []string{"pg-1"}}},
	}, 100)
	require.ErrorIs(t, err, ErrMountOverlap)
}

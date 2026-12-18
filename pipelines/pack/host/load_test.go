package host

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

// standOf evaluates the test's stand on the run thread.
func standOf(t *testing.T, loaded *Loaded) *abi.Stand {
	t.Helper()

	env, err := decl.Env("yandex", "default", "ru-central1", "", nil, nil)
	require.NoError(t, err)

	decls, err := starlark.Call(loaded.Thread, loaded.Test.Stand, starlark.Tuple{loaded.Inputs, env}, nil)
	require.NoError(t, err)

	stand, err := decl.StandOf(decls)
	require.NoError(t, err)

	return stand
}

// stOf is the st record of a stand with no machines bound.
func stOf(stand *abi.Stand) starlark.Value {
	return builtins.NewObject(abi.TSt, "", decl.StandFields(stand, map[string][]starlark.Value{}, nil, starlark.None), nil, nil, abi.Position{})
}

// Load is the interpreter's pass: the test with its live functions and the
// inputs record of the run's values; the stand evaluates on its thread.
func TestLoad(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := New(nil, DefaultLimits(), nil)

	loaded, err := h.Load(ctx, closure(t), pkg(), "x", map[string]any{"warehouses": 10})
	require.NoError(t, err)
	defer loaded.Stop()

	require.Equal(t, "x", loaded.Test.Key)
	require.Equal(t, "stroppy/x@0.1.0/x.star", loaded.Test.Module)
	require.Equal(t, "0.1.0", loaded.Manifest.Version)
	require.NotNil(t, loaded.Inputs)
	require.NotNil(t, loaded.Test.Run)

	stand := standOf(t, loaded)
	require.Len(t, stand.Roles, 1)
	require.Len(t, stand.Services, 1)
	require.Len(t, stand.Links, 1)
}

func TestLoadErrors(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := New(nil, DefaultLimits(), nil)

	_, err := h.Load(ctx, closure(t), pkg(), "nope", nil)
	require.ErrorIs(t, err, ErrNoSuchTest)

	// warehouses has min = 1.
	_, err = h.Load(ctx, closure(t), pkg(), "x", map[string]any{"warehouses": 0})
	require.ErrorIs(t, err, ErrLoadFailed)

	broken := closure(t)
	mod := broken[pkg().String()]
	file, err := NewFile("pack.star", []byte("pack(name = "))
	require.NoError(t, err)
	mod.Files["pack.star"] = file

	_, err = h.Load(ctx, broken, pkg(), "x", nil)
	require.ErrorIs(t, err, ErrLoadFailed)

	var loadErr *LoadError
	require.ErrorAs(t, err, &loadErr)
	require.NotEmpty(t, loadErr.Diagnostics)
}

// An exported file that does not evaluate leaves no test to find: a launch
// is told why the file failed, not that its test is missing. The second
// answer sent a reader looking for a lost test where a package did not load.
func TestLoadTellsWhyAnExportDidNotEvaluate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := New(nil, DefaultLimits(), nil)

	broken := closure(t)
	file, err := NewFile("x.star", []byte("nope()\n"))
	require.NoError(t, err)
	broken[pkg().String()].Files["x.star"] = file

	_, err = h.Load(ctx, broken, pkg(), "x", nil)

	require.ErrorIs(t, err, ErrLoadFailed)
	require.NotErrorIs(t, err, ErrNoSuchTest)

	var failed *LoadError
	require.ErrorAs(t, err, &failed)
	require.Contains(t, failed.Summary(), "x.star:")
	require.Contains(t, failed.Summary(), "nope")
}

// A stand's `fail` is the package refusing the launch in its own words: a
// run's load answers the words alone, without the diagnostic a package
// author reads. Any other failure of the stand stays a load error.
func TestLoadRefusedByTheStand(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	h := New(nil, DefaultLimits(), nil)

	refusing := closure(t)
	// The bug sits one call deep, where the diagnostic carries a call stack.
	source := strings.Replace(xSrc, "def stand(i, env):\n", `def buggy(i):
    return [role("db", count = i.nope)]
def stand(i, env):
    if i.warehouses == 5:
        fail("five warehouses build no stand")
    if i.warehouses == 6:
        return buggy(i)
`, 1)
	require.NotEqual(t, xSrc, source)
	file, err := NewFile("x.star", []byte(source))
	require.NoError(t, err)
	refusing[pkg().String()].Files["x.star"] = file

	_, err = h.Load(ctx, refusing, pkg(), "x", map[string]any{"warehouses": 5})

	var refused *StandRefusalError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, "five warehouses build no stand", refused.Cause)
	require.NotErrorIs(t, err, ErrLoadFailed)

	_, err = h.Load(ctx, refusing, pkg(), "x", map[string]any{"warehouses": 6})
	require.ErrorIs(t, err, ErrLoadFailed)
	require.NotErrorAs(t, err, &refused)

	// A bug is told to a launch at its position; the call stack stays with
	// the package author's diagnostic.
	var failed *LoadError
	require.ErrorAs(t, err, &failed)
	require.Contains(t, err.Error(), "Traceback")
	require.Contains(t, failed.Summary(), "x.star:")
	require.Contains(t, failed.Summary(), "evaluation_failed")
	require.Contains(t, failed.Summary(), "nope")
	require.NotContains(t, failed.Summary(), "Traceback")
}

// The acting ctx bodies: a loaded run calls ctx.sleep through the host's
// Ctx, and without them the call refuses.
func TestLoadBindsCtx(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	steps := 0
	h := New(nil, DefaultLimits(), nil)
	h.Ctx = builtins.Impls{
		abi.ModCtx + ".ctx.sleep": func(_ *starlark.Thread, _ map[string]starlark.Value) (starlark.Value, error) {
			steps++

			return starlark.None, nil
		},
		abi.ModCtx + ".ctx.fail": func(thread *starlark.Thread, _ map[string]starlark.Value) (starlark.Value, error) {
			thread.Cancel("fail")

			return starlark.None, nil
		},
	}

	loaded, err := h.Load(ctx, closure(t), pkg(), "x", nil)
	require.NoError(t, err)
	defer loaded.Stop()

	module, err := builtins.Module(h.Reg, h.Ctx, abi.ModCtx)
	require.NoError(t, err)

	// The fixture's run opens its step once and then fails: the cancel is the fail.
	_, err = starlark.Call(loaded.Thread, loaded.Test.Run, starlark.Tuple{module["ctx"], loaded.Inputs, stOf(standOf(t, loaded))}, nil)
	require.Error(t, err)
	require.Equal(t, 1, steps)

	// Without the bodies the same call refuses at ctx.sleep.
	plain := New(nil, DefaultLimits(), nil)
	plain.Ctx = nil

	unbound, err := plain.Load(ctx, closure(t), pkg(), "x", nil)
	require.NoError(t, err)
	defer unbound.Stop()

	free, err := builtins.Module(plain.Reg, nil, abi.ModCtx)
	require.NoError(t, err)

	_, err = starlark.Call(unbound.Thread, unbound.Test.Run, starlark.Tuple{free["ctx"], unbound.Inputs, stOf(standOf(t, unbound))}, nil)
	require.Error(t, err)
}

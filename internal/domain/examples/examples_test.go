package examples_test

import (
	"fmt"
	"path"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/examples"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Every example starts as it is: its inputs pass the test's form, the stand
// binds on a provider profile and the test's own can_start raises no
// refusal. The tests are read from the repository, as `stroppy/*` are
// published from it.
func TestEveryExampleStartsAsItIs(t *testing.T) {
	t.Parallel()

	for _, e := range examples.Gallery {
		t.Run(e.ID, func(t *testing.T) {
			t.Parallel()

			dir := filepath.Join("..", "..", "..", "tests", path.Base(e.Name()))
			source := resolve.DirSource{Root: filepath.Join("..", "..", "..", "packs")}
			test, resolved, err := resolve.Dir(t.Context(), source, dir)
			require.NoError(t, err)
			require.Equal(t, e.Test, test.String(), "the example tracks the line the repository publishes")

			h := host.New(provider.Builtin(), host.DefaultLimits(), nil)

			loaded, err := h.Load(t.Context(), resolved.Closure, test, e.Inputs)
			require.NoError(t, err)
			t.Cleanup(loaded.Stop)

			bound, err := bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs, bind.Profile{
				RunID: "example-" + e.ID, Provider: "yandex", Name: "examples", Region: "ru-central1-a",
				DiskClasses: map[string]string{"ssd": "network-ssd"},
			}, nil, spec.Binding{Machines: e.Machines}, 100)
			require.NoError(t, err)

			// The machines are bound; the platform gives each its address
			// once it runs.
			for index, machine := range bound.All {
				machine.Value.IP = fmt.Sprintf("10.0.0.%d", index+1)
			}

			bound.RefreshStand()

			refusals, err := bind.Refusals(loaded.Thread, loaded.Test, bound)
			require.NoError(t, err)
			require.Empty(t, refusals)
		})
	}
}

// The gallery is a vocabulary: its ids are unique and each tracks a line
// of a test.
func TestGalleryIsWellFormed(t *testing.T) {
	t.Parallel()

	require.NotEmpty(t, examples.Gallery)

	ids := map[string]bool{}
	for _, e := range examples.Gallery {
		require.False(t, ids[e.ID], "the id %q is listed twice", e.ID)
		ids[e.ID] = true

		require.Regexp(t, `^[a-z0-9-]+/[a-z0-9-]+$`, e.Name(), "%s: the name of %q", e.ID, e.Test)
		require.Contains(t, e.Test, "@v", "%s: an example tracks a major line", e.ID)
	}

	for id := range examples.Gallery {
		_, found := examples.Get(examples.Gallery[id].ID)
		require.True(t, found)
	}

	_, found := examples.Get("no-such-example")
	require.False(t, found)
}

func TestListNarrowsToATest(t *testing.T) {
	t.Parallel()

	var tpcc []string
	for _, e := range examples.List("stroppy/tpcc-postgres") {
		tpcc = append(tpcc, e.ID)
	}

	require.Equal(t, []string{"tpcc-postgres-smoke", "tpcc-postgres-standard"}, tpcc)
	require.Len(t, examples.List(""), len(examples.Gallery))
	require.Empty(t, examples.List("acme/nothing"))
}

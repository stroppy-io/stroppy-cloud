package examples_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/dbkind"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/examples"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Every example starts as it is: its inputs pass the test's form, the stand
// binds on a provider profile and the test's own can_start raises no
// refusal. The packages are read from the repository, as `stroppy/*` are
// published from it.
func TestEveryExampleStartsAsItIs(t *testing.T) {
	t.Parallel()

	for _, e := range examples.Gallery {
		t.Run(e.ID, func(t *testing.T) {
			t.Parallel()

			at := strings.Index(e.Test, "@")
			slash := strings.Index(e.Test[at:], "/")
			pkg, err := version.ParseModule(e.Test[:at+slash])
			require.NoError(t, err)
			key := e.Test[at+slash+1:]

			root := filepath.Join("..", "..", "..", "packs")
			files, err := resolve.ReadDir(filepath.Join(root, pkg.String()))
			require.NoError(t, err)

			resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: root}, pkg, files, nil)
			require.NoError(t, err)

			h := host.New(provider.Builtin(), host.DefaultLimits(), nil)

			loaded, err := h.Load(t.Context(), resolved.Closure, pkg, key, e.Inputs)
			require.NoError(t, err)
			t.Cleanup(loaded.Stop)

			bound, err := bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs, bind.Profile{
				RunID: "example-" + e.ID, Provider: "yandex", Name: "examples", Region: "ru-central1-a",
				DiskClasses: map[string]string{"ssd": "network-ssd"},
			}, spec.DefaultLineup(), nil, spec.Binding{}, 100)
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

// The gallery is a vocabulary: its ids are unique and name an engine the
// catalog knows.
func TestGalleryIsWellFormed(t *testing.T) {
	t.Parallel()

	require.NotEmpty(t, examples.Gallery)

	kinds := map[catalog.DatabaseKind]bool{}
	for _, d := range dbkind.Databases() {
		kinds[d.Kind] = true
	}

	ids := map[string]bool{}
	for _, e := range examples.Gallery {
		require.False(t, ids[e.ID], "the id %q is listed twice", e.ID)
		ids[e.ID] = true

		require.True(t, kinds[catalog.DatabaseKind(e.DBKind)], "%s: unknown engine %q", e.ID, e.DBKind)
		require.Contains(t, e.Test, "@v", "%s: an example tracks a major line", e.ID)
	}

	for id := range examples.Gallery {
		_, found := examples.Get(examples.Gallery[id].ID)
		require.True(t, found)
	}

	_, found := examples.Get("no-such-example")
	require.False(t, found)
}

func TestListNarrowsToAnEngine(t *testing.T) {
	t.Parallel()

	var mysql []string
	for _, e := range examples.List("mysql") {
		mysql = append(mysql, e.ID)
	}

	require.Equal(t, []string{"tpcb-mysql"}, mysql)
	require.Len(t, examples.List(""), len(examples.Gallery))
	require.Empty(t, examples.List("oracle"))
}

package cli

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
)

// What `pack new` writes passes the checks of publishing and its own tests
// as it is.
func TestNewTemplatesPublish(t *testing.T) {
	t.Parallel()

	for _, kind := range []string{"package", "test"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			tree := t.TempDir()
			dir := filepath.Join(tree, "web-check")
			require.NoError(t, packNew([]string{kind, "acme/web-check", dir}, &bytes.Buffer{}))

			module, resolved, err := resolve.Dir(t.Context(), resolve.DirSource{Root: tree}, dir)
			require.NoError(t, err)
			require.Equal(t, kind, string(resolved.Pack.Kind))

			engine := host.New(provider.Builtin(), host.DefaultLimits(), nil)

			evaluated, err := engine.Evaluate(t.Context(), resolved.Closure, module)
			require.NoError(t, err)
			require.Empty(t, evaluated.Diagnostics)

			result, err := engine.TestPackage(t.Context(), resolved.Closure, module, dir, nil)
			require.NoError(t, err)
			require.NotEmpty(t, result.Tests)

			for _, testCase := range result.Tests {
				require.True(t, testCase.OK, testCase.Error)
			}
		})
	}
}

func TestNewRefusesWhatItCannotName(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, packNew([]string{"test", "acme/web", dir}, &bytes.Buffer{}))

	require.ErrorIs(t, packNew([]string{"package", "acme/web", dir}, &bytes.Buffer{}), errTaken)
	require.ErrorIs(t, packNew([]string{"acme/web"}, &bytes.Buffer{}), errUsageNew)
	require.ErrorIs(t, packNew([]string{"suite", "acme/web", dir}, &bytes.Buffer{}), errUsageNew)
}

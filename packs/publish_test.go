package packs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Every shipped package passes the publication checks, not only those the
// v0.7 inventory names: a new package learns of its errors here, not from
// the registry's refusal.
func TestEveryPackagePublishes(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(filepath.Join("stroppy"))
	require.NoError(t, err)

	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasSuffix(entry.Name(), "@v0") {
			continue
		}

		path := "stroppy/" + entry.Name()
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			pkg, err := version.ParseModule(path)
			require.NoError(t, err)
			files, err := resolve.ReadDir(filepath.FromSlash(path))
			require.NoError(t, err)
			resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: "."}, pkg, files, nil)
			require.NoError(t, err)

			report, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).Evaluate(t.Context(), resolved.Closure, pkg)
			require.NoError(t, err)

			var errors []string
			for _, diagnostic := range report.Diagnostics {
				if diagnostic.Severity == check.SevError {
					errors = append(errors, diagnostic.String())
				}
			}
			require.Empty(t, errors, "%s publishes without errors", path)
		})
	}
}

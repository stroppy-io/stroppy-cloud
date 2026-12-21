package packs_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The fixture inventories the v0.7.71 catalog independently of its compiler.
func TestV07PackCoverage(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("testdata/v07-pack-coverage.json")
	require.NoError(t, err)

	var cells map[string][]string
	require.NoError(t, json.Unmarshal(raw, &cells))
	require.Len(t, cells, 220)

	expected := map[string][]string{}
	addresses := map[string]bool{}
	for cell, tests := range cells {
		require.NotEmpty(t, tests, "%s has no package test", cell)
		for _, address := range tests {
			require.False(t, addresses[address], "%s is mapped more than once", address)
			addresses[address] = true
			path, key, found := strings.Cut(address, "@v0/")
			require.True(t, found && key != "", address)
			pkg := path + "@v0"
			expected[pkg] = append(expected[pkg], key)
		}
	}

	require.Len(t, addresses, 262)

	for _, path := range slices.Sorted(maps.Keys(expected)) {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			pkg, err := version.ParseModule(path)
			require.NoError(t, err)
			files, err := resolve.ReadDir(filepath.FromSlash(path))
			require.NoError(t, err)
			resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: "."}, pkg, files, nil)
			require.NoError(t, err)

			h := host.New(provider.Builtin(), host.DefaultLimits(), nil)
			report, err := h.Evaluate(t.Context(), resolved.Closure, pkg)
			require.NoError(t, err)

			var errors []string
			for _, diagnostic := range report.Diagnostics {
				if diagnostic.Severity == check.SevError {
					errors = append(errors, diagnostic.String())
				}
			}
			require.Empty(t, errors, "the package publishes without errors")

			actual := make([]string, 0, len(report.Tests))
			for _, test := range report.Tests {
				actual = append(actual, test.Key)
			}

			// Every v0.7 cell is a test of the package; a test v0.7 had no cell
			// for (a mode it never ran) is the package's own.
			require.Subset(t, actual, expected[path])
			for _, key := range slices.Sorted(slices.Values(expected[path])) {
				t.Run(key, func(t *testing.T) {
					t.Parallel()

					loader := host.New(provider.Builtin(), host.DefaultLimits(), nil)
					loaded, err := loader.Load(t.Context(), resolved.Closure, pkg, key, nil)
					require.NoError(t, err)
					t.Cleanup(loaded.Stop)
				})
			}
		})
	}
}

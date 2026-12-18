package packs_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind/bindtest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Every test's stand at its defaults claims no port twice on a machine:
// containers share the host's network, so the second listener — a service,
// a metrics port, the platform's node exporter — could not start.
func TestStandsClaimEveryPortOnce(t *testing.T) {
	t.Parallel()

	dirs, err := filepath.Glob("stroppy/*@v0")
	require.NoError(t, err)

	profile := bind.Profile{Provider: "yandex", Name: "default", Region: "ru-central1"}
	// The inputs a package requires without a default.
	required := map[string]map[string]any{"stroppy/iceberg@v0": {"image": "x"}}

	for _, dir := range dirs {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()

			pkg, err := version.ParseModule(filepath.ToSlash(dir))
			require.NoError(t, err)
			files, err := resolve.ReadDir(dir)
			require.NoError(t, err)
			resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: "."}, pkg, files, nil)
			require.NoError(t, err)

			report, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).Evaluate(t.Context(), resolved.Closure, pkg)
			require.NoError(t, err)

			for _, test := range report.Tests {
				loaded, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).
					Load(t.Context(), resolved.Closure, pkg, test.Key, required[filepath.ToSlash(dir)])
				require.NoError(t, err)

				binding, err := bindtest.Every(loaded.Thread, loaded.Test, loaded.Inputs, profile.Provider, spec.Binding{}, bindtest.Reference())
				require.NoError(t, err)

				_, err = bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs, profile, nil, binding, len(report.Tests)+1000)
				loaded.Stop()
				require.NotErrorIs(t, err, bind.ErrPortConflict, test.Key)
			}
		})
	}
}

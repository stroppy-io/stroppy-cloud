package run

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A package run's snapshot keeps the inputs it was launched with, without
// their secrets: what a comparison may show later, when the release that
// declared them need not be read again.
func TestPackRowKeepsVisibleInputs(t *testing.T) {
	t.Parallel()

	schema := json.RawMessage(`{"fields":[{"name":"warehouses"},{"name":"dsn","secret":true}]}`)
	input := &packrun.Input{
		ID: uuid.New(), Namespace: "ns", PinnedTest: "acme/x@v0/1.0.0/x",
		Run: spec.PackRun{Inputs: map[string]any{"warehouses": float64(7), "dsn": "secret-dsn"}},
		Release: releaseWith(&abi.TestManifest{
			Key: "x", Schema: schema,
			Inputs: []abi.InputM{{Key: "warehouses", Default: float64(1)}, {Key: "dsn"}},
		}),
	}

	row, err := packRow(auth.Actor{}, uuid.New(), input, PackValidation{Test: input.PinnedTest}, PackLaunchOptions{}, "hash")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"warehouses": "7"}, row.Snapshot.Pack.VisibleInputs)

	// A release without the test's manifest leaves nothing to show.
	input.Release = releaseWith(&abi.TestManifest{Key: "other"})
	row, err = packRow(auth.Actor{}, uuid.New(), input, PackValidation{}, PackLaunchOptions{}, "hash")
	require.NoError(t, err)
	require.Empty(t, row.Snapshot.Pack.VisibleInputs)
}

func releaseWith(tests ...*abi.TestManifest) (release packages.Release) {
	release.Tests = tests

	return release
}

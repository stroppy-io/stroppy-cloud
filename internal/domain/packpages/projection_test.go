package packpages

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The timeline carries of a failure's or a refusal's parameters only those
// its declaration names: the package's text fills exactly them, and nothing
// a package passed along reaches a page.
func TestTimelineKeepsDeclaredParamsOnly(t *testing.T) {
	t.Parallel()

	test := &abi.TestManifest{
		Failures: []abi.KeyedM{{Key: "report_missing", Params: []string{"error"}}},
		Refusals: []abi.RefusalM{{KeyedM: abi.KeyedM{Key: "disk_too_small", Params: []string{"have_gb"}}}},
	}

	t.Run("a test failure", func(t *testing.T) {
		t.Parallel()

		page := timelineOf(&spec.PackResult{Failure: &spec.Failure{
			Type: "test", Key: "report_missing", Step: "load", Attempt: 2,
			Params: map[string]string{"error": "no such file", "dsn": "postgres://bench:secret@db"},
		}}, test, nil)

		require.Equal(t, &Failure{
			Type: "test", Key: "report_missing", Step: "load", Attempt: 2,
			Params: map[string]string{"error": "no such file"},
		}, page.Failure)
		require.Nil(t, page.Refusal)
	})

	t.Run("the launch refusal", func(t *testing.T) {
		t.Parallel()

		page := timelineOf(&spec.PackResult{Refusal: &spec.Refusal{
			Key: "disk_too_small", Params: map[string]string{"have_gb": "8", "need_gb": "50", "token": "abc"},
		}}, test, nil)

		require.Equal(t, &Refusal{Key: "disk_too_small", Params: map[string]string{"have_gb": "8"}}, page.Refusal)
		require.Nil(t, page.Failure)
	})

	t.Run("a refusal inside a failure", func(t *testing.T) {
		t.Parallel()

		page := timelineOf(&spec.PackResult{Failure: &spec.Failure{
			Type: "platform", Key: "refused", Refusal: &spec.Refusal{Key: "disk_too_small", Field: "warehouses"},
		}}, test, nil)

		require.Equal(t, &Refusal{Key: "disk_too_small", Field: "warehouses"}, page.Refusal)
		require.Empty(t, page.Failure.Params)
	})

	t.Run("a failure the test does not declare", func(t *testing.T) {
		t.Parallel()

		page := timelineOf(&spec.PackResult{Failure: &spec.Failure{
			Type: "tool", Key: "stroppy exited 1", Params: map[string]string{"error": "x"},
		}}, test, nil)

		require.Equal(t, &Failure{Type: "tool", Key: "stroppy exited 1"}, page.Failure)
	})
}

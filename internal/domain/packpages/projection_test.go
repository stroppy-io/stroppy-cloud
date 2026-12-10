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

	t.Run("the platform's own refusal", func(t *testing.T) {
		t.Parallel()

		page := timelineOf(&spec.PackResult{Refusal: &spec.Refusal{
			Key: spec.RefusalDiskBelowNeed, Platform: spec.RefusalDiskBelowNeed, Field: "db_disk_gb",
			Params: map[string]string{"need_gb": "30", "have_gb": "20"},
		}}, test, nil)

		require.Equal(t, &Refusal{
			Key: spec.RefusalDiskBelowNeed, Platform: spec.RefusalDiskBelowNeed, Field: "db_disk_gb",
			Params: map[string]string{"need_gb": "30", "have_gb": "20"},
		}, page.Refusal)
	})

	t.Run("a refusal inside a failure", func(t *testing.T) {
		t.Parallel()

		page := timelineOf(&spec.PackResult{Failure: &spec.Failure{
			Type: "platform", Key: "refused", Refusal: &spec.Refusal{Key: "disk_too_small", Field: "warehouses"},
		}}, test, nil)

		require.Equal(t, &Refusal{Key: "disk_too_small", Field: "warehouses"}, page.Refusal)
		require.Empty(t, page.Failure.Params)
		require.Equal(t, "refused", page.Failure.Platform)
	})

	t.Run("a failure the test does not declare", func(t *testing.T) {
		t.Parallel()

		page := timelineOf(&spec.PackResult{Failure: &spec.Failure{
			Type: "tool", Key: "stroppy exited 1", Params: map[string]string{"error": "x"},
		}}, test, nil)

		require.Equal(t, &Failure{Type: "tool", Key: "stroppy exited 1"}, page.Failure)
	})
}

// A failure the platform raises is marked as the platform's, whatever its
// type, and keeps the platform's own parameters — the machine, image or link
// it failed on, which its text names. A test's failure of the same key is the
// test's.
func TestTimelineMarksPlatformFailures(t *testing.T) {
	t.Parallel()

	test := &abi.TestManifest{Failures: []abi.KeyedM{{Key: "deploy_failed"}}}
	for _, tc := range []struct {
		name    string
		failure spec.Failure
		want    Failure
	}{
		{
			"a machine the platform lost",
			spec.Failure{Type: "platform", Key: "machine_unavailable", Params: map[string]string{"machine": "db-1"}},
			Failure{Type: "platform", Key: "machine_unavailable", Platform: "machine_unavailable", Params: map[string]string{"machine": "db-1"}},
		},
		{
			"a step over its time",
			spec.Failure{Type: "timeout", Key: "step_timeout", Step: "load"},
			Failure{Type: "timeout", Key: "step_timeout", Platform: "step_timeout", Step: "load"},
		},
		{
			"a test's failure of a platform key",
			spec.Failure{Type: "test", Key: "deploy_failed", Params: map[string]string{"machine": "db-1"}},
			Failure{Type: "test", Key: "deploy_failed"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			page := timelineOf(&spec.PackResult{Failure: &tc.failure}, test, nil)
			require.Equal(t, &tc.want, page.Failure)
		})
	}
}

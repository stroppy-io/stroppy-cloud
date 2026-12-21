package spec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A platform machine names its tenant and run; the server reads the run
// back from the name, for the tenant's machines only.
func TestRunOfCloudName(t *testing.T) {
	t.Parallel()

	prefix := CloudNamePrefix("stroppy-io", "7902005f-555b-4918-ae58-40f5d2bb78cc")
	require.Equal(t, "stroppy-stroppy-io-7902005f", prefix)

	for _, tc := range []struct {
		name, tenant, machine, run string
		ok                         bool
	}{
		{"a run's machine", "stroppy-io", prefix + "-engine-1", "7902005f", true},
		{"another tenant's", "acme", prefix + "-engine-1", "", false},
		{"not the platform's", "stroppy-io", "trunov-8", "", false},
		{"a prefix alone", "stroppy-io", prefix, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			run, ok := RunOfCloudName(tc.tenant, tc.machine)
			require.Equal(t, tc.ok, ok)
			require.Equal(t, tc.run, run)
		})
	}
}

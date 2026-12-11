package packrun

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The registry is the server itself. A run launched into the server's
// restart (a release, an evicted pod — 45 seconds on the cloud on
// 2026-12-11) asked for its package for less time than the restart took and
// failed on closure_unavailable: the policy's waits cover a restart, and the
// fetch outlives the policy with room for its last call.
func TestRetryPolicyOutlivesAServerRestart(t *testing.T) {
	t.Parallel()

	policy := retryPolicy()
	require.EqualValues(t, retryAttempts, policy.MaximumAttempts)
	require.Equal(t, retryInitial, policy.InitialInterval)
	require.Equal(t, retryMaxInterval, policy.MaximumInterval)
	require.GreaterOrEqual(t, retryWaits(), 2*time.Minute)

	const registryCall = 30 * time.Second

	require.GreaterOrEqual(t, fetchTimeout, retryWaits()+registryCall)
}

// retryWaits is the sum of the policy's intervals, each capped at the
// maximum: the geometric start, then the cap.
func TestRetryWaits(t *testing.T) {
	t.Parallel()

	// 2 + 4 + 8 + 16, then 30 s for each of the remaining waits.
	require.Equal(t, 2*time.Minute, retryWaits())
}

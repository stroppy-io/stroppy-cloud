package yandex

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A machine the launch names no family for is ordered on the cloud's one
// general-purpose family.
func TestProviderDefaultPlatform(t *testing.T) {
	t.Parallel()

	require.Equal(t, "standard-v3", Provider().Platform)
}

// The families' vCPU counts; highfreq-v3 stops at 52, the most the cloud
// gives with the software accelerated network.
func TestProviderVCPUs(t *testing.T) {
	t.Parallel()

	even := []int{2, 4, 6, 8, 10, 12, 14, 16}
	counts := Provider().VCPUs

	require.Equal(t, append(append([]int{}, even...), 20, 24, 28, 32, 36, 40, 44, 48, 52), counts["highfreq-v3"])
	require.Equal(t, even, counts["standard-v3"][:len(even)])
	require.Contains(t, counts["standard-v3"], 56)
	require.Equal(t, 96, counts["standard-v3"][len(counts["standard-v3"])-1])
}

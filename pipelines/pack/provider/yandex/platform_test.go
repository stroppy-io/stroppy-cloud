package yandex

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Every memory profile of the ladder is ordered on the cloud's one
// general-purpose family: the profile's memory is given per vCPU, and the
// cloud has no highcpu-v3 or highmem-v3 to order (it answers "Platform not
// found"). An unknown profile has no family.
func TestPlatform(t *testing.T) {
	t.Parallel()

	for _, mem := range []string{"standard", "highcpu", "highmem"} {
		got, err := Platform(mem)
		require.NoError(t, err)
		require.Equal(t, "standard-v3", got, mem)
	}

	_, err := Platform("tiny")
	require.ErrorIs(t, err, ErrPlatform)
}

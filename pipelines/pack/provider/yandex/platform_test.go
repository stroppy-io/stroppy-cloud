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

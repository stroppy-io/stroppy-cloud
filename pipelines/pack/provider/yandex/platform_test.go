package yandex

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Every memory profile of the ladder has a Yandex family; nothing else has.
func TestPlatform(t *testing.T) {
	t.Parallel()

	for mem, want := range map[string]string{"standard": "standard-v3", "highcpu": "highcpu-v3", "highmem": "highmem-v3"} {
		got, err := Platform(mem)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}

	_, err := Platform("tiny")
	require.ErrorIs(t, err, ErrPlatform)
}

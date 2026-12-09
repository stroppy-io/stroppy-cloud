package schemas

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The listing is sorted by id; a namespace narrows it to its own schemas.
func TestList(t *testing.T) {
	t.Parallel()

	r := New()
	all := r.List("")
	require.NotEmpty(t, all)
	require.True(t, slices.IsSortedFunc(all, func(a, b Info) int { return strings.Compare(a.ID, b.ID) }))

	providers := r.List("provider")
	require.NotEmpty(t, providers)
	require.Less(t, len(providers), len(all))
	for _, info := range providers {
		require.True(t, strings.HasPrefix(info.ID, "provider."), info.ID)
		require.Equal(t, "provider", info.Namespace)
	}

	require.Empty(t, r.List("nope"))
}

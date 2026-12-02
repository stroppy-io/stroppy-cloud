package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The flag package stops at the first positional: the tool accepts flags
// after the directory and parts them out first.
func TestSplitArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name             string
		args, flags, pos []string
	}{
		{"dir then flags", []string{"packs/x@v0", "--server", "http://x", "--token", "t"}, []string{"--server", "http://x", "--token", "t"}, []string{"packs/x@v0"}},
		{"flags then dir", []string{"--server=http://x", "packs/x@v0"}, []string{"--server=http://x"}, []string{"packs/x@v0"}},
		{"two dirs", []string{"a", "b"}, nil, []string{"a", "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			flags, pos := splitArgs(tc.args)
			require.Equal(t, tc.flags, flags)
			require.Equal(t, tc.pos, pos)
		})
	}
}

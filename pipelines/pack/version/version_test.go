package version

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseModule(t *testing.T) {
	t.Parallel()
	m, err := ParseModule("stroppy/std@v0")
	require.NoError(t, err)
	require.Equal(t, Module{Owner: "stroppy", Name: "std", Major: 0}, m)
	require.Equal(t, "stroppy/std@v0", m.String())
	require.Equal(t, "stroppy/std", m.Path())
	for _, bad := range []string{"stroppy/std", "stroppy@v0", "Stroppy/std@v0", "stroppy/std@", "stroppy/std@v", "stroppy/std@vx", "stroppy/x/y@v0"} {
		_, err := ParseModule(bad)
		require.Error(t, err, bad)
	}
}

func TestParseAddress(t *testing.T) {
	t.Parallel()
	m, path, err := ParseAddress("stroppy/std@v0/stroppy.star")
	require.NoError(t, err)
	require.Equal(t, "std", m.Name)
	require.Equal(t, "stroppy.star", path)
	m, path, err = ParseAddress("acme/s3-compat@v3/sub/dir/x.star")
	require.NoError(t, err)
	require.Equal(t, 3, m.Major)
	require.Equal(t, "sub/dir/x.star", path)
	m, path, err = ParseAddress("stroppy/pg-noop@v1")
	require.NoError(t, err)
	require.Equal(t, Module{Owner: "stroppy", Name: "pg-noop", Major: 1}, m)
	require.Equal(t, "pg_noop.star", path)
	for _, bad := range []string{"stroppy/std", "stroppy/std@", "stroppy/std/star.star", "stroppy/std@v0/", "stroppy/std@v0/../x.star", "@v0/x.star"} {
		_, _, err := ParseAddress(bad)
		require.Error(t, err, bad)
	}
}

func TestVersion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		s    string
		want Version
		rc   bool
	}{
		{"0.4.0", Version{0, 4, 0, 0, false}, false},
		{"1.2.3-rc.4", Version{1, 2, 3, 4, true}, true},
	}
	for _, tc := range cases {
		v, err := Parse(tc.s)
		require.NoError(t, err, tc.s)
		require.Equal(t, tc.want, v)
		require.Equal(t, tc.s, v.String())
		require.Equal(t, tc.rc, !v.IsRelease())
		require.True(t, Valid(tc.s))
	}
	for _, bad := range []string{"0.4", "0.4.0-rc", "0.4.0-beta.1", "0.4.0-rc.1.2", "v0.4.0", "0.4.0-rc.0x"} {
		_, err := Parse(bad)
		require.Error(t, err, bad)
		require.False(t, Valid(bad))
	}
	ordered := []string{"0.12.0", "0.12.1-rc.1", "0.12.1-rc.2", "0.12.1", "0.13.0-rc.1", "1.0.0"}
	for i := 1; i < len(ordered); i++ {
		a, _ := Parse(ordered[i-1])
		b, _ := Parse(ordered[i])
		require.Negative(t, a.Compare(b), ordered[i-1]+" < "+ordered[i])
		require.True(t, a.Less(b))
	}
	v, _ := Parse("1.2.3-rc.4")
	require.Equal(t, "1.2.3", v.Release().String())
	require.Equal(t, "1.2.4-rc.1", v.NextRC().String())
}

func BenchmarkParseVersion(b *testing.B) {
	for b.Loop() {
		if _, err := Parse("0.12.1-rc.2"); err != nil {
			b.Fatal(err)
		}
	}
}

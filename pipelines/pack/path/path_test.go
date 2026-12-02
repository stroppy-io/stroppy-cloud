package path

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParsePath(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"a.star", "locales/en.json", "sub/dir/x.star", "testdata/report-inconsistent.json", "..star", "a..b"} {
		p, err := ParsePath(ok)
		require.NoError(t, err, ok)
		require.Equal(t, ok, string(p))
	}
	hostile := []string{"", "/abs.star", "../x.star", "a/../../x.star", "a/./x.star", "a//x.star", "a/", "./x", "a\\b.star", "a\x00b", ".", "..", strings.Repeat("a", 600)}
	for _, bad := range hostile {
		_, err := ParsePath(bad)
		require.ErrorIs(t, err, ErrPath, "%q", bad)
	}
	var p Path
	require.NoError(t, p.UnmarshalText([]byte("a/b.star")))
	require.Equal(t, Path("a/b.star"), p)
	require.ErrorIs(t, p.UnmarshalText([]byte("../a.star")), ErrPath)
}

func TestUnder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	full, err := Path("testdata/x.json").Under(dir)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(full, dir))
	_, err = Path("../x").Under(dir)
	require.ErrorIs(t, err, ErrPath)
	// An absolute path never parses; if one got here, Join keeps it under.
	inside, err := Path("etc/passwd").Under(dir)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(inside, dir))
}

// A JSON document naming a file outside its package fails to decode:
// the field is a parsed type, so the executor's request decoding refuses
// it before anything touches the file system.
func TestJSONRejectsHostilePaths(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"../../x.star", "/etc/passwd", "a/../../x.star", "a\\b.star", "a//b.star"} {
		raw, err := json.Marshal(map[string]struct {
			Path    string `json:"path"`
			SHA256  string `json:"sha256"`
			Content string `json:"content"`
		}{"k": {Path: bad, SHA256: "00", Content: "eA=="}})
		require.NoError(t, err)
		var files map[string]struct {
			Path Path `json:"path"`
		}
		err = json.Unmarshal(raw, &files)
		require.ErrorIs(t, err, ErrPath, "%q: %s", bad, raw)
	}
	var files map[string]struct {
		Path Path `json:"path"`
	}
	require.NoError(t, json.Unmarshal([]byte(`{"a.star":{"path":"a.star"}}`), &files))
	require.Equal(t, Path("a.star"), files["a.star"].Path)
}

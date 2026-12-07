package packrun

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

// starlarkValue evaluates a Starlark literal.
func starlarkValue(t *testing.T, src string) starlark.Value {
	t.Helper()

	thread := &starlark.Thread{Name: "test"}
	value, err := starlark.EvalOptions(&syntax.FileOptions{}, thread, "x.star", src, nil)
	require.NoError(t, err)

	return value
}

// A saved file is a string as it is, and any other value canonical JSON:
// sorted keys, null for None, lower-case booleans, numbers without a Starlark
// decoration — the bytes the report readers and the checks parse.
func TestSavedText(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, src, want string
	}{
		{"a string as it is", `"done\n"`, "done\n"},
		{"a dict with a bool and none", `{"ok": True, "none": None}`, `{"none":null,"ok":true}`},
		{"a nested list of numbers", `{"rows": [1, 2.5, "x"], "n": -3}`, `{"n":-3,"rows":[1,2.5,"x"]}`},
		{"an empty dict", `{}`, `{}`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got, err := savedText(&starlark.Thread{Name: "test"}, starlarkValue(t, c.src))
			require.NoError(t, err)
			require.Equal(t, c.want, got)
		})
	}
}

// A file's digest is the sha256 of exactly the saved bytes.
func TestFileDigest(t *testing.T) {
	t.Parallel()

	content := `{"none":null,"ok":true}`
	sum := sha256.Sum256([]byte(content))

	require.Equal(t, hex.EncodeToString(sum[:]), fileDigest(content))
	require.Len(t, fileDigest(content), 64)
}

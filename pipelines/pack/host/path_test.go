package host

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/path"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

func TestNewFileRejectsHostilePaths(t *testing.T) {
	t.Parallel()
	_, err := NewFile("../../etc/passwd", []byte("x"))
	require.ErrorIs(t, err, path.ErrPath)
	_, err = NewFile("/etc/passwd", []byte("x"))
	require.ErrorIs(t, err, path.ErrPath)
	f, err := NewFile("x.star", []byte("x"))
	require.NoError(t, err)
	require.Len(t, f.SHA256, 64)
	require.Equal(t, path.Path("x.star"), f.Path)
}

// The executor's request decoding is an entry point: a closure naming a
// file outside its package fails to decode.
func TestRequestDecodingRejectsHostilePaths(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"../../x.star", "/etc/passwd", "a/../../x.star", "a\\b.star"} {
		raw, err := json.Marshal(Closure{"stroppy/x@v0": {Files: map[string]File{"k": {Path: path.Path(bad), Content: []byte("x")}}}})
		require.NoError(t, err)
		var back Closure
		require.ErrorIs(t, json.Unmarshal(raw, &back), path.ErrPath, "%s", raw)
	}
	raw, err := json.Marshal(Closure{"stroppy/x@v0": {Files: map[string]File{"a.star": {Path: "a.star", Content: []byte("x")}}}})
	require.NoError(t, err)
	var back Closure
	require.NoError(t, json.Unmarshal(raw, &back))
	_, ok := back["stroppy/x@v0"].Files["a.star"]
	require.True(t, ok)
}

// A closure built by hand with a hostile path is refused before any
// operation writes or reads a file.
func TestOperationsRefuseHostileClosure(t *testing.T) {
	t.Parallel()
	h := New(nil, DefaultLimits(), nil)
	pkg, _ := version.ParseModule("stroppy/x@v0")
	c := Closure{pkg.String(): {Files: map[string]File{"x.star": {Path: "../../escape.star", Content: []byte("x = 1")}}}}
	_, err := h.Evaluate(context.Background(), c, pkg)
	require.ErrorIs(t, err, path.ErrPath)
	root := t.TempDir()
	_, err = h.TestPackage(context.Background(), c, pkg, root, nil)
	require.ErrorIs(t, err, path.ErrPath)
	entries, err := json.Marshal([]string{})
	require.NoError(t, err)
	_ = entries
}

func TestExportsValidated(t *testing.T) {
	t.Parallel()
	h := New(nil, DefaultLimits(), nil)
	pkg, _ := version.ParseModule("stroppy/x@v0")
	f, _ := NewFile("pack.star", []byte(`pack(name = "stroppy/x", version = "0.1.0", abi = 1, exports = ["../x.star"])`))
	c := Closure{pkg.String(): {Files: map[string]File{"pack.star": f}}}
	res, err := h.Evaluate(context.Background(), c, pkg)
	require.NoError(t, err)
	require.Contains(t, res.Diagnostics[0].Message, "exports")
	require.Equal(t, check.CodeEvalFailed, res.Diagnostics[0].Code)
	f, _ = NewFile("pack.star", []byte(`pack(name = "stroppy/x", version = "0.1.0", abi = 1, exports = ["x.star"], locales = "../locales")`))
	c = Closure{pkg.String(): {Files: map[string]File{"pack.star": f}}}
	res, err = h.Evaluate(context.Background(), c, pkg)
	require.NoError(t, err)
	require.Contains(t, res.Diagnostics[0].Message, "locales")
}

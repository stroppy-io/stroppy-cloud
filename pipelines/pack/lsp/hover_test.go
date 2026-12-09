package lsp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Hover of a loaded ABI builtin: its signature and text.
func TestHoverBuiltin(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	hover, ok := ws.Hover("tpcc.star", find(t, texts, "tpcc.star", "step", 25))
	require.True(t, ok)
	require.Contains(t, hover.Contents, "step(key: str,")
	require.Contains(t, hover.Contents, "A kind of window of the run")
}

// Hover of an object: its type, its key, the constructor's signature.
func TestHoverObject(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	hover, ok := ws.Hover("tpcc.star", find(t, texts, "tpcc.star", "s_measure", 25))
	require.True(t, ok)
	require.Contains(t, hover.Contents, "**step** `measure`")
	require.Contains(t, hover.Contents, "```starlark\nstep(")
}

// Hover of a function: its signature.
func TestHoverFunction(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	hover, ok := ws.Hover("tpcc.star", find(t, texts, "tpcc.star", "stand", 59))
	require.True(t, ok)
	require.Equal(t, "```starlark\ndef stand(i, env)\n```", hover.Contents)
}

// Hover of a dependency's function through a load: the dependency's own
// signature.
func TestHoverDependency(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	hover, ok := ws.Hover("tpcc.star", find(t, texts, "tpcc.star", "release", 11))
	require.True(t, ok)
	require.Contains(t, hover.Contents, "def release(")
}

// Hover of a call argument: the ABI parameter it fills, by keyword.
func TestHoverArgument(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	hover, ok := ws.Hover("tpcc.star", find(t, texts, "tpcc.star", "pages", sourceLine(t, texts["tpcc.star"], "= pages(")))
	require.True(t, ok)
	require.Contains(t, hover.Contents, "pages: pages | None = None")
	require.Contains(t, hover.Contents, "What to show")
}

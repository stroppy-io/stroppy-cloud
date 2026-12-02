package lsp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The locked lines of a test's `run`: three before its own code, two after
// it, each documented from the ABI (design §7.1, §11.1).
func TestLockedLinesOfRun(t *testing.T) {
	t.Parallel()

	ws, _ := fixture(t, "stroppy/postgres-tpcc")

	lines := ws.LockedLines("tpcc.star")
	require.Len(t, lines, 5)

	require.Equal(t, "platform.calibrate(st.machines)", lines[0].Text)
	require.Equal(t, "platform.deploy(st)", lines[1].Text)
	require.Equal(t, "platform.netcheck(st.links)", lines[2].Text)
	require.Equal(t, "platform.collect(measures, alerts)", lines[3].Text)
	require.Equal(t, "platform.teardown(st)", lines[4].Text)

	// The body of `run` starts at line 86 in tpcc.star: the opening lines sit
	// before it; the closing ones after its last statement.
	require.Equal(t, int32(86), lines[0].Line)
	require.Equal(t, lines[0].Line, lines[1].Line)
	require.Equal(t, lines[0].Line, lines[2].Line)
	require.Equal(t, lines[3].Line, lines[4].Line)
	require.Greater(t, lines[3].Line, lines[0].Line)

	for _, line := range lines {
		require.NotEmpty(t, line.Doc, line.Text)
	}
}

// A file without `run` has no locked lines; neither has an empty one.
func TestLockedLinesNeedRun(t *testing.T) {
	t.Parallel()

	ws, _ := fixture(t, "stroppy/postgres-tpcc")
	require.Empty(t, ws.LockedLines("pack.star"))
	require.Empty(t, ws.LockedLines("nope.star"))

	space := fuzzWorkspace(t)
	space.Set("r.star", "def run(ctx, i, st):\n    pass\n")
	space.Set("e.star", "def run(ctx, i, st):\n    x = 1\n")
	require.Empty(t, space.LockedLines("r.star")) // `pass` alone: a body of nothing

	lines := space.LockedLines("e.star")
	require.Len(t, lines, 5)
	require.Equal(t, int32(2), lines[0].Line)
	require.Equal(t, int32(3), lines[3].Line)
}

// The documentation of a locked line's call is a hover.
func TestLockedHover(t *testing.T) {
	t.Parallel()

	table := NewABI()

	doc, ok := table.LockedHover("platform.teardown")
	require.True(t, ok)
	require.Contains(t, doc, "platform.teardown(st: st)")
	require.Contains(t, doc, "Tears down")

	_, ok = table.LockedHover("platform.nope")
	require.False(t, ok)
}

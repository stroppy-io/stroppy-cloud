package lsp

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/syntax"
)

const tpccPath = "testdata/editor/test.star"

func tpcc(t *testing.T) *Index {
	t.Helper()

	src, err := os.ReadFile(tpccPath)
	require.NoError(t, err)

	idx := Parse(NewABI(), "test.star", string(src))
	require.NoError(t, idx.Err)

	return idx
}

// Every declaration of the fixture: its kind and, for objects, the type.
func TestIndexDeclarations(t *testing.T) {
	t.Parallel()
	idx := tpcc(t)

	cases := []struct {
		name string
		kind SymbolKind
		typ  string
	}{
		{"warehouses", KindObject, "input"},
		{"s_measure", KindObject, "step"},
		{"efficiency", KindObject, "measure"},
		{"lag_high", KindObject, "alert"},
		{"report", KindObject, "file"},
		{"consistency_failed", KindObject, "failure"},
		{"tpcc", KindObject, "test"},
		{"stand", KindFunction, ""},
		{"run", KindFunction, ""},
		{"can_start", KindFunction, ""},
		{"STROPPY", KindValue, ""},
		{"stroppy", KindLoaded, "stroppy/std@v0/stroppy.star"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sym, ok := idx.Lookup(tc.name)
			require.True(t, ok, "%s is declared", tc.name)
			require.Equal(t, tc.kind, sym.Kind)
			require.Equal(t, tc.typ, sym.Type)
			line := nthLine(readSource(t, tpccPath), sym.Pos.Line)
			col := int(sym.Pos.Col) - 1
			require.Equal(t, tc.name, line[col:col+len(tc.name)])

			if sym.Kind == KindLoaded {
				require.Equal(t, "stroppy", sym.Remote)
			}
		})
	}
}

func nthLine(src string, line int32) string {
	current := int32(1)

	for _, l := range splitLines(src) {
		if current == line {
			return l
		}

		current++
	}

	return ""
}

func splitLines(src string) []string {
	var out []string

	start := 0
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			out = append(out, src[start:i])
			start = i + 1
		}
	}

	return append(out, src[start:])
}

// References of a global: every identifier bound to it in the file, the
// definition excluded.
func TestIndexReferences(t *testing.T) {
	t.Parallel()
	idx := tpcc(t)

	sym, ok := idx.Lookup("warehouses")
	require.True(t, ok)
	// Only the bound name counts, not a keyword argument or a field access.
	src := readSource(t, tpccPath)
	refs := idx.References(sym)
	anchors := []string{"field = warehouses", "replicas, warehouses, warmup", "warehouses = warehouses)", "replicas, warehouses]", "compare_by = [warehouses]"}
	require.Len(t, refs, len(anchors))
	for i, anchor := range anchors {
		line := sourceLine(t, src, anchor)
		col := strings.Index(nthLine(src, line), anchor) + strings.LastIndex(anchor, "warehouses") + 1
		require.Equal(t, line, refs[i].Line, anchor)
		require.Equal(t, int32(col), refs[i].Col, anchor)
	}
}

func readSource(t *testing.T, path string) string {
	t.Helper()

	raw, err := os.ReadFile(path)
	require.NoError(t, err)

	return string(raw)
}

// At finds the innermost node at a position.
func TestIndexAt(t *testing.T) {
	t.Parallel()
	idx := tpcc(t)
	sym, ok := idx.Lookup("tps")
	require.True(t, ok)

	node := idx.At(sym.Pos)
	ident, isIdent := node.(*syntax.Ident)
	require.True(t, isIdent)
	require.Equal(t, "tps", ident.Name)
}

// A file that uses a host-bound name resolves; one with a truly undefined
// name keeps its symbols (the error is a diagnostic, not a lost analysis).
func TestParseResolvesHostNames(t *testing.T) {
	t.Parallel()

	table := NewABI()
	require.True(t, table.IsPredeclared("role"))
	require.True(t, table.IsPredeclared("struct"))
	require.True(t, table.IsPredeclared("pack"))

	ok := Parse(table, "a.star", "x = role.db\n")
	require.NoError(t, ok.Err)
	require.Len(t, ok.Syms, 1)

	broken := Parse(table, "b.star", "y = nope(1)\nz = 2\n")
	require.Error(t, broken.Err)
	require.NotNil(t, broken.File)
	require.Len(t, broken.Syms, 2)
}

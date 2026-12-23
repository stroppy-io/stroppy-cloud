package lsp

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
)

// corpus are the directories of the shipped packages and tests: what the
// editor is proven on.
func corpus(tb testing.TB) []string {
	tb.Helper()

	packages, err := filepath.Glob(filepath.Join(packsRoot, "*/*/"+host.PackFile))
	require.NoError(tb, err)
	tests, err := filepath.Glob(filepath.Join(testsRoot, "*/"+host.TestFile))
	require.NoError(tb, err)
	require.NotEmpty(tb, packages)
	require.NotEmpty(tb, tests)

	out := make([]string, 0, len(packages)+len(tests))
	for _, file := range append(packages, tests...) {
		out = append(out, filepath.Dir(file))
	}

	return out
}

// The corpus: every Starlark file of every package parses and resolves,
// declares its symbols, and every declaration is its own first reference.
func TestCorpus(t *testing.T) {
	t.Parallel()

	for _, dir := range corpus(t) {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()

			ws, texts := openDir(t, dir, packsRoot)
			require.NotEmpty(t, ws.Paths(), "no Starlark files")

			for name := range texts {
				if !strings.HasSuffix(name, ".star") {
					continue
				}

				idx, ok := ws.Index(name)
				require.True(t, ok, "%s is not indexed", name)
				require.NotNil(t, idx.File, "%s: %v", name, idx.Err)

				var syntaxErr syntax.Error
				require.NotErrorAs(t, idx.Err, &syntaxErr, "%s: %v", name, idx.Err)

				// A file of loads and expressions declares nothing; every
				// declaration it does have is checked below.
				for _, sym := range ws.Symbols(name) {
					_, found := idx.Lookup(sym.Name)
					require.True(t, found, "%s: %s is not a symbol", name, sym.Name)

					refs := ws.References(name, sym.Pos)
					require.True(t, slices.ContainsFunc(refs, func(ref Location) bool {
						return ref.File == name && ref.Pos.Line == sym.Pos.Line && ref.Pos.Col == sym.Pos.Col
					}), "%s: %s lacks its own definition", name, sym.Name)
				}
			}
		})
	}
}

// BenchmarkOpen is the full-closure analysis: resolving a package's
// dependencies and indexing every file of the workspace.
func BenchmarkOpen(b *testing.B) {
	for _, dir := range corpus(b) {
		b.Run(filepath.Base(dir), func(b *testing.B) {
			for b.Loop() {
				openDir(b, dir, packsRoot)
			}
		})
	}
}

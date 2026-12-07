package lsp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/syntax"
)

// everyPackage is every package of the packs/ tree: the corpus the editor
// is proven on.
func everyPackage(tb testing.TB) []string {
	tb.Helper()

	entries, err := os.ReadDir(packsRoot)
	require.NoError(tb, err)

	var out []string

	for _, owner := range entries {
		if !owner.IsDir() {
			continue
		}

		mods, err := os.ReadDir(filepath.Join(packsRoot, owner.Name()))
		require.NoError(tb, err)

		for _, mod := range mods {
			if mod.IsDir() && strings.HasSuffix(mod.Name(), "@v0") {
				out = append(out, owner.Name()+"/"+strings.TrimSuffix(mod.Name(), "@v0"))
			}
		}
	}

	require.NotEmpty(tb, out, "no packages under %s", packsRoot)

	return out
}

// The corpus: every Starlark file of every package parses and resolves,
// declares its symbols, and every declaration is its own first reference.
func TestCorpus(t *testing.T) {
	t.Parallel()

	for _, pkg := range everyPackage(t) {
		pkg := pkg

		t.Run(pkg, func(t *testing.T) {
			t.Parallel()

			ws, texts := corpusWorkspace(t, pkg)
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
	for _, pkg := range everyPackage(b) {
		b.Run(pkg, func(b *testing.B) {
			for b.Loop() {
				corpusWorkspace(b, pkg)
			}
		})
	}
}

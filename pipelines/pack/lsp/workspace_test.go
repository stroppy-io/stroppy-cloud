package lsp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

const packsRoot = "../../../packs"

// fixture opens a package of packs/ as the editor does: the package's
// files editable over the closure the resolver builds from the tree.
func fixture(tb testing.TB, pkg string) (*Workspace, map[string]string) {
	tb.Helper()

	mod, err := version.ParseModule(pkg + "@v0")
	require.NoError(tb, err)

	root := filepath.Join(packsRoot, pkg+"@v0")
	packFiles, err := resolve.ReadDir(root)
	require.NoError(tb, err)

	pack, err := host.ReadManifest(context.Background(), packFiles)
	require.NoError(tb, err)
	require.Equal(tb, mod.Path(), pack.Name)

	closure, err := resolve.Resolve(context.Background(), resolve.DirSource{Root: packsRoot}, mod, packFiles, nil)
	require.NoError(tb, err)

	texts := map[string]string{}
	for name := range closure.Closure[mod.String()].Files {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		require.NoError(tb, err)
		texts[name] = string(raw)
	}

	return Open(NewABI(), mod, closure.Closure, texts), texts
}

// find is the position of a name's first whole-word occurrence on a
// line of a file (1-based line, as an editor shows it).
func find(tb testing.TB, texts map[string]string, file, name string, line int32) syntax.Position {
	tb.Helper()

	src := nthLine(texts[file], line)
	at := indexName(src, name)
	require.GreaterOrEqual(tb, at, 0, "%s on line %d of %s", name, line, file)

	return syntax.Position{Line: line, Col: int32(at) + 1}
}

// indexName is a name's first column in a line as a whole word.
func indexName(line, name string) int {
	for i := 0; i+len(name) <= len(line); i++ {
		if line[i:i+len(name)] != name {
			continue
		}

		beforeWord := i == 0 || !isNameByte(line[i-1])
		afterWord := i+len(name) == len(line) || !isNameByte(line[i+len(name)])
		if beforeWord && afterWord {
			return i
		}
	}

	return -1
}

func isNameByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// word is the word starting at a position.
func word(t *testing.T, src string, pos syntax.Position) string {
	t.Helper()
	line := nthLine(src, pos.Line)
	end := int(pos.Col) - 1
	for end < len(line) && isNameByte(line[end]) {
		end++
	}

	return line[pos.Col-1 : end]
}

// A loaded dependency name: its definition is in the dependency's source.
func TestDefinitionOfLoaded(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	def, ok := ws.Definition("tpcc.star", find(t, texts, "tpcc.star", "stroppy", 11))
	require.True(t, ok)
	require.Equal(t, "stroppy/std@v0/stroppy.star", def.File)
	require.Equal(t, "stroppy", word(t, ws.depText(def.File), def.Pos))
}

// A package's own global: its definition is its assignment; a use jumps
// to the same place.
func TestDefinitionOfGlobal(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	at := find(t, texts, "tpcc.star", "warehouses", 17)
	def, ok := ws.Definition("tpcc.star", at)
	require.True(t, ok)
	require.True(t, samePlace(at, def.Pos), "%v vs %v", at, def.Pos)
	require.Equal(t, "warehouses", word(t, texts["tpcc.star"], def.Pos))
}

// A name the test file loads from the package file: references in both.
func TestReferencesAcrossFiles(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	refs := ws.References("tpcc.star", find(t, texts, "tpcc.star", "tpcc", 121))
	require.NotEmpty(t, refs)

	files := map[string]int{}
	for _, ref := range refs {
		files[ref.File]++
		require.Equal(t, "tpcc", word(t, texts[ref.File], ref.Pos))
	}

	// The key string of test("tpcc", ...) is not an identifier: the
	// definition is the file's only one.
	require.Equal(t, 1, files["tpcc.star"])
	require.GreaterOrEqual(t, files["tpcc_test.star"], 2, "the test file loads and uses it")
}

// Rename of a global the test file loads: edits in both files, the load's
// remote name included; every edit covers the old name.
func TestRenameAcrossFiles(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	edits := ws.Rename("tpcc.star", find(t, texts, "tpcc.star", "tpcc", 121), "tpcc2")
	require.NotEmpty(t, edits)

	files := map[string]int{}
	for _, edit := range edits {
		files[edit.File]++
		require.Equal(t, "tpcc2", edit.Text)
		require.Equal(t, "tpcc", word(t, texts[edit.File], edit.Start))
	}

	require.Equal(t, 1, files["tpcc.star"])
	require.GreaterOrEqual(t, files["tpcc_test.star"], 2)
}

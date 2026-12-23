package lsp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

const (
	packsRoot = "../../../packs"
	testsRoot = "../../../tests"
	// The editor's own fixture: a test and a cut of the packages it loads.
	fixtureDir   = "testdata/editor"
	fixturePacks = "testdata/packs"
)

// openDir opens a package or a test as the editor does: its files editable
// over the closure the resolver builds from the packages of a tree.
func openDir(tb testing.TB, dir, packs string) (*Workspace, map[string]string) {
	tb.Helper()

	files, err := resolve.ReadModule(dir)
	require.NoError(tb, err)
	manifest, err := host.ReadManifest(context.Background(), files)
	require.NoError(tb, err)
	ver, err := version.Parse(manifest.Version)
	require.NoError(tb, err)
	mod, err := version.ParseModule(fmt.Sprintf("%s@v%d", manifest.Name, ver.Major))
	require.NoError(tb, err)
	resolved, err := resolve.Resolve(context.Background(), resolve.DirSource{Root: packs}, mod, files, nil)
	require.NoError(tb, err)

	texts := map[string]string{}
	for name, file := range files {
		texts[name] = string(file.Content)
	}

	return Open(NewABI(), mod, resolved.Closure, texts), texts
}

// fixture is a stable editor buffer for cursor positions; the corpus and
// protocol tests exercise the shipped packages and tests.
func fixture(tb testing.TB) (*Workspace, map[string]string) {
	tb.Helper()

	return openDir(tb, fixtureDir, fixturePacks)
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

// sourceLine finds a unique source anchor without tying navigation to file layout.
func sourceLine(tb testing.TB, src, anchor string) int32 {
	tb.Helper()
	require.Equal(tb, 1, strings.Count(src, anchor), "unique anchor %q", anchor)
	before, _, _ := strings.Cut(src, anchor)
	return int32(strings.Count(before, "\n") + 1)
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
	ws, texts := fixture(t)

	def, ok := ws.Definition("test.star", find(t, texts, "test.star", "stroppy", 11))
	require.True(t, ok)
	require.Equal(t, "stroppy/std@v0/stroppy.star", def.File)
	require.Equal(t, "stroppy", word(t, ws.depText(def.File), def.Pos))
}

// A field of a loaded module struct: the definition is what the field is
// bound to in the dependency (stroppy.release is std's def release).
func TestDefinitionOfModuleField(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t)

	def, ok := ws.Definition("test.star", find(t, texts, "test.star", "release", 11))
	require.True(t, ok)
	require.Equal(t, "stroppy/std@v0/stroppy.star", def.File)
	require.Equal(t, sourceLine(t, ws.depText(def.File), "def release("), def.Pos.Line)
	require.Equal(t, "release", word(t, ws.depText(def.File), def.Pos))
}

// Inside a dependency's file a name still jumps to its definition: the
// value of a struct field to the function it names.
func TestDefinitionInDependency(t *testing.T) {
	t.Parallel()
	ws, _ := fixture(t)

	file := "stroppy/std@v0/stroppy.star"
	deps := map[string]string{file: ws.depText(file)}
	line := sourceLine(t, deps[file], "release = release,")
	value := syntax.Position{Line: line, Col: int32(strings.LastIndex(nthLine(deps[file], line), "release")) + 1}

	def, ok := ws.Definition(file, value)
	require.True(t, ok)
	require.Equal(t, file, def.File)
	require.Equal(t, sourceLine(t, ws.depText(def.File), "def release("), def.Pos.Line)
}

// A package's own global: its definition is its assignment; a use jumps
// to the same place.
func TestDefinitionOfGlobal(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t)

	at := find(t, texts, "test.star", "warehouses", 17)
	def, ok := ws.Definition("test.star", at)
	require.True(t, ok)
	require.True(t, samePlace(at, def.Pos), "%v vs %v", at, def.Pos)
	require.Equal(t, "warehouses", word(t, texts["test.star"], def.Pos))
}

// A name the test file loads from the package file: references in both.
func TestReferencesAcrossFiles(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t)

	refs := ws.References("test.star", find(t, texts, "test.star", "tpcc", sourceLine(t, texts["test.star"], `tpcc = test("stroppy/postgres-tpcc",`)))
	require.NotEmpty(t, refs)

	files := map[string]int{}
	for _, ref := range refs {
		files[ref.File]++
		require.Equal(t, "tpcc", word(t, texts[ref.File], ref.Pos))
	}

	// The key string of test("tpcc", ...) is not an identifier: the
	// definition is the file's only one.
	require.Equal(t, 1, files["test.star"])
	require.GreaterOrEqual(t, files["tpcc_test.star"], 2, "the test file loads and uses it")
}

// Rename of a global the test file loads: edits in both files, the load's
// remote name included; every edit covers the old name.
func TestRenameAcrossFiles(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t)

	edits := ws.Rename("test.star", find(t, texts, "test.star", "tpcc", sourceLine(t, texts["test.star"], `tpcc = test("stroppy/postgres-tpcc",`)), "tpcc2")
	require.NotEmpty(t, edits)

	files := map[string]int{}
	for _, edit := range edits {
		files[edit.File]++
		require.Equal(t, "tpcc2", edit.Text)
		require.Equal(t, "tpcc", word(t, texts[edit.File], edit.Start))
	}

	require.Equal(t, 1, files["test.star"])
	require.GreaterOrEqual(t, files["tpcc_test.star"], 2)
}

// A core primitive jumps to its stub: a loaded builtin to its def, a
// record's builtin through the record, an object's attribute to its
// field in the object type's struct, a method on to its def.
func TestDefinitionOfPrimitive(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		word string
		line int32
		// nth picks the occurrence of word on the line (0 = first).
		nth   int
		file  string
		lands string
	}{
		{"a loaded builtin", "failure", 53, 0, "@test.star", "def failure("},
		{"a stand builtin", "service", 64, 0, "@stand.star", "def service("},
		{"a record's builtin", "int", 15, 0, "@test.star", "def input.int("},
		{"a ctx builtin through a parameter", "container", 89, 0, "@ctx.star", "def ctx.container("},
		{"an object's field", "image", 66, 1, "@stand.star", "    image: str"},
		{"an object's method", "first", 64, 0, "@stand.star", "    def first(self"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ws, texts := fixture(t)

			src := nthLine(texts["test.star"], c.line)
			at := -1
			for i, from := 0, 0; i <= c.nth; i++ {
				at = indexName(src[from:], c.word) + from
				from = at + 1
			}
			require.GreaterOrEqual(t, at, 0)

			def, ok := ws.Definition("test.star", syntax.Position{Line: c.line, Col: int32(at) + 1})
			require.True(t, ok, "%s on line %d", c.word, c.line)
			require.Equal(t, c.file, def.File)

			require.Contains(t, nthLine(ws.stubText(def.File), def.Pos.Line), c.lands)
		})
	}
}

// A name assigned from itself has no type: the jump finds nothing and
// returns instead of recursing.
func TestDefinitionOfSelfReferringField(t *testing.T) {
	t.Parallel()
	ws, _ := fixture(t)

	ws.Set("loop.star", "a = a.b\nc = a.b\n")
	_, found := ws.Definition("loop.star", syntax.Position{Line: 2, Col: 7})
	require.False(t, found)
}

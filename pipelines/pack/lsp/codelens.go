package lsp

import (
	"go.starlark.net/syntax"
)

// CodeLens is an action the editor shows above a line: here the one
// command of the platform, «run pack test», on every test case and on
// the test's declaration.
type CodeLens struct {
	Pos syntax.Position
	// File is the test file to run; empty for the whole package.
	File string
}

// CodeLenses are the «pack test» lenses of a file: on every `def test_*`
// of a test file, and on the test(...) declaration of an export.
func (ws *Workspace) CodeLenses(name string) []CodeLens {
	idx, ok := ws.Index(name)
	if !ok || idx.File == nil {
		return nil
	}

	var out []CodeLens

	for _, stmt := range idx.File.Stmts {
		def, isDef := stmt.(*syntax.DefStmt)
		if isDef && hasTestPrefix(def.Name.Name) {
			out = append(out, CodeLens{Pos: def.Name.NamePos, File: name})
		}
	}

	if sym, found := idx.Lookup(testDeclaration(idx)); found && sym.Kind == KindObject && sym.Type == wordTest {
		out = append(out, CodeLens{Pos: sym.Pos})
	}

	return out
}

// testDeclaration is the name of the file's test(...) binding, "" when none.
func testDeclaration(idx *Index) string {
	for _, sym := range idx.Syms {
		if sym.Kind == KindObject && sym.Type == wordTest {
			return sym.Name
		}
	}

	return ""
}

// hasTestPrefix reports whether a function name marks a test case.
func hasTestPrefix(name string) bool { return len(name) > 5 && name[:5] == "test_" }

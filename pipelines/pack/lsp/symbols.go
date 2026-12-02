package lsp

import (
	"github.com/bazelbuild/buildtools/build"
	"go.starlark.net/syntax"
)

// DocumentSymbol is an entry of the editor's outline.
type DocumentSymbol struct {
	Name string
	// Detail: the object type, the loaded module, "function" or "".
	Detail string
	Kind   SymbolKind
	Pos    syntax.Position
	// End is the end of the whole statement.
	End syntax.Position
}

// Symbols are the file's top-level declarations in source order, with
// the end of each statement.
func (ws *Workspace) Symbols(name string) []DocumentSymbol {
	idx, ok := ws.Index(name)
	if !ok || idx.File == nil {
		return nil
	}

	ends := statementEnds(idx)

	out := make([]DocumentSymbol, 0, len(idx.Syms))
	for _, sym := range idx.Syms {
		detail := sym.Type
		if sym.Kind == KindFunction {
			detail = string(KindFunction)
		}

		out = append(out, DocumentSymbol{Name: sym.Name, Detail: detail, Kind: sym.Kind, Pos: sym.Pos, End: ends[sym.Pos]})
	}

	return out
}

// statementEnds maps each top-level symbol's position to its statement's end.
func statementEnds(idx *Index) map[syntax.Position]syntax.Position {
	out := map[syntax.Position]syntax.Position{}

	for _, sym := range idx.Syms {
		for _, stmt := range idx.File.Stmts {
			start, end := stmt.Span()
			if covers(start, end, sym.Pos) {
				out[sym.Pos] = end
			}
		}
	}

	return out
}

// FormatResult is a formatting's edits: the whole document replaced.
type FormatResult struct {
	Text string
	// Formatted is false when the formatter cannot parse the file (a
	// construct of the platform dialect it does not know): the text is
	// returned untouched.
	Formatted bool
}

// Format reformats a file with buildifier's formatter (buildtools); the
// platform's dialect is Starlark, which buildtools parses but for a few
// constructs (`while`), where the text is left as the author wrote it.
func Format(src string) FormatResult {
	file, err := build.ParseBzl("f.star", []byte(src))
	if err != nil || file == nil {
		return FormatResult{Text: src}
	}

	return FormatResult{Text: string(build.Format(file)), Formatted: true}
}

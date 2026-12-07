package lsp

import (
	"context"
	"sort"
	"strings"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The editor's navigation over the package: links, highlights, folding,
// selection, the call hierarchy, the type behind an object, formatting of
// a range, semantic tokens of a range, the symbols of the package and its
// dependencies, quick fixes, and the keys of the locale files as first-class
// citizens (definition, references, rename from a text to its object and
// back).

// DocumentLink makes every load address clickable: the dependency's file in
// the closure, or the package file a relative load names.
func (s *Session) DocumentLink(
	_ context.Context, params *protocol.DocumentLinkParams,
) ([]protocol.DocumentLink, error) {
	file := s.path(params.TextDocument.URI)

	idx, ok := s.ws.Index(file)
	if !ok || idx.File == nil {
		return nil, nil
	}

	var out []protocol.DocumentLink

	for _, stmt := range idx.File.Stmts {
		load, isLoad := stmt.(*syntax.LoadStmt)
		if !isLoad || load.Module == nil {
			continue
		}

		target, loads := s.ws.target(file, &Symbol{Type: moduleName(load)})
		if !loads || !s.ws.Has(target) {
			continue
		}

		document := s.docURI(target)
		start, end := load.Module.Span()

		out = append(out, protocol.DocumentLink{
			Range:  protocol.Range{Start: s.pos(file, start), End: s.pos(file, end)},
			Target: &document,
		})
	}

	return out, nil
}

// loadDefinition is the jump from a load statement's strings: the module
// string opens the dependency file, a remote name jumps to its definition
// there. The position is the parser's.
func (s *Session) loadDefinition(file string, position syntax.Position) *protocol.Location {
	idx, ok := s.ws.Index(file)
	if !ok || idx.File == nil {
		return nil
	}

	for _, stmt := range idx.File.Stmts {
		load, isLoad := stmt.(*syntax.LoadStmt)
		if !isLoad {
			continue
		}

		if location := s.loadTarget(file, load, position); location != nil {
			return location
		}
	}

	return nil
}

// loadTarget is the jump target for a position inside one load statement:
// its module string, or a remote name's string.
func (s *Session) loadTarget(file string, load *syntax.LoadStmt, position syntax.Position) *protocol.Location {
	if load.Module != nil {
		start, end := load.Module.Span()
		if position.Line == start.Line && position.Col >= start.Col && position.Col <= end.Col {
			return s.moduleDefinition(file, load)
		}
	}

	for _, from := range load.From {
		start, end := from.Span()
		if position.Line == start.Line && position.Col >= start.Col && position.Col <= end.Col {
			return s.remoteDefinition(file, load, from.Name)
		}
	}

	return nil
}

// moduleDefinition is the dependency file a load's module string names.
func (s *Session) moduleDefinition(file string, load *syntax.LoadStmt) *protocol.Location {
	target, loads := s.ws.target(file, &Symbol{Type: moduleName(load)})
	if !loads || !s.ws.Has(target) {
		return nil
	}

	return &protocol.Location{
		URI: s.docURI(target),
		Range: protocol.Range{
			Start: protocol.Position{Line: 0, Character: 0},
			End:   protocol.Position{Line: 0, Character: 1},
		},
	}
}

// remoteDefinition is where a load's remote name is defined in its
// dependency.
func (s *Session) remoteDefinition(file string, load *syntax.LoadStmt, name string) *protocol.Location {
	target, loads := s.ws.target(file, &Symbol{Type: moduleName(load)})
	if !loads || !s.ws.Has(target) {
		return nil
	}

	dep, indexed := s.ws.indexed(target)
	if !indexed {
		return nil
	}

	symbol, found := dep.Lookup(name)
	if !found || symbol.Def == nil {
		return nil
	}

	defStart, defEnd := symbol.Def.Span()

	return &protocol.Location{
		URI:   s.docURI(target),
		Range: protocol.Range{Start: s.pos(target, defStart), End: s.pos(target, defEnd)},
	}
}

// DocumentHighlight is every occurrence of the name under the cursor in
// the file: the definition is a write, the uses are reads.
func (s *Session) DocumentHighlight(
	_ context.Context, params *protocol.DocumentHighlightParams,
) ([]protocol.DocumentHighlight, error) {
	file, spot, ok := s.at(params.TextDocumentPositionParams)
	if !ok {
		return nil, nil
	}

	idx, _ := s.ws.indexed(file)

	name, isName := idx.At(spot).(*syntax.Ident)
	if !isName {
		return nil, nil
	}

	var out []protocol.DocumentHighlight

	for _, sym := range idx.Syms {
		if sym.Def == nil || sym.Def.Name != name.Name {
			continue
		}

		out = append(out, protocol.DocumentHighlight{
			Range: s.wordRange(file, sym.Def.NamePos, name.Name), Kind: protocol.DocumentHighlightKindWrite,
		})

		for _, ref := range idx.References(sym) {
			out = append(out, protocol.DocumentHighlight{
				Range: s.wordRange(file, ref, name.Name), Kind: protocol.DocumentHighlightKindRead,
			})
		}
	}

	return out, nil
}

// FoldingRange folds the file: every function, every multi-line call, the
// block of loads at the top and the test(...) declaration.
func (s *Session) FoldingRanges(
	_ context.Context, params *protocol.FoldingRangeParams,
) ([]protocol.FoldingRange, error) {
	file := s.path(params.TextDocument.URI)

	idx, ok := s.ws.Index(file)
	if !ok || idx.File == nil {
		return nil, nil
	}

	var out []protocol.FoldingRange

	kind := protocol.FoldingRangeKindRegion

	var firstLoad, lastLoad int32

	for _, stmt := range idx.File.Stmts {
		start, end := stmt.Span()
		if end.Line > start.Line {
			out = append(out, protocol.FoldingRange{
				StartLine: wire32(start.Line - 1), EndLine: wire32(end.Line - 1), Kind: kind,
			})
		}

		if load, isLoad := stmt.(*syntax.LoadStmt); isLoad {
			if firstLoad == 0 {
				firstLoad = start.Line
			}

			_, loadEnd := load.Span()
			lastLoad = loadEnd.Line
		}
	}

	if firstLoad > 0 && firstLoad < lastLoad {
		out = append(out, protocol.FoldingRange{
			StartLine: wire32(firstLoad - 1), EndLine: wire32(lastLoad - 1), Kind: protocol.FoldingRangeKindImports,
		})
	}

	return out, nil
}

// SelectionRange is the chain of syntax nodes around each position, the
// innermost first: the way "extend selection" walks out of a name to its
// statement.
func (s *Session) SelectionRange(
	_ context.Context, params *protocol.SelectionRangeParams,
) ([]protocol.SelectionRange, error) {
	file := s.path(params.TextDocument.URI)

	idx, ok := s.ws.Index(file)
	if !ok || idx.File == nil {
		return nil, nil
	}

	out := make([]protocol.SelectionRange, 0, len(params.Positions))

	for _, position := range params.Positions {
		var spans []protocol.Range

		syntax.Walk(idx.File, func(node syntax.Node) bool {
			if node == nil {
				return false
			}

			start, end := node.Span()
			if s.covers(file, start, end, position) {
				spans = append(spans, protocol.Range{Start: s.pos(file, start), End: s.pos(file, end)})
			}

			return true
		})

		// The outermost first, every following one nested in the previous: the
		// answer is the innermost, with its parents going outward.
		var innermost *protocol.SelectionRange

		for _, span := range spans {
			if innermost != nil && innermost.Range == span {
				continue
			}

			innermost = &protocol.SelectionRange{Range: span, Parent: innermost}
		}

		if innermost != nil {
			out = append(out, *innermost)
		}
	}

	return out, nil
}

// PrepareCallHierarchy is the function under the cursor as a hierarchy item.
func (s *Session) PrepareCallHierarchy(
	_ context.Context, params *protocol.CallHierarchyPrepareParams,
) ([]protocol.CallHierarchyItem, error) {
	file, at, ok := s.at(params.TextDocumentPositionParams)
	if !ok {
		return nil, nil
	}

	def := s.functionAt(file, at)
	if def == nil {
		return nil, nil
	}

	return []protocol.CallHierarchyItem{s.hierarchyItem(file, def)}, nil
}

// IncomingCalls are the calls of the function from the package's files.
func (s *Session) IncomingCalls(
	_ context.Context, params *protocol.CallHierarchyIncomingCallsParams,
) ([]protocol.CallHierarchyIncomingCall, error) {
	item := params.Item
	file := s.path(item.URI)

	def := s.functionAt(file, syntax.Position{
		Line: clamp32(int(item.Range.Start.Line) + 1), Col: clamp32(int(item.Range.Start.Character) + 1),
	})
	if def == nil {
		return nil, nil
	}

	var out []protocol.CallHierarchyIncomingCall

	for _, ref := range s.ws.callers(file, def.Name.Name) {
		caller := s.functionAt(ref.File, ref.Pos)
		if caller == nil {
			continue
		}

		out = append(out, protocol.CallHierarchyIncomingCall{
			From: s.hierarchyItem(ref.File, caller),
			FromRanges: []protocol.Range{
				s.wordRange(ref.File, syntax.Position{Line: ref.Pos.Line, Col: ref.Pos.Col}, def.Name.Name),
			},
		})
	}

	return out, nil
}

// OutgoingCalls are the functions the function under the cursor calls.
func (s *Session) OutgoingCalls(
	_ context.Context, params *protocol.CallHierarchyOutgoingCallsParams,
) ([]protocol.CallHierarchyOutgoingCall, error) {
	item := params.Item
	file := s.path(item.URI)

	def := s.functionAt(file, syntax.Position{
		Line: clamp32(int(item.Range.Start.Line) + 1), Col: clamp32(int(item.Range.Start.Character) + 1),
	})
	if def == nil {
		return nil, nil
	}

	var out []protocol.CallHierarchyOutgoingCall

	for _, call := range s.ws.callees(file, def) {
		callee := s.ws.functionByName(call.File, call.Name)
		if callee == nil {
			continue
		}

		out = append(out, protocol.CallHierarchyOutgoingCall{
			To: s.hierarchyItem(call.File, callee),
			FromRanges: []protocol.Range{
				s.wordRange(call.File, syntax.Position{Line: call.Pos.Line, Col: call.Pos.Col}, call.Name),
			},
		})
	}

	return out, nil
}

// TypeDefinition jumps from an object to where its type is applied: the
// builtin that made it, whose hover carries the ABI's documentation.
func (s *Session) TypeDefinition(
	_ context.Context, params *protocol.TypeDefinitionParams,
) (protocol.DefinitionResult, error) {
	file, spot, ok := s.at(params.TextDocumentPositionParams)
	if !ok {
		return protocol.LocationSlice{}, nil
	}

	idx, _ := s.ws.indexed(file)

	ident, isIdent := idx.At(spot).(*syntax.Ident)
	if !isIdent {
		return protocol.LocationSlice{}, nil
	}

	sym, found := idx.Lookup(ident.Name)
	if !found || sym.Constructor == nil {
		return protocol.LocationSlice{}, nil
	}

	start, _ := sym.Constructor.Fn.Span()

	return LocationSlice{s.location(Location{File: file, Pos: start})}, nil
}

// RangeFormatting formats a range of the file: the whole file is formatted
// and the lines of the range take the formatted text when the line counts
// agree; otherwise the whole document is the edit (a formatter's output for
// a range depends on the file).
func (s *Session) RangeFormatting(
	_ context.Context, params *protocol.DocumentRangeFormattingParams,
) ([]protocol.TextEdit, error) {
	file := s.path(params.TextDocument.URI)
	text := s.ws.Text(file)

	result := Format(text)
	if !result.Formatted || result.Text == text {
		return nil, nil
	}

	from, lastLine := int(params.Range.Start.Line), int(params.Range.End.Line)

	before, after := strings.Split(text, "\n"), strings.Split(result.Text, "\n")
	if len(before) != len(after) || lastLine >= len(after) {
		return []protocol.TextEdit{{Range: s.wholeDocument(text), NewText: result.Text}}, nil
	}

	original := strings.Join(before[from:lastLine+1], "\n")

	formatted := strings.Join(after[from:lastLine+1], "\n")
	if original == formatted {
		return nil, nil
	}

	start := protocol.Position{Line: params.Range.Start.Line, Character: 0}
	end := protocol.Position{Line: wire32(clamp32(lastLine)), Character: wire32(clamp32(len(after[lastLine])))}

	return []protocol.TextEdit{{Range: protocol.Range{Start: start, End: end}, NewText: formatted}}, nil
}

// SemanticTokensRange highlights a range of the file.
func (s *Session) SemanticTokensRange(
	_ context.Context,
	params *protocol.SemanticTokensRangeParams,
) (*protocol.SemanticTokens, error) {
	file := s.path(params.TextDocument.URI)
	from, to := clamp32(int(params.Range.Start.Line)+1), clamp32(int(params.Range.End.Line)+1)

	var tokens []Token

	for _, tok := range s.ws.Tokens(file) {
		if tok.Line >= from && tok.Line <= to {
			tokens = append(tokens, tok)
		}
	}

	return &protocol.SemanticTokens{Data: s.encode(file, tokens)}, nil
}

// SemanticTokensFullDelta answers a delta request with the full tokens: a
// client must accept a full answer.
func (s *Session) SemanticTokensFullDelta(
	ctx context.Context, params *protocol.SemanticTokensDeltaParams,
) (protocol.SemanticTokensDeltaResult, error) {
	return s.SemanticTokensFull(ctx, &protocol.SemanticTokensParams{TextDocument: params.TextDocument})
}

// Symbols (the protocol's workspace-wide symbol search) is every symbol
// of the package and of its dependencies whose name carries the query, the
// package's first.
func (s *Session) Symbols(
	_ context.Context, params *protocol.WorkspaceSymbolParams,
) (protocol.WorkspaceSymbolResult, error) {
	query := strings.ToLower(params.Query)
	// Never nil: a nil slice is `null` on the wire, not an empty list.
	out := []protocol.WorkspaceSymbol{}

	for _, file := range s.ws.Paths() {
		out = append(out, s.symbolsMatching(file, query)...)
	}

	for _, addr := range s.ws.Dependencies() {
		for _, file := range s.ws.DependencyFiles(addr) {
			out = append(out, s.symbolsMatching(addr+"/"+file, query)...)
		}
	}

	return protocol.WorkspaceSymbolSlice(out), nil
}

// CodeAction is the quick fixes for the diagnostics inside the request's
// range: the live diagnostics of the file, so a client without a memory for
// diagnostic data (Monaco's markers) gets the same fixes as one with it.
func (s *Session) CodeAction(
	ctx context.Context, params *protocol.CodeActionParams,
) ([]protocol.CommandOrCodeAction, error) {
	file := s.path(params.TextDocument.URI)

	diagnostics, err := s.ws.Check(ctx)
	if err != nil {
		return nil, err
	}

	diagnostics = append(diagnostics, s.ws.LocaleDiagnostics()...)

	inRange := make([]Diagnostic, 0, len(diagnostics))
	for _, d := range diagnostics {
		if d.File == file && s.overlaps(d, params.Range) {
			inRange = append(inRange, d)
		}
	}

	fixes := s.ws.Fixes(file, inRange)
	out := make([]protocol.CommandOrCodeAction, 0, len(fixes))

	for i := range fixes {
		fix := fixes[i]

		kind := protocol.CodeActionKindQuickFix
		if fix.Kind == fixRefactor {
			kind = protocol.CodeActionKindRefactor
		}

		action := protocol.CodeAction{
			Title: fix.Title, Kind: &kind,
			Diagnostics: []protocol.Diagnostic{s.diagnostic(fix.Diagnostic)},
		}

		preferred := true
		action.IsPreferred = &preferred
		action.Edit = s.workspaceEdit(fix.Edit)
		out = append(out, &action)
	}

	return out, nil
}

// overlaps reports whether a finding sits inside a range of the same file.
func (s *Session) overlaps(d Diagnostic, span protocol.Range) bool {
	start := protocol.Position{Line: wire32(nonnegative(d.Line - 1))}
	end := start

	return span.Start.Line <= start.Line && end.Line <= span.End.Line
}

// symbolsMatching are the top-level symbols of a file whose name carries the
// query; a dependency's file is addressed as `addr/file`.
func (s *Session) symbolsMatching(file, query string) []protocol.WorkspaceSymbol {
	idx, ok := s.ws.indexed(file)
	if !ok || idx.File == nil {
		return nil
	}

	var out []protocol.WorkspaceSymbol

	for _, sym := range idx.Syms {
		if sym.Kind == KindLoaded || (query != "" && !strings.Contains(strings.ToLower(sym.Name), query)) {
			continue
		}

		out = append(out, protocol.WorkspaceSymbol{
			Name: sym.Name, Kind: symbolKind(sym.Kind), Location: &protocol.Location{URI: s.docURI(file), Range: protocol.Range{
				Start: s.pos(file, sym.Pos), End: s.pos(file, sym.Pos),
			}},
		})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}

// hierarchyItem is a function as a call-hierarchy item.
func (s *Session) hierarchyItem(file string, def *syntax.DefStmt) protocol.CallHierarchyItem {
	kind := protocol.SymbolKindFunction
	start, end := def.Span()

	return protocol.CallHierarchyItem{
		Name: def.Name.Name, Kind: kind, URI: s.docURI(file), Tags: []protocol.SymbolTag{},
		Range:          protocol.Range{Start: s.pos(file, start), End: s.pos(file, end)},
		SelectionRange: s.wordRange(file, def.Name.NamePos, def.Name.Name),
	}
}

// functionAt is the function whose body contains a position (the def line
// itself included).
func (s *Session) functionAt(file string, position syntax.Position) *syntax.DefStmt {
	idx, ok := s.ws.Index(file)
	if !ok || idx.File == nil {
		return nil
	}

	for _, stmt := range idx.File.Stmts {
		def, isDef := stmt.(*syntax.DefStmt)
		if !isDef {
			continue
		}

		start, end := def.Span()
		if position.Line >= start.Line && position.Line <= end.Line {
			return def
		}
	}

	return nil
}

// wordRange is the range of a name at a position.
func (s *Session) wordRange(file string, position syntax.Position, name string) protocol.Range {
	start := s.pos(file, position)

	end := protocol.Position{Line: start.Line, Character: start.Character + wire32(clamp32(len(name)))}

	return protocol.Range{Start: start, End: end}
}

// covers reports whether a wire position is inside a byte span.
func (s *Session) covers(file string, start, end syntax.Position, position protocol.Position) bool {
	line := clamp32(int(position.Line) + 1)
	if line < start.Line || line > end.Line {
		return false
	}

	column := clamp32(int(position.Character))

	if line == start.Line && column < s.encoding.offset(s.ws.LineText(file, start.Line), start.Col) {
		return false
	}

	if line == end.Line && column > s.encoding.offset(s.ws.LineText(file, end.Line), end.Col) {
		return false
	}

	return true
}

// workspaceEdit is the protocol's shape of edits grouped by file.
func (s *Session) workspaceEdit(edits []Edit) *protocol.WorkspaceEdit {
	changes := map[uri.URI][]protocol.TextEdit{}

	for _, edit := range edits {
		changes[s.docURI(edit.File)] = append(changes[s.docURI(edit.File)], protocol.TextEdit{
			Range:   protocol.Range{Start: s.pos(edit.File, edit.Start), End: s.pos(edit.File, edit.End)},
			NewText: edit.Text,
		})
	}

	return &protocol.WorkspaceEdit{Changes: changes}
}

// Registry lists the versions of a module, for pack.star's dependencies.
type Registry interface {
	Versions(ctx context.Context, module version.Module) ([]version.Version, error)
}

// versionsOf is the available versions of a module from the registry (""
// without a registry).
func (s *Session) versionsOf(ctx context.Context, module string) []string {
	if s.Registry == nil {
		return nil
	}

	mod, err := version.ParseModule(module)
	if err != nil {
		return nil
	}

	found, err := s.Registry.Versions(ctx, mod)
	if err != nil {
		return nil
	}

	out := make([]string, 0, len(found))
	for _, v := range found {
		out = append(out, v.String())
	}

	sort.Strings(out)

	return out
}

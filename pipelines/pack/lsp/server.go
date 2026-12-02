package lsp

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/go-json-experiment/json"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
)

// Command name of «pack test».
const CommandPackTest = "stroppy.packTest"

// Session is one editor connection: the workspace as the client holds it
// and the client to push diagnostics and messages to.
type Session struct {
	protocol.UnimplementedServer
	// ws is the workspace; named, since its methods share the protocol's names.
	ws *Workspace
	// Root is the path every package file's document sits under: the
	// package directory for stdio, a virtual one for the web.
	Root string
	// Command runs «pack test» for a test file ("" = the whole package)
	// and returns the verdict to show; nil hides the lens.
	Command func(ctx context.Context, file string) (string, error)
	// Registry lists the versions of a module (pack.star's deps); nil offers none.
	Registry Registry
	// Limits bound the live checks; zero means the host's defaults.

	client  protocol.Client
	stopped atomic.Bool
}

// Compile-time check of the server interface.
var _ protocol.Server = (*Session)(nil)

// Initialize answers with the server's capabilities.
func (s *Session) Initialize(context.Context, *protocol.InitializeParams) (*protocol.InitializeResult, error) {
	kind := protocol.TextDocumentSyncKindFull
	open := true

	return &protocol.InitializeResult{
		Capabilities: protocol.ServerCapabilities{
			PositionEncoding:   protocol.PositionEncodingKindUTF16,
			TextDocumentSync:   &protocol.TextDocumentSyncOptions{OpenClose: &open, Change: &kind},
			CompletionProvider: &protocol.CompletionOptions{TriggerCharacters: []string{".", "(", "="}},
			HoverProvider:      protocol.Boolean(true),
			SignatureHelpProvider: &protocol.SignatureHelpOptions{
				TriggerCharacters: []string{"(", ","}, RetriggerCharacters: []string{","},
			},
			DefinitionProvider:              protocol.Boolean(true),
			ReferencesProvider:              protocol.Boolean(true),
			RenameProvider:                  &protocol.RenameOptions{PrepareProvider: &open},
			DocumentSymbolProvider:          protocol.Boolean(true),
			SemanticTokensProvider:          &protocol.SemanticTokensOptions{Legend: legend(), Full: protocol.Boolean(true)},
			InlayHintProvider:               protocol.Boolean(true),
			CodeLensProvider:                &protocol.CodeLensOptions{},
			DocumentFormattingProvider:      protocol.Boolean(true),
			ExecuteCommandProvider:          protocol.ExecuteCommandOptions{Commands: []string{CommandPackTest}},
			DocumentLinkProvider:            &protocol.DocumentLinkOptions{},
			DocumentHighlightProvider:       protocol.Boolean(true),
			FoldingRangeProvider:            protocol.Boolean(true),
			SelectionRangeProvider:          protocol.Boolean(true),
			CallHierarchyProvider:           protocol.Boolean(true),
			TypeDefinitionProvider:          protocol.Boolean(true),
			DocumentRangeFormattingProvider: protocol.Boolean(true),
			WorkspaceSymbolProvider:         protocol.Boolean(true),
			CodeActionProvider: &protocol.CodeActionOptions{CodeActionKinds: []protocol.CodeActionKind{
				protocol.CodeActionKindQuickFix, protocol.CodeActionKindRefactor,
			}},
		},
		ServerInfo: protocol.ServerInfo{Name: "stroppy-pack", Version: protocol.NewOptional("0.8")},
	}, nil
}

// legend is the semantic token legend the server declares.
func legend() protocol.SemanticTokensLegend {
	return protocol.SemanticTokensLegend{TokenTypes: Legend(), TokenModifiers: []string{}}
}

// Initialized is the client's acknowledgement; nothing to do.
func (s *Session) Initialized(context.Context, *protocol.InitializedParams) error { return nil }

// Shutdown marks a clean stop.
func (s *Session) Shutdown(ctx context.Context) error {
	_, cancel := context.WithCancel(ctx)
	defer cancel()

	s.stopped.Store(true)

	return nil
}

// Exit is the client's last word; the connection closes after it.
func (s *Session) Exit(ctx context.Context) error {
	_, cancel := context.WithCancel(ctx)
	defer cancel()

	return nil
}

// DidOpen takes the client's text of a file and checks it.
func (s *Session) DidOpen(ctx context.Context, params *protocol.DidOpenTextDocumentParams) error {
	s.ws.Set(s.path(params.TextDocument.URI), params.TextDocument.Text)

	return s.publish(ctx, params.TextDocument.URI)
}

// DidChange takes the client's last text of a file (full sync) and checks it.
func (s *Session) DidChange(ctx context.Context, params *protocol.DidChangeTextDocumentParams) error {
	if len(params.ContentChanges) == 0 {
		return nil
	}

	event := params.ContentChanges[len(params.ContentChanges)-1]

	// Full sync: the client sends the whole document.
	switch change := event.(type) {
	case *protocol.TextDocumentContentChangeWholeDocument:
		s.ws.Set(s.path(params.TextDocument.URI), change.Text)
	default:
		return nil
	}

	return s.publish(ctx, params.TextDocument.URI)
}

// DidClose keeps the file as last held: the closure still needs it.
func (s *Session) DidClose(context.Context, *protocol.DidCloseTextDocumentParams) error { return nil }

// publish pushes the live diagnostics of one document.
func (s *Session) publish(ctx context.Context, document uri.URI) error {
	if s.client == nil {
		return nil
	}

	diagnostics, err := s.ws.Check(ctx)
	if err != nil {
		return err
	}

	diagnostics = append(diagnostics, s.ws.LocaleDiagnostics()...)

	out := make([]protocol.Diagnostic, 0, len(diagnostics))
	for _, d := range diagnostics {
		if s.docURI(d.File) != document {
			continue
		}

		out = append(out, s.diagnostic(d))
	}

	params := &protocol.PublishDiagnosticsParams{URI: document, Diagnostics: out}
	if err := s.client.PublishDiagnostics(ctx, params); err != nil {
		return fmt.Errorf("lsp: publish diagnostics: %w", err)
	}

	return nil
}

// path is a document's package path.
func (s *Session) path(document uri.URI) string {
	return strings.TrimPrefix(document.FsPath(), s.Root+"/")
}

// docURI is a package file's document.
func (s *Session) docURI(file string) uri.URI { return uri.File(s.Root + "/" + file) }

// diagnostic is one finding on the wire.
func (s *Session) diagnostic(finding Diagnostic) protocol.Diagnostic {
	severity := protocol.DiagnosticSeverityError
	if finding.Severity == check.SevWarning {
		severity = protocol.DiagnosticSeverityWarning
	}

	start := protocol.Position{Line: wire32(nonnegative(finding.Line - 1))}
	if finding.Col > 0 {
		start = s.pos(finding.File, syntax.Position{Line: finding.Line, Col: finding.Col})
	}

	end := start
	end.Character++

	return protocol.Diagnostic{
		Range: protocol.Range{Start: start, End: end}, Severity: severity, Code: protocol.String(finding.Code),
		Source: protocol.NewOptional("stroppy"), Message: protocol.String(finding.Message),
		Data: s.dataOf(finding),
	}
}

// dataOf is a finding on the diagnostic, for its quick fix.
func (s *Session) dataOf(finding Diagnostic) protocol.LSPAny {
	if len(finding.Params) == 0 {
		return nil
	}

	raw, err := json.Marshal(finding)
	if err != nil {
		return nil
	}

	return protocol.LSPAny(raw)
}

// renameEdits are the edits of a rename: a locale key renames in the code
// and in every language's file, a name in the package.
func (s *Session) renameEdits(file string, at syntax.Position, newName string) []Edit {
	if _, isKey := s.ws.KeyAt(file, at); isKey {
		return s.ws.RenameKey(file, at, newName)
	}

	return s.ws.Rename(file, at, newName)
}

// Hover documents the name under the cursor.
func (s *Session) Hover(_ context.Context, params *protocol.HoverParams) (*protocol.Hover, error) {
	file, position, ok := s.at(params.TextDocumentPositionParams)
	if !ok {
		return nil, nil
	}

	hover, found := s.ws.Hover(file, position)
	if !found {
		return nil, nil
	}

	hoverRange := protocol.Range{
		Start: s.pos(file, syntax.Position{Line: hover.Pos.Line, Col: hover.Pos.Col}),
		End:   s.pos(file, syntax.Position{Line: hover.End.Line, Col: hover.End.Col}),
	}

	contents := &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: hover.Contents}

	return &protocol.Hover{Contents: contents, Range: &hoverRange}, nil
}

// Completion is what fits at the cursor.
func (s *Session) Completion(_ context.Context, params *protocol.CompletionParams) (protocol.CompletionResult, error) {
	file, position, ok := s.at(params.TextDocumentPositionParams)
	if !ok {
		return nil, nil
	}

	items := s.ws.Complete(file, position)
	out := make([]protocol.CompletionItem, 0, len(items))

	for _, item := range items {
		wire := protocol.CompletionItem{
			Label: item.Label, Kind: completionKind(item.Kind), Detail: protocol.NewOptional(item.Detail),
			Documentation: &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: item.Doc},
		}
		if item.SortText != "" {
			wire.SortText = protocol.NewOptional(item.SortText)
		}

		if item.Snippet != "" {
			wire.InsertText = protocol.NewOptional(item.Snippet)
			wire.InsertTextFormat = protocol.InsertTextFormatSnippet
		}

		if item.Import != nil {
			if edit, loaded := s.ws.LoadEdit(file, item.Import.Module, item.Import.Name); loaded {
				wire.AdditionalTextEdits = []protocol.TextEdit{{
					Range: protocol.Range{Start: s.pos(file, edit.Start), End: s.pos(file, edit.End)}, NewText: edit.Text,
				}}
			}
		}

		out = append(out, wire)
	}

	return &protocol.CompletionList{IsIncomplete: false, Items: out}, nil
}

// completionKind maps the server's symbol kinds to the protocol's.
func completionKind(kind SymbolKind) protocol.CompletionItemKind {
	switch kind {
	case KindFunction:
		return protocol.CompletionItemKindFunction
	case KindObject, KindLoaded:
		return protocol.CompletionItemKindField
	default:
		return protocol.CompletionItemKindVariable
	}
}

// SignatureHelp documents the call the cursor is in.
func (s *Session) SignatureHelp(
	_ context.Context, params *protocol.SignatureHelpParams,
) (*protocol.SignatureHelp, error) {
	file, position, ok := s.at(params.TextDocumentPositionParams)
	if !ok {
		return nil, nil
	}

	sig, found := s.ws.SignatureHelp(file, position)
	if !found {
		return nil, nil
	}

	parameters := make([]protocol.ParameterInformation, 0, len(sig.Builtin.Params))
	for _, param := range sig.Builtin.Params {
		parameters = append(parameters, protocol.ParameterInformation{Label: protocol.String(param.Render())})
	}

	active := wire32(nonnegative(clamp32(sig.Active)))
	activeSignature := uint32(0)

	return &protocol.SignatureHelp{
		Signatures: []protocol.SignatureInformation{{
			Label:         sig.Builtin.Signature(),
			Documentation: &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: sig.Builtin.Doc},
			Parameters:    parameters,
		}},
		ActiveSignature: &activeSignature, ActiveParameter: protocol.NewNullable(active),
	}, nil
}

// Definition jumps to the definition.
func (s *Session) Definition(_ context.Context, params *protocol.DefinitionParams) (protocol.DefinitionResult, error) {
	file, position, ok := s.at(params.TextDocumentPositionParams)
	if !ok {
		return protocol.LocationSlice{}, nil
	}

	if targets, found := s.ws.KeyDefinition(file, position); found {
		out := make(LocationSlice, 0, len(targets))
		for _, target := range targets {
			out = append(out, s.location(target))
		}

		return out, nil
	}

	def, found := s.ws.Definition(file, position)
	if !found {
		return protocol.LocationSlice{}, nil
	}

	return LocationSlice{s.location(def)}, nil
}

// LocationSlice is a definition result of locations (the protocol's union).
type LocationSlice = protocol.LocationSlice

// location is a workspace location on the wire.
func (s *Session) location(loc Location) protocol.Location {
	at := s.pos(loc.File, syntax.Position{Line: loc.Pos.Line, Col: loc.Pos.Col})
	end := at
	end.Character++

	return protocol.Location{URI: s.docURI(loc.File), Range: protocol.Range{Start: at, End: end}}
}

// References are every use across the package.
func (s *Session) References(_ context.Context, params *protocol.ReferenceParams) ([]protocol.Location, error) {
	file, position, known := s.at(params.TextDocumentPositionParams)
	if !known {
		return nil, nil
	}

	if _, isKey := s.ws.KeyAt(file, position); isKey {
		refs := s.ws.KeyReferences(file, position)

		out := make([]protocol.Location, 0, len(refs))
		for _, ref := range refs {
			out = append(out, s.location(ref))
		}

		return out, nil
	}

	refs := s.ws.References(file, position)

	out := make([]protocol.Location, 0, len(refs))
	for _, ref := range refs {
		out = append(out, s.location(ref))
	}

	return out, nil
}

// PrepareRename is the range a rename edits at the cursor.
func (s *Session) PrepareRename(
	_ context.Context, params *protocol.PrepareRenameParams,
) (protocol.PrepareRenameResult, error) {
	file, position, ok := s.at(params.TextDocumentPositionParams)
	if !ok {
		return nil, nil
	}

	edits := s.renameEdits(file, position, s.ws.Text(file))
	if len(edits) == 0 {
		return nil, nil
	}

	return &protocol.Range{
		Start: s.pos(edits[0].File, syntax.Position{Line: edits[0].Start.Line, Col: edits[0].Start.Col}),
		End:   s.pos(edits[0].File, syntax.Position{Line: edits[0].End.Line, Col: edits[0].End.Col}),
	}, nil
}

// Rename edits the name everywhere the package uses it.
func (s *Session) Rename(_ context.Context, params *protocol.RenameParams) (*protocol.WorkspaceEdit, error) {
	file, position, ok := s.at(params.TextDocumentPositionParams)
	if !ok {
		return nil, nil
	}

	edits := s.renameEdits(file, position, params.NewName)
	changes := map[uri.URI][]protocol.TextEdit{}

	for _, edit := range edits {
		changes[s.docURI(edit.File)] = append(changes[s.docURI(edit.File)], protocol.TextEdit{
			Range: protocol.Range{
				Start: s.pos(edit.File, syntax.Position{Line: edit.Start.Line, Col: edit.Start.Col}),
				End:   s.pos(edit.File, syntax.Position{Line: edit.End.Line, Col: edit.End.Col}),
			},
			NewText: edit.Text,
		})
	}

	return &protocol.WorkspaceEdit{Changes: changes}, nil
}

// DocumentSymbol is the outline.
func (s *Session) DocumentSymbol(
	_ context.Context, params *protocol.DocumentSymbolParams,
) (protocol.DocumentSymbolResult, error) {
	file := s.path(params.TextDocument.URI)
	if _, known := s.ws.Index(file); !known {
		return nil, nil
	}

	symbols := s.ws.Symbols(file)
	out := make([]protocol.DocumentSymbol, 0, len(symbols))

	for _, sym := range symbols {
		name := s.pos(file, syntax.Position{Line: sym.Pos.Line, Col: sym.Pos.Col})

		out = append(out, protocol.DocumentSymbol{
			Name: sym.Name, Detail: &sym.Detail, Kind: symbolKind(sym.Kind),
			Range: protocol.Range{
				Start: name,
				End:   s.pos(file, syntax.Position{Line: sym.End.Line, Col: sym.End.Col}),
			},
			SelectionRange: protocol.Range{
				Start: name, End: s.pos(file, syntax.Position{Line: sym.Pos.Line, Col: sym.Pos.Col + clamp32(len(sym.Name))}),
			},
		})
	}

	return protocol.DocumentSymbolSlice(out), nil
}

// symbolKind maps the server's kinds to the protocol's.
func symbolKind(kind SymbolKind) protocol.SymbolKind {
	switch kind {
	case KindFunction:
		return protocol.SymbolKindFunction
	case KindObject:
		return protocol.SymbolKindClass
	case KindLoaded:
		return protocol.SymbolKindModule
	default:
		return protocol.SymbolKindVariable
	}
}

// SemanticTokensFull highlights the file.
func (s *Session) SemanticTokensFull(
	_ context.Context, params *protocol.SemanticTokensParams,
) (*protocol.SemanticTokens, error) {
	file := s.path(params.TextDocument.URI)

	return &protocol.SemanticTokens{Data: s.encode(file, s.ws.Tokens(file))}, nil
}

// InlayHint shows the defaults of omitted parameters and the platform's
// locked lines around `run` (design §7.1, §11.1): the latter open their
// line, with their documentation as the tooltip.
func (s *Session) InlayHint(_ context.Context, params *protocol.InlayHintParams) ([]protocol.InlayHint, error) {
	file := s.path(params.TextDocument.URI)
	inlays := s.ws.Inlays(file)
	locked := s.ws.LockedLines(file)
	out := make([]protocol.InlayHint, 0, len(inlays)+len(locked))

	for _, line := range locked {
		hint := protocol.InlayHint{
			Position: protocol.Position{Line: wire32(nonnegative(line.Line - 1))},
			Label:    protocol.InlayHintLabel(protocol.String("┃ " + line.Text + "  ")),
			Kind:     protocol.InlayHintKindType,
			Tooltip:  &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: line.Doc},
		}
		open := true
		hint.PaddingLeft = &open
		out = append(out, hint)
	}

	for _, inlay := range inlays {
		kind := protocol.InlayHintKindParameter

		out = append(out, protocol.InlayHint{
			Position: s.pos(file, syntax.Position{Line: inlay.Pos.Line, Col: inlay.Pos.Col}),
			Label:    protocol.String(strings.TrimSuffix(inlay.Text, ", ")), Kind: kind,
		})
	}

	return out, nil
}

// CodeLens offers «pack test» on the test cases and the test declaration.
func (s *Session) CodeLens(_ context.Context, params *protocol.CodeLensParams) ([]protocol.CodeLens, error) {
	if s.Command == nil {
		return nil, nil
	}

	file := s.path(params.TextDocument.URI)
	lenses := s.ws.CodeLenses(file)
	out := make([]protocol.CodeLens, 0, len(lenses))

	for _, lens := range lenses {
		target := lens.File
		if target == "" {
			target = file
		}

		at := s.pos(file, syntax.Position{Line: lens.Pos.Line, Col: lens.Pos.Col})

		out = append(out, protocol.CodeLens{
			Range: protocol.Range{Start: at, End: s.pos(file, syntax.Position{Line: lens.Pos.Line, Col: lens.Pos.Col + 1})},
			Command: protocol.Command{
				Title: "pack test", Command: CommandPackTest, Arguments: []protocol.LSPAny{s.lensArgument(target)},
			},
		})
	}

	return out, nil
}

// lensArgument is the test file as the command's argument on the wire: a
// JSON string, not a Go-quoted one.
func (s *Session) lensArgument(target string) protocol.LSPAny {
	raw, err := json.Marshal(target)
	if err != nil {
		return protocol.LSPAny(`""`)
	}

	return protocol.LSPAny(raw)
}

// ExecuteCommand runs «pack test» and shows the verdict.
func (s *Session) ExecuteCommand(ctx context.Context, params *protocol.ExecuteCommandParams) (protocol.LSPAny, error) {
	if params.Command != CommandPackTest || s.Command == nil || len(params.Arguments) == 0 {
		return nil, nil
	}

	var target string
	if err := json.Unmarshal(params.Arguments[0], &target); err != nil {
		return nil, fmt.Errorf("lsp: command argument: %w", err)
	}

	verdict, err := s.Command(ctx, target)
	if err != nil {
		return nil, err
	}

	// The verdict is the command's result for a client that shows it itself;
	// a client without a UI (a plain stdio session) gets a message too.
	message := &protocol.ShowMessageParams{Type: protocol.MessageTypeInfo, Message: verdict}
	if err := s.client.ShowMessage(ctx, message); err != nil {
		return nil, fmt.Errorf("lsp: show message: %w", err)
	}

	return protocol.LSPAny(verdict), nil
}

// Formatting reformats the file when buildifier can parse it.
func (s *Session) Formatting(
	_ context.Context, params *protocol.DocumentFormattingParams,
) ([]protocol.TextEdit, error) {
	file := s.path(params.TextDocument.URI)
	text := s.ws.Text(file)

	result := Format(text)
	if !result.Formatted || result.Text == text {
		return nil, nil
	}

	return []protocol.TextEdit{{Range: s.wholeDocument(text), NewText: result.Text}}, nil
}

// wholeDocument is the range covering all of a text, in UTF-16 units.
func (s *Session) wholeDocument(text string) protocol.Range {
	lines := strings.Split(text, "\n")

	return protocol.Range{
		Start: protocol.Position{Line: 0, Character: 0},
		End: protocol.Position{
			Line: wire32(clamp32(len(lines) - 1)), Character: wire32(clamp32(utf16Units(lines[len(lines)-1]))),
		},
	}
}

// pos is a parser position on the wire: 0-based line, UTF-16 units (the
// protocol's default encoding; the parser counts UTF-8 bytes).
func (s *Session) pos(file string, at syntax.Position) protocol.Position {
	return protocol.Position{
		Line:      wire32(nonnegative(at.Line - 1)),
		Character: wire32(nonnegative(byteToUTF16(s.ws.LineText(file, at.Line), at.Col-1) - 1)),
	}
}

// at is the file and parser position of a document position (UTF-16 units
// on the wire, bytes in the parser).
func (s *Session) at(params protocol.TextDocumentPositionParams) (string, syntax.Position, bool) {
	file := s.path(params.TextDocument.URI)
	if _, known := s.ws.Index(file); !known {
		return "", syntax.Position{}, false
	}

	units := clamp32(int(params.Position.Character))
	col := utf16ToByte(s.ws.LineText(file, clamp32(int(params.Position.Line+1))), units) + 1

	return file, syntax.Position{Line: clamp32(int(params.Position.Line + 1)), Col: col}, true
}

// encode is the semantic tokens of a file in the protocol's delta form:
// line, start and length in UTF-16 units.
func (s *Session) encode(file string, tokens []Token) []uint32 {
	out := make([]uint32, 0, len(tokens)*tokenFields)

	var prevLine, prevStart int32

	for _, tok := range tokens {
		start := byteToUTF16(s.ws.LineText(file, tok.Line), tok.Start-1)
		end := byteToUTF16(s.ws.LineText(file, tok.Line), tok.End-1)

		out = append(out,
			wire32(tok.Line-prevLine), wire32(start-1-prevStart), wire32(max(end-start, 1)),
			uint32(tok.Type), 0,
		)
		prevLine, prevStart = tok.Line, start-1
	}

	return out
}

// byteToUTF16 is the 1-based UTF-16 column of a 0-based UTF-8 byte offset
// on a line.
func byteToUTF16(line string, offset int32) int32 {
	if offset < 0 {
		return 1
	}

	if int(offset) >= len(line) {
		return clamp32(utf16Units(line)) + 1
	}

	// An offset inside a rune is the rune's start.
	for offset > 0 && !utf8.RuneStart(line[offset]) {
		offset--
	}

	return clamp32(utf16Units(line[:offset])) + 1
}

// utf16ToByte is the 0-based UTF-8 byte offset of a UTF-16 unit offset on a
// line; a unit in the middle of a surrogate pair lands before it.
func utf16ToByte(line string, units int32) int32 {
	if units <= 0 {
		return 0
	}

	var seen int32

	for _, char := range line {
		width := runeUnits(char)

		if seen+width > units {
			break
		}

		seen += width
	}

	if seen > 0 {
		// The bytes of the first `seen` units.
		var bytes int32

		var count int32

		for _, char := range line {
			if count >= seen {
				break
			}

			width := runeUnits(char)

			if count+width > seen {
				break
			}

			count += width
			bytes += clamp32(utf8.RuneLen(char))
		}

		return bytes
	}

	return 0
}

// astralUnits is the width of a rune beyond the BMP in UTF-16 code units.
const astralUnits = 2

// runeUnits is a rune's width in UTF-16 code units (an invalid rune counts
// as one).
func runeUnits(r rune) int32 {
	if utf16.RuneLen(r) == astralUnits {
		return astralUnits
	}

	return 1
}

// utf16Units is a string's length in UTF-16 code units.
func utf16Units(text string) int { return len(utf16.Encode([]rune(text))) }

// nonnegative clamps a column or line at zero.
func nonnegative(v int32) int32 { return max(v, 0) }

// wire32 is a non-negative int32 as the protocol's number (a delta is
// never negative: tokens and positions come in order).
func wire32(v int32) uint32 {
	if v < 0 {
		return 0
	}

	return uint32(v)
}

// LockedLinesRequest is the custom request of a client that draws the
// platform's locked lines as whole virtual lines (a view zone): the inlay
// hints are the fallback for every other client.
const LockedLinesRequest = "stroppy/lockedLines"

// LockedLines are the locked lines of a document.
func (s *Session) LockedLines(_ context.Context, params *protocol.TextDocumentIdentifier) ([]LockedLine, error) {
	return s.ws.LockedLines(s.path(params.URI)), nil
}

// Symbols (a workspace-wide symbol search) is not offered: a package's
// symbols are its documents'. Defined to settle the name the embedded
// workspace shares with the protocol.
func (s *Session) Symbols(context.Context, *protocol.WorkspaceSymbolParams) (protocol.WorkspaceSymbolResult, error) {
	return nil, nil
}

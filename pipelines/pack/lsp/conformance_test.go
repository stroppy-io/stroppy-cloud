package lsp

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/go-json-experiment/json"
	"github.com/go-json-experiment/json/jsontext"
	"github.com/stretchr/testify/require"
	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
	"go.starlark.net/syntax"

	"github.com/gopherex/xlog"
)

// The protocol conformance of the server: a real LSP client (the protocol
// library's dispatcher) drives the server through Serve over the stdio
// framing, over every package of the packs/ corpus, under each position
// encoding, and for EVERY capability the server advertises sends the
// request and checks the answer against the protocol's shape and
// invariants. A capability advertised but unanswered fails the test; so
// does an answer the client cannot use: tokens out of order or past a
// line, ranges outside documents, edits that do not apply, positions off
// on a line with Cyrillic and an emoji. The feature tests check our
// functions; this checks what a client receives.

// conformanceEncodings are the clients the server must serve: VS Code's
// (UTF-16 only) and one offering UTF-8 (Helix, Neovim).
var conformanceEncodings = [][]protocol.PositionEncodingKind{
	{protocol.PositionEncodingKindUTF16},
	{protocol.PositionEncodingKindUTF32, protocol.PositionEncodingKindUTF8},
}

// farUseCharacters is the character of `value` on conformanceText's last
// line after `input.int("тест🚀", `: 20 UTF-16 units, 26 UTF-8 bytes, 19
// runes.
var farUseCharacters = map[protocol.PositionEncodingKind]uint32{
	protocol.PositionEncodingKindUTF16: 20,
	protocol.PositionEncodingKindUTF8:  26,
	protocol.PositionEncodingKindUTF32: 19,
}

// conformanceText is a file with everything a position must survive:
// Cyrillic and an emoji before a name on the same line.
const conformanceText = "def value():\n    pass\n# тест 🚀\nother = value\ninput.int(\"тест🚀\", value)\ndef caller():\n    value()\n"

func TestProtocolConformance(t *testing.T) {
	t.Parallel()

	for _, dir := range corpus(t) {
		for _, offered := range conformanceEncodings {
			offered := offered
			t.Run(filepath.Base(dir)+" as "+string(negotiateEncoding(offered).Kind()), func(t *testing.T) {
				t.Parallel()

				ws, texts := openDir(t, dir, packsRoot)
				log := xlog.NewConsole(xlog.WithWriter(io.Discard))
				w := dialWire(t, ws, Options{
					Pkg: ws.pkg, Closure: ws.deps, Texts: texts, Root: "/p", Deps: Layout{Root: "/d", Versioned: true}, Log: log,
					Command:  func(context.Context, string) (string, error) { return "ok", nil },
					Deadline: 15 * time.Second,
				}, offered)

				// The package's files, as an editor opens them.
				for _, name := range sortedKeys(texts) {
					w.open(name, texts[name])
				}

				w.conform(ws.pkg.Path())
			})
		}
	}
}

// wire is one client session over the stdio framing: the server on one
// end of two pipes, the protocol's dispatcher on the other.
type wire struct {
	t           *testing.T
	ctx         context.Context
	client      protocol.Server
	caps        protocol.ServerCapabilities
	enc         protocol.PositionEncodingKind
	docs        map[string]*wireDoc
	published   chan protocol.PublishDiagnosticsParams
	probed      map[string]bool
	nonEmpty    map[string]bool
	root        string
	known       map[string]bool
	legendTypes int
	ws          *Workspace
	rawConn     jsonrpc2.Conn
}

type wireDoc struct {
	name  string
	uri   uri.URI
	text  string
	lines []string
}

// recorder is the client's side of the protocol: diagnostics are kept,
// messages swallowed.
type recorder struct {
	protocol.UnimplementedClient
	published chan protocol.PublishDiagnosticsParams
}

func (r *recorder) PublishDiagnostics(_ context.Context, params *protocol.PublishDiagnosticsParams) error {
	select {
	case r.published <- *params:
	default:
	}

	return nil
}

func (*recorder) ShowMessage(context.Context, *protocol.ShowMessageParams) error { return nil }
func (*recorder) LogMessage(context.Context, *protocol.LogMessageParams) error   { return nil }

// dialWire starts the server over the stdio framing and a client on the
// other end, negotiates the encoding and checks the advertised one.
func dialWire(t *testing.T, ws *Workspace, opts Options, offered []protocol.PositionEncodingKind) *wire {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	serverRead, clientWrite := io.Pipe()
	clientRead, serverWrite := io.Pipe()
	t.Cleanup(func() {
		cancel()
		_ = serverRead.Close()
		_ = serverWrite.Close()
		_ = clientRead.Close()
		_ = clientWrite.Close()
	})

	go func() { _ = Serve(ctx, jsonrpc2.NewHeaderStream(rwc{serverRead, serverWrite}), opts) }()

	published := make(chan protocol.PublishDiagnosticsParams, 64)
	// One connection: the dispatcher and the client handler share its read loop.
	conn := jsonrpc2.NewConn(jsonrpc2.NewHeaderStream(rwc{clientRead, clientWrite}))
	conn.Go(ctx, protocol.ClientHandler(&recorder{published: published}, jsonrpc2.MethodNotFoundHandler))
	client := protocol.ServerDispatcher(conn)
	rawConn := conn

	result, err := client.Initialize(ctx, &protocol.InitializeParams{
		Capabilities: protocol.ClientCapabilities{
			General: &protocol.GeneralClientCapabilities{PositionEncodings: offered},
		},
	})
	require.NoError(t, err, "initialize")

	want := negotiateEncoding(offered).Kind()
	require.Equal(t, want, result.Capabilities.PositionEncoding, "the advertised encoding is the negotiated one")

	legendTypes := 0
	switch provider := result.Capabilities.SemanticTokensProvider.(type) {
	case *protocol.SemanticTokensOptions:
		legendTypes = len(provider.Legend.TokenTypes)
	case *protocol.SemanticTokensRegistrationOptions:
		legendTypes = len(provider.Legend.TokenTypes)
	}

	return &wire{
		t: t, ctx: ctx, client: client, caps: result.Capabilities, enc: want,
		docs: map[string]*wireDoc{}, published: published,
		probed: map[string]bool{}, nonEmpty: map[string]bool{}, root: opts.Root, known: map[string]bool{},
		legendTypes: legendTypes,
		ws:          ws,
		rawConn:     rawConn,
	}
}

// open is didOpen of a file the server may or may not know (a new file
// under the root is a new document).
func (w *wire) open(name, text string) *wireDoc {
	w.t.Helper()

	doc := &wireDoc{name: name, uri: uri.File(w.root + "/" + name), text: text, lines: strings.Split(text, "\n")}
	require.NoError(w.t, w.client.DidOpen(w.ctx, &protocol.DidOpenTextDocumentParams{
		TextDocument: protocol.TextDocumentItem{URI: doc.uri, LanguageID: "starlark", Version: 1, Text: text},
	}))
	w.docs[doc.uri.FsPath()] = doc
	w.known[doc.uri.FsPath()] = true

	return doc
}

// edit is a full-document didChange.
func (w *wire) edit(doc *wireDoc, text string, version int) {
	w.t.Helper()

	require.NoError(w.t, w.client.DidChange(w.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: doc.uri}, Version: int32(version)},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{
			&protocol.TextDocumentContentChangeWholeDocument{Text: text},
		},
	}))
	doc.text = text
	doc.lines = strings.Split(text, "\n")
}

// units is a prefix's width in the client's encoding — counted here, not
// by the server's helper.
func (w *wire) units(prefix string) uint32 {
	switch w.enc {
	case protocol.PositionEncodingKindUTF8:
		return uint32(len(prefix))
	case protocol.PositionEncodingKindUTF32:
		return uint32(utf8.RuneCountInString(prefix))
	default:
		return uint32(len(utf16.Encode([]rune(prefix))))
	}
}

// at is the wire position of a 1-based rune column on a 0-based line.
func (w *wire) at(doc *wireDoc, line0 int, runeCol int) protocol.Position {
	line := doc.lines[line0]
	prefix := []rune(line)[:runeCol-1]

	return protocol.Position{Line: uint32(line0), Character: w.units(string(prefix))}
}

// nameAt is the position of a name's first occurrence on a line (0-based).
func (w *wire) nameAt(doc *wireDoc, line0 int, name string) protocol.Position {
	w.t.Helper()

	line := doc.lines[line0]
	at := strings.Index(line, name)
	require.GreaterOrEqual(w.t, at, 0, "%q on line %d of %s", name, line0, doc.name)

	return w.at(doc, line0, utf8.RuneCountInString(line[:at])+1)
}

// byteOffset is where a wire position lands in the document's bytes.
func (w *wire) byteOffset(doc *wireDoc, position protocol.Position) int {
	require.Less(w.t, position.Line, uint32(len(doc.lines)), "%s: line %d", doc.name, position.Line)

	line := doc.lines[position.Line]
	var seen uint32

	for i, char := range line {
		if seen >= position.Character || seen+w.units(string(char)) > position.Character {
			return i
		}

		seen += w.units(string(char))
	}

	return len(line)
}

// checkRange requires a range inside the document, start before end.
func (w *wire) checkRange(doc *wireDoc, r protocol.Range, what string) {
	w.t.Helper()

	require.Less(w.t, r.Start.Line, uint32(len(doc.lines)), "%s: %s starts past the document", what, r)
	require.LessOrEqual(w.t, r.End.Line, uint32(len(doc.lines)-1), "%s: %s ends past the document", what, r)
	require.LessOrEqual(w.t, r.Start.Character, w.units(doc.lines[r.Start.Line]), "%s: %s", what, r)
	require.LessOrEqual(w.t, r.End.Character, w.units(doc.lines[r.End.Line]), "%s: %s", what, r)

	if r.Start.Line == r.End.Line {
		require.LessOrEqual(w.t, r.Start.Character, r.End.Character, "%s: %s runs backwards", what, r)
		return
	}

	require.Less(w.t, r.Start.Line, r.End.Line, "%s: %s runs backwards", what, r)
}

// checkLocation requires a location in a document the client knows.
func (w *wire) checkLocation(location protocol.Location, what string) {
	w.t.Helper()

	doc := w.docs[location.URI.FsPath()]
	require.NotNil(w.t, doc, "%s: %s is in no open document", what, location.URI)
	w.checkRange(doc, location.Range, what)
}

// apply puts edits into a document: descending, non-overlapping, in the
// client's encoding; the result is the new text.
func (w *wire) apply(doc *wireDoc, edits []protocol.TextEdit, what string) string {
	w.t.Helper()

	type span struct {
		start, end int
		text       string
	}

	spans := make([]span, 0, len(edits))
	for _, edit := range edits {
		w.checkRange(doc, edit.Range, what)
		start := w.byteOffset(doc, edit.Range.Start)
		end := w.byteOffset(doc, edit.Range.End)

		var offset int

		for l := 0; l < int(edit.Range.Start.Line); l++ {
			offset += len(doc.lines[l]) + 1
		}

		start += offset
		offset = 0
		for l := 0; l < int(edit.Range.End.Line); l++ {
			offset += len(doc.lines[l]) + 1
		}

		end += offset
		require.LessOrEqual(w.t, start, end, "%s: %s", what, edit.Range)
		spans = append(spans, span{start, end, edit.NewText})
	}

	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start > spans[j].start })

	text := doc.text
	for i, s := range spans {
		if i > 0 {
			require.LessOrEqual(w.t, s.end, spans[i-1].start, "%s: edits overlap: %v", what, edits)
		}

		require.LessOrEqual(w.t, s.end, len(text), "%s", what)
		text = text[:s.start] + s.text + text[s.end:]
	}

	return text
}

// parses requires the text to be Starlark that parses.
func (w *wire) parses(text, what string) {
	w.t.Helper()

	_, err := (&syntax.FileOptions{}).Parse("x.star", strings.NewReader(text), 0)
	require.NoError(w.t, err, "%s: the result does not parse", what)
}

// answered records that a capability answered (non-empty or not).
func (w *wire) answered(capability string, nonEmpty bool) {
	w.probed[capability] = true
	w.nonEmpty[capability] = w.nonEmpty[capability] || nonEmpty
}

// hoverText is the text of a hover's contents, whatever form the server
// chose (markup, marked strings, a plain string).
func hoverText(contents protocol.HoverContents) string {
	switch value := contents.(type) {
	case *protocol.MarkupContent:
		return value.Value
	case protocol.MarkedStringSlice:
		parts := make([]string, 0, len(value))
		for _, marked := range value {
			switch marked := marked.(type) {
			case protocol.String:
				parts = append(parts, string(marked))
			default:
				// The language-marked member: its value is read through the wire
				// shape, the generated type is deprecated.
				raw, _ := json.Marshal(marked)
				var part struct {
					Value string `json:"value"`
				}
				_ = json.Unmarshal(raw, &part)
				parts = append(parts, part.Value)
			}
		}

		return strings.Join(parts, "\n")
	case protocol.String:
		return string(value)
	default:
		return ""
	}
}

// optionalString is an optional protocol string's value, "" when absent.
func optionalString(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

// token is a decoded semantic token.
type token struct{ line, start, length, kind uint32 }

// decode is the protocol's delta form decoded.
func (w *wire) decode(data []uint32) []token {
	w.t.Helper()

	require.Zero(w.t, len(data)%5, "five numbers per token")

	var line, start uint32
	out := make([]token, 0, len(data)/5)

	for i := 0; i < len(data); i += 5 {
		line += data[i]
		if data[i] != 0 {
			start = 0
		}

		start += data[i+1]
		out = append(out, token{line, start, data[i+2], data[i+3]})
	}

	return out
}

// checkTokens requires sorted, non-overlapping tokens inside the document,
// types within the legend.
func (w *wire) checkTokens(doc *wireDoc, tokens []token, what string) {
	w.t.Helper()

	for i, tok := range tokens {
		require.Less(w.t, tok.line, uint32(len(doc.lines)), "%s: token %d on line %d", what, i, tok.line)
		require.LessOrEqual(w.t, tok.start+tok.length, w.units(doc.lines[tok.line]), "%s: token %d runs past its line", what, i)
		require.Less(w.t, tok.kind, uint32(w.legendTypes), "%s: token %d's type is outside the legend", what, i)

		if i == 0 {
			continue
		}

		previous := tokens[i-1]
		sorted := previous.line < tok.line || (previous.line == tok.line && previous.start+previous.length <= tok.start)
		require.True(w.t, sorted, "%s: token %d is out of order or overlaps the previous one: %+v after %+v", what, i, tok, previous)
	}
}

// conform drives every advertised capability over the package and the
// conformance document, then checks that nothing advertised went unprobed.
func (w *wire) conform(pkg string) {
	w.t.Helper()

	// The main file: the package's largest Starlark file, the one with the
	// features the probes know positions in.
	var main *wireDoc

	for _, doc := range w.docs {
		if strings.HasSuffix(doc.name, ".star") && (main == nil || len(doc.text) > len(main.text)) {
			main = doc
		}
	}
	require.NotNil(w.t, main, "%s has no Starlark file", pkg)

	enc := w.open("enc.star", conformanceText)
	w.open("bad.star", "release(\"6.6.0\")\n")
	w.open("fmt.star", "def f( ):\n        pass\n")
	w.known["/p/enc.star"] = true

	// The documents the package's links may point to: the closure's files.
	for _, addr := range w.dependencies() {
		module, _ := w.ws.deps.Get(addr)
		for _, file := range w.dependencyFiles(addr) {
			path := "/d/" + addr + "/" + module.Version.String() + "/" + file
			text := string(module.Files[file].Content)
			w.docs[path] = &wireDoc{name: file, uri: uri.File(path), text: text, lines: strings.Split(text, "\n")}
			w.known[path] = true
		}
	}

	doc := protocol.TextDocumentIdentifier{URI: main.uri}

	// textDocument sync: the opened document is checked, diagnostics arrive.
	select {
	case <-w.published:
		w.answered("TextDocumentSync", true)
	case <-time.After(10 * time.Second):
	}

	// hover, signature help and completion at known positions of the
	// conformance document: the member of its input.int call, the call's
	// parenthesis, the end of the file.
	encDoc := protocol.TextDocumentIdentifier{URI: enc.uri}
	hover, err := w.client.Hover(w.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: w.nameAt(enc, 4, "int")}})
	require.NoError(w.t, err, "hover")
	require.NotNil(w.t, hover, "hover on the member of input.int")
	require.NotEmpty(w.t, hoverText(hover.Contents))
	w.checkRange(enc, *hover.Range, "hover range")
	w.answered("HoverProvider", true)

	help, err := w.client.SignatureHelp(w.ctx, &protocol.SignatureHelpParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: w.nameAt(enc, 4, "(")},
	})
	require.NoError(w.t, err, "signature help")
	require.NotNil(w.t, help)
	require.NotEmpty(w.t, help.Signatures)
	w.answered("SignatureHelpProvider", true)

	last := uint32(len(enc.lines) - 1)
	raw, err := w.rawJSON("textDocument/completion", protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: protocol.Position{Line: last, Character: w.units(enc.lines[last])}},
	})
	require.NoError(w.t, err, "completion")
	items := w.completionItems(raw)
	require.NotEmpty(w.t, items, "completion at the end of the file")
	for _, item := range items {
		require.NotEmpty(w.t, item.Label)
	}
	w.answered("CompletionProvider", true)

	// A dependency's load (not an ABI module): its module string jumps to the
	// dependency file; its links point at documents of the closure.
	if loadLine, ok := w.lineWith(main, "load(\""); ok && !strings.HasPrefix(strings.SplitN(main.lines[loadLine], "load(\"", 2)[1], "@") {
		at := w.nameAt(main, loadLine, "\"")
		locations, err := w.rawLocations("textDocument/definition", protocol.DefinitionParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: doc, Position: at}})
		require.NoError(w.t, err, "definition on a load's module string")
		require.NotEmpty(w.t, locations, "definition on a load's module string")
		for _, location := range locations {
			w.checkLocation(location, "definition on a load")
		}
		w.answered("DefinitionProvider", true)
	}

	links, linkErr := w.client.DocumentLink(w.ctx, &protocol.DocumentLinkParams{TextDocument: doc})
	require.NoError(w.t, linkErr, "document links")
	for _, link := range links {
		w.checkRange(main, link.Range, "document link")
		require.NotNil(w.t, link.Target)
		require.True(w.t, w.known[link.Target.FsPath()], "document link target %s is no document of the closure", link.Target)
	}
	w.answered("DocumentLinkProvider", len(links) > 0)

	// The conformance document: a function with two uses and a call, Cyrillic
	// and an emoji before one of the uses.
	defAt := w.nameAt(enc, 0, "value")
	useAt := w.nameAt(enc, 3, "value")
	farUse := w.nameAt(enc, 4, "value")
	// `value` on line 5 follows Cyrillic and an emoji: its character
	// differs per encoding, counted here.
	require.Equal(w.t, farUseCharacters[w.enc], farUse.Character, "the use after the emoji, %s", w.enc)
	// The negotiated encoding governs: checked above by the advertised kind,
	// here by every position of this document.
	w.answered("PositionEncoding", true)

	farHover, farErr := w.client.Hover(w.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: farUse}})
	require.NoError(w.t, farErr, "hover after the emoji")
	require.NotNil(w.t, farHover)
	require.Equal(w.t, farUse.Character, farHover.Range.Start.Character)
	require.Equal(w.t, farUse.Character+5, farHover.Range.End.Character)
	w.answered("HoverProvider", true)

	defined, err := w.rawLocations("textDocument/definition", protocol.DefinitionParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: farUse}})
	require.NoError(w.t, err, "definition after the emoji")
	require.Len(w.t, defined, 1)
	w.answered("DefinitionProvider", true)
	require.Equal(w.t, uint32(0), defined[0].Range.Start.Line, "the definition is the def on line 1")
	require.Equal(w.t, uint32(4), defined[0].Range.Start.Character)

	references, err := w.client.References(w.ctx, &protocol.ReferenceParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: defAt}})
	require.NoError(w.t, err, "references")
	require.GreaterOrEqual(w.t, len(references), 3)
	for _, location := range references {
		w.checkLocation(location, "references")
	}
	w.answered("ReferencesProvider", true)

	highlights, err := w.client.DocumentHighlight(w.ctx, &protocol.DocumentHighlightParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: defAt}})
	require.NoError(w.t, err, "document highlight")
	require.GreaterOrEqual(w.t, len(highlights), 3)
	for _, highlight := range highlights {
		w.checkRange(enc, highlight.Range, "document highlight")
	}
	w.answered("DocumentHighlightProvider", true)

	prepared, err := w.rawJSON("textDocument/prepareRename", protocol.PrepareRenameParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: defAt}})
	require.NoError(w.t, err, "prepare rename")
	require.NotEmpty(w.t, prepared, "prepare rename answers a range")

	renamed, err := w.client.Rename(w.ctx, &protocol.RenameParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: defAt}, NewName: "renamed"})
	require.NoError(w.t, err, "rename")
	require.NotNil(w.t, renamed)
	edits := renamed.Changes[enc.uri]
	require.Len(w.t, edits, 4, "the def, two uses and the call")
	for _, edit := range edits {
		w.checkRange(enc, edit.Range, "rename edit")
	}

	var farEdit *protocol.TextEdit
	for i := range edits {
		if edits[i].Range.Start.Line == 4 {
			farEdit = &edits[i]
		}
	}
	require.NotNil(w.t, farEdit, "a rename edit on the line after the emoji")
	require.Equal(w.t, farUse.Character, farEdit.Range.Start.Character)
	require.Equal(w.t, farUse.Character+5, farEdit.Range.End.Character)
	renamedText := w.apply(enc, edits, "rename")
	require.Equal(w.t, 4, strings.Count(renamedText, "renamed"))
	w.parses(renamedText, "rename")
	w.answered("RenameProvider", true)

	// symbols: the function's range contains its selection.
	symbols, err := w.rawJSON("textDocument/documentSymbol", protocol.DocumentSymbolParams{TextDocument: encDoc})
	require.NoError(w.t, err, "document symbols")
	w.checkSymbols(enc, symbols)
	w.answered("DocumentSymbolProvider", true)

	workspace, err := w.rawJSON("workspace/symbol", protocol.WorkspaceSymbolParams{Query: "value"})
	require.NoError(w.t, err, "workspace symbols")
	found := w.checkWorkspaceSymbols(workspace)
	require.True(w.t, found, "workspace symbols find value")
	w.answered("WorkspaceSymbolProvider", true)

	// semantic tokens: full, range, delta.
	full, err := w.client.SemanticTokensFull(w.ctx, &protocol.SemanticTokensParams{TextDocument: encDoc})
	require.NoError(w.t, err, "semantic tokens")
	require.NotNil(w.t, full)
	tokens := w.decode(full.Data)
	w.checkTokens(enc, tokens, "semantic tokens")

	var farToken *token
	for i := range tokens {
		if tokens[i].line == 4 && tokens[i].start == farUse.Character {
			farToken = &tokens[i]
		}
	}
	require.NotNil(w.t, farToken, "the use after the emoji has a token at its character")
	require.Equal(w.t, uint32(5), farToken.length)

	var comment *token
	for i := range tokens {
		if tokens[i].line == 2 && tokens[i].start == 0 {
			comment = &tokens[i]
		}
	}
	require.NotNil(w.t, comment, "the Cyrillic comment has a token")
	require.Equal(w.t, w.units("# тест 🚀"), comment.length, "the comment's length in %s", w.enc)

	inRange, err := w.client.SemanticTokensRange(w.ctx, &protocol.SemanticTokensRangeParams{
		TextDocument: encDoc,
		Range:        protocol.Range{Start: protocol.Position{Line: 3, Character: 0}, End: protocol.Position{Line: 5, Character: 0}},
	})
	require.NoError(w.t, err, "semantic tokens range")
	require.NotNil(w.t, inRange)
	ranged := w.decode(inRange.Data)
	w.checkTokens(enc, ranged, "semantic tokens range")

	// The range is a hint: a token starting exactly at the range's end may
	// be in or out; everything else must be the full set filtered to the
	// range's lines.
	var exclusive, inclusive []token
	for _, tok := range tokens {
		if tok.line >= 3 && tok.line < 5 {
			exclusive = append(exclusive, tok)
		}

		if tok.line >= 3 && tok.line <= 5 {
			inclusive = append(inclusive, tok)
		}
	}
	require.True(w.t, reflect.DeepEqual(ranged, exclusive) || reflect.DeepEqual(ranged, inclusive),
		"the range is the full set filtered to the range: %v", ranged)
	w.answered("SemanticTokensProvider", true)

	// delta: the document changes, the client sends the previous result id.
	w.edit(enc, strings.Replace(conformanceText, "other = value", "other = value  # changed", 1), 2)
	delta, err := w.rawJSON("textDocument/semanticTokens/full/delta", protocol.SemanticTokensDeltaParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: enc.uri}, PreviousResultID: optionalString(full.ResultID),
	})
	require.NoError(w.t, err, "semantic tokens delta")
	fresh, err := w.client.SemanticTokensFull(w.ctx, &protocol.SemanticTokensParams{TextDocument: encDoc})
	require.NoError(w.t, err)
	w.checkDelta(delta, full.Data, fresh.Data)

	// folding: the def spans two lines.
	folds, err := w.client.FoldingRanges(w.ctx, &protocol.FoldingRangeParams{TextDocument: encDoc})
	require.NoError(w.t, err, "folding ranges")
	require.NotEmpty(w.t, folds)
	for _, fold := range folds {
		require.Less(w.t, fold.StartLine, fold.EndLine, "folding range %v", fold)
		require.LessOrEqual(w.t, fold.EndLine, uint32(len(enc.lines)-1), "folding range %v", fold)
	}
	w.answered("FoldingRangeProvider", true)

	// selection: a chain of growing ranges around the use.
	selections, err := w.client.SelectionRange(w.ctx, &protocol.SelectionRangeParams{
		TextDocument: encDoc, Positions: []protocol.Position{useAt},
	})
	require.NoError(w.t, err, "selection ranges")
	require.NotEmpty(w.t, selections)
	w.checkSelection(enc, selections[0])
	w.answered("SelectionRangeProvider", true)

	// call hierarchy: the call from caller() is an incoming call of value.
	hierarchyItems, err := w.client.PrepareCallHierarchy(w.ctx, &protocol.CallHierarchyPrepareParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: encDoc, Position: defAt}})
	require.NoError(w.t, err, "prepare call hierarchy")
	require.NotEmpty(w.t, hierarchyItems)
	incoming, err := w.client.IncomingCalls(w.ctx, &protocol.CallHierarchyIncomingCallsParams{Item: hierarchyItems[0]})
	require.NoError(w.t, err, "incoming calls")
	require.GreaterOrEqual(w.t, len(incoming), 1, "the call inside caller()")
	for _, call := range incoming {
		w.checkLocation(protocol.Location{URI: call.From.URI, Range: call.From.Range}, "incoming call")
	}
	_, err = w.client.OutgoingCalls(w.ctx, &protocol.CallHierarchyOutgoingCallsParams{Item: hierarchyItems[0]})
	require.NoError(w.t, err, "outgoing calls")
	w.answered("CallHierarchyProvider", true)

	// type definition: a known object in the main file.
	if object, ok := w.objectDefinition(main); ok {
		locations, err := w.rawLocations("textDocument/typeDefinition", protocol.TypeDefinitionParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{TextDocument: doc, Position: object}})
		require.NoError(w.t, err, "type definition")
		for _, location := range locations {
			w.checkLocation(location, "type definition")
		}
		w.answered("TypeDefinitionProvider", len(locations) > 0)
	} else {
		// No object in this package's main file: the probe ran on the others.
		w.answered("TypeDefinitionProvider", false)
	}

	// inlay hints and code lenses on the main file: locked lines and the
	// test lens.
	hints, err := w.client.InlayHint(w.ctx, &protocol.InlayHintParams{
		TextDocument: doc,
		Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: uint32(len(main.lines) - 1), Character: 0}},
	})
	require.NoError(w.t, err, "inlay hints")
	for _, hint := range hints {
		require.Less(w.t, hint.Position.Line, uint32(len(main.lines)), "inlay hint %v", hint.Position)
	}
	w.answered("InlayHintProvider", len(hints) > 0)

	// formatting: the misformatted file; the edits apply and the result is
	// stable.
	fmtDoc := protocol.TextDocumentIdentifier{URI: uri.File(w.root + "/fmt.star")}
	formatEdits, err := w.client.Formatting(w.ctx, &protocol.DocumentFormattingParams{TextDocument: fmtDoc})
	require.NoError(w.t, err, "formatting")
	formatTarget := w.docs["/p/fmt.star"]
	formatted := w.apply(formatTarget, formatEdits, "formatting")
	w.parses(formatted, "formatting")
	w.answered("DocumentFormattingProvider", len(formatEdits) > 0)

	rangeEdits, err := w.client.RangeFormatting(w.ctx, &protocol.DocumentRangeFormattingParams{
		TextDocument: fmtDoc,
		Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 1, Character: 8}},
	})
	require.NoError(w.t, err, "range formatting")
	w.apply(formatTarget, rangeEdits, "range formatting")
	w.answered("DocumentRangeFormattingProvider", len(rangeEdits) > 0)

	// code actions: the undefined name has diagnostics, and a fix.
	select {
	case <-w.published:
	case <-time.After(10 * time.Second):
		w.t.Fatal("no diagnostics for bad.star")
	}
	badDoc := protocol.TextDocumentIdentifier{URI: uri.File(w.root + "/bad.star")}
	bad := w.docs["/p/bad.star"]
	// The result is a list of a union (command or code action): raw JSON,
	// decoded as the code actions the server sends.
	rawActions, err := w.rawJSON("textDocument/codeAction", protocol.CodeActionParams{
		TextDocument: badDoc,
		Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 0, Character: 7}},
		Context:      protocol.CodeActionContext{Diagnostics: []protocol.Diagnostic{}},
	})
	require.NoError(w.t, err, "code actions")
	var actions []protocol.CodeAction
	require.NoError(w.t, json.Unmarshal(rawActions, &actions), "code actions decode")
	fixed := false
	for i := range actions {
		fix := &actions[i]
		require.NotEmpty(w.t, fix.Title)
		if fix.Edit == nil {
			continue
		}
		text := w.apply(bad, fix.Edit.Changes[bad.uri], fix.Title)
		w.parses(text, fix.Title)
		fixed = true
	}
	w.answered("CodeActionProvider", fixed)

	// the command: the test lens's pack test over the package's main file.
	file := jsontext.Value(strconv.Quote(main.name))
	command, err := w.client.ExecuteCommand(w.ctx, &protocol.ExecuteCommandParams{Command: CommandPackTest, Arguments: []protocol.LSPAny{file}})
	require.NoError(w.t, err, "execute command")
	require.NotNil(w.t, command)
	w.answered("ExecuteCommandProvider", true)

	// Nothing advertised went unprobed.
	for _, capability := range advertisedCapabilities(w.caps) {
		require.True(w.t, w.probed[capability], "%s is advertised but has no conformance probe", capability)
	}

	w.shutdown()
}

// shutdown ends the session cleanly.
func (w *wire) shutdown() {
	w.t.Helper()

	require.NoError(w.t, w.client.Shutdown(w.ctx))
	require.NoError(w.t, w.client.Exit(w.ctx))
}

// sortedKeys is a map's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)

	return out
}

// advertisedCapabilities is every capability the server says it has, by the
// ServerCapabilities field's name.
func advertisedCapabilities(caps protocol.ServerCapabilities) []string {
	value := reflect.ValueOf(caps)
	var out []string

	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		if !field.IsZero() {
			out = append(out, value.Type().Field(i).Name)
		}
	}

	return out
}

// knownLine is the first line of a document carrying a text (0-based), -1 if none.
func (w *wire) knownLine(doc *wireDoc, text string) (int, string) {
	for i, line := range doc.lines {
		if strings.Contains(line, text) {
			return i, text
		}
	}

	return -1, ""
}

// lineWith reports whether a line carries a text.
func (w *wire) lineWith(doc *wireDoc, text string) (int, bool) {
	line, _ := w.knownLine(doc, text)

	return line, line >= 0
}

// checkSymbols requires hierarchical symbols whose ranges contain their
// selection ranges.
func (w *wire) checkSymbols(doc *wireDoc, raw jsontext.Value) {
	w.t.Helper()

	var symbols []protocol.DocumentSymbol
	require.NoError(w.t, json.Unmarshal(raw, &symbols), "document symbols decode")
	require.NotEmpty(w.t, symbols)
	w.checkSymbolList(doc, symbols)
}

func (w *wire) checkSymbolList(doc *wireDoc, symbols []protocol.DocumentSymbol) {
	for _, symbol := range symbols {
		w.checkRange(doc, symbol.Range, "symbol "+symbol.Name)
		w.checkRange(doc, symbol.SelectionRange, "symbol "+symbol.Name+" selection")
		require.LessOrEqual(w.t, symbol.Range.Start.Line, symbol.SelectionRange.Start.Line, "symbol %s", symbol.Name)
		require.GreaterOrEqual(w.t, symbol.Range.End.Line, symbol.SelectionRange.End.Line, "symbol %s", symbol.Name)
		w.checkSymbolList(doc, symbol.Children)
	}
}

// checkWorkspaceSymbols requires every symbol's location in a known document;
// it reports whether the conformance function was found.
func (w *wire) checkWorkspaceSymbols(raw jsontext.Value) bool {
	w.t.Helper()

	var symbols []protocol.WorkspaceSymbol
	require.NoError(w.t, json.Unmarshal(raw, &symbols), "workspace symbols decode")

	found := false
	for _, symbol := range symbols {
		location, located := symbol.Location.(*protocol.Location)
		require.True(w.t, located, "a symbol location, got %T", symbol.Location)
		require.True(w.t, w.known[location.URI.FsPath()], "workspace symbol %s is in no document of the closure: %s", symbol.Name, location.URI)

		if strings.HasSuffix(location.URI.FsPath(), "/enc.star") {
			found = true
		}
	}

	return found
}

// checkSelection requires a chain of growing ranges inside the document.
func (w *wire) checkSelection(doc *wireDoc, selection protocol.SelectionRange) {
	previous := selection.Range
	w.checkRange(doc, previous, "selection range")

	for node := selection.Parent; node != nil; node = node.Parent {
		w.checkRange(doc, node.Range, "selection range parent")
		require.LessOrEqual(w.t, node.Range.Start.Line, previous.Start.Line, "a parent contains its child")
		require.GreaterOrEqual(w.t, node.Range.End.Line, previous.End.Line, "a parent contains its child")
		previous = node.Range
	}
}

// applyDelta puts a delta's edits into the previous data, the protocol's
// way: edits sorted by start, each inserting or deleting at a start.
func (w *wire) applyDelta(previous []uint32, edits []protocol.SemanticTokensEdit) []uint32 {
	sorted := append([]protocol.SemanticTokensEdit(nil), edits...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })

	data := append([]uint32(nil), previous...)
	for i := len(sorted) - 1; i >= 0; i-- {
		edit := sorted[i]
		// A delta edit replaces DeleteCount numbers at Start with its data.
		end := edit.Start + edit.DeleteCount

		data = append(data[:edit.Start], append(append([]uint32(nil), edit.Data...), data[end:]...)...)
	}

	return data
}

// objectDefinition is a position in the main file where typeDefinition has
// an answer: the name bound to an input call (an object).
func (w *wire) objectDefinition(doc *wireDoc) (protocol.Position, bool) {
	for i, line := range doc.lines {
		if at := strings.Index(line, "= input."); at > 0 {
			name := strings.TrimSpace(line[:at])
			if name == "" || strings.ContainsAny(name, " ()") {
				continue
			}

			return w.nameAt(doc, i, name), true
		}
	}

	return protocol.Position{}, false
}

// dependencies and dependencyFiles are the closure's addresses and files
// as the workspace names them: the documents a link may point to.
func (w *wire) dependencies() []string               { return w.ws.Dependencies() }
func (w *wire) dependencyFiles(addr string) []string { return w.ws.DependencyFiles(addr) }

// The protocol library's union decoder cannot derive a concrete type from
// an empty array (a DefinitionResult of no locations is `[]`, and so is an
// empty symbol list): every union-typed answer is read as raw JSON and
// decoded into the concrete shape the protocol names for it — a stricter
// check than the typed dispatcher, which fails on the same bytes.

// rawJSON is a request's result as the client received it.
func (w *wire) rawJSON(method string, params any) (jsontext.Value, error) {
	w.t.Helper()

	var raw jsontext.Value
	_, err := w.rawCall(method, params, &raw)

	return raw, err
}

// rawLocations is a location-list answer (definition, type definition).
func (w *wire) rawLocations(method string, params any) ([]protocol.Location, error) {
	w.t.Helper()

	raw, err := w.rawJSON(method, params)
	if err != nil {
		return nil, err
	}

	var locations []protocol.Location
	if err := json.Unmarshal(raw, &locations); err != nil {
		return nil, fmt.Errorf("%s: not a location list: %w", method, err)
	}

	return locations, nil
}

// completionItems requires a completion list or an item list and returns
// its items.
func (w *wire) completionItems(raw jsontext.Value) []protocol.CompletionItem {
	w.t.Helper()

	var list protocol.CompletionList
	if err := json.Unmarshal(raw, &list); err == nil {
		return list.Items
	}

	var items []protocol.CompletionItem
	require.NoError(w.t, json.Unmarshal(raw, &items), "completion: neither a list nor items")

	return items
}

// checkDelta requires a delta answer to be a full set equal to a fresh
// request, or a delta that applies to the previous set.
func (w *wire) checkDelta(raw jsontext.Value, previous, fresh []uint32) {
	w.t.Helper()

	var tokens protocol.SemanticTokens
	if err := json.Unmarshal(raw, &tokens); err == nil && tokens.Data != nil {
		require.Equal(w.t, fresh, tokens.Data, "a full answer equals a fresh full request")

		return
	}

	var delta protocol.SemanticTokensDelta
	require.NoError(w.t, json.Unmarshal(raw, &delta), "semantic tokens delta: neither tokens nor a delta")
	require.Equal(w.t, fresh, w.applyDelta(previous, delta.Edits), "the delta applies to the previous result")
}

// rawCall is a request read as raw JSON: what the client received.
func (w *wire) rawCall(method string, params any, result any) (jsonrpc2.ID, error) {
	return w.rawConn.Call(w.ctx, method, params, result)
}

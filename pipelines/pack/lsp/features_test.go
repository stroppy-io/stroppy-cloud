package lsp

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// One test per server feature, over the packs/ corpus: the session is driven
// as a client drives it, through the protocol types.

// stdDocument is std's stroppy.star in the dependency layout, at the
// release of the packs tree the corpus resolves.
func stdDocument(tb testing.TB) string {
	tb.Helper()

	raw, err := os.ReadFile(filepath.Join(packsRoot, "stroppy/std@v0/pack.star"))
	require.NoError(tb, err)
	found := regexp.MustCompile(`(?m)^\s+version = "([^"]+)",`).FindSubmatch(raw)
	require.NotNil(tb, found)

	return "/d/stroppy/std@v0/" + string(found[1]) + "/stroppy.star"
}

// sessionOf is a session over a corpus package.
func sessionOf(tb testing.TB, pkg string) (*Session, *Workspace) {
	tb.Helper()

	ws, _ := fixture(tb, pkg)

	return &Session{ws: ws, Root: "/p", Deps: Layout{Root: "/d", Versioned: true, Stubs: "/abi"}}, ws
}

// A dependency's file is a document under its module's directory of the
// layout, both ways: a definition there opens it, and a request from it
// is answered for that file.
func TestDependencyDocuments(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "stroppy/postgres-tpcc")
	file := "stroppy/std@v0/stroppy.star"
	document := uri.File(stdDocument(t))

	require.Equal(t, document, s.docURI(file))
	require.Equal(t, file, s.path(document))
	require.Equal(t, "tpcc.star", s.path(uri.File("/p/tpcc.star")))
	require.Equal(t, uri.File("/p/tpcc.star"), s.docURI("tpcc.star"))

	texts := map[string]string{"tpcc.star": ws.Text("tpcc.star")}
	field := find(t, texts, "tpcc.star", "release", 11)
	result, err := s.Definition(context.Background(), &protocol.DefinitionParams{
		TextDocumentPositionParams: at("tpcc.star", field.Line, field.Col),
	})
	require.NoError(t, err)

	locations, isSlice := result.(protocol.LocationSlice)
	require.True(t, isSlice)
	require.Len(t, locations, 1)
	require.Equal(t, document, locations[0].URI)
	definitionLine := uint32(sourceLine(t, ws.depText(file), "def release(") - 1)
	require.Equal(t, definitionLine, locations[0].Range.Start.Line)

	bindingLine := sourceLine(t, ws.depText(file), "release = release,")
	inside, err := s.Definition(context.Background(), &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: document},
			Position:     protocol.Position{Line: uint32(bindingLine - 1), Character: uint32(strings.LastIndex(nthLine(ws.depText(file), bindingLine), "release"))},
		},
	})
	require.NoError(t, err)

	onward, isSlice := inside.(protocol.LocationSlice)
	require.True(t, isSlice)
	require.Len(t, onward, 1)
	require.Equal(t, document, onward[0].URI)
	require.Equal(t, definitionLine, onward[0].Range.Start.Line)
}

func at(file string, line, col int32) protocol.TextDocumentPositionParams {
	return protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/" + file)},
		Position:     protocol.Position{Line: uint32(line - 1), Character: uint32(col - 1)},
	}
}

// tpcc.star loads stroppy: every load address is a link to the dependency's
// file, a relative load to the package's file.
func TestDocumentLinksOfLoads(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "stroppy/postgres-tpcc")

	links, err := s.DocumentLink(context.Background(), &protocol.DocumentLinkParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/tpcc.star")},
	})
	require.NoError(t, err)
	require.NotEmpty(t, links)

	var targets []string
	for _, link := range links {
		require.NotNil(t, link.Target)
		targets = append(targets, link.Target.FsPath())
	}

	require.Contains(t, targets, stdDocument(t))

	idx, _ := ws.Index("tpcc.star")
	loads := 0
	for _, stmt := range idx.File.Stmts {
		load, isLoad := stmt.(*syntax.LoadStmt)
		if !isLoad || strings.HasPrefix(moduleName(load), "@") {
			continue
		}

		target, _ := ws.target("tpcc.star", &Symbol{Type: moduleName(load)})
		if ws.Has(target) {
			loads++
		}
	}

	require.Len(t, links, loads, "every load with a file in the closure is a link")
}

// The occurrences of a name in its file: the definition is a write, the
// uses are reads.
func TestDocumentHighlightOfAName(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "stroppy/postgres-tpcc")

	idx, _ := ws.Index("tpcc.star")
	sym, found := idx.Lookup("warehouses")
	require.True(t, found)

	highlights, err := s.DocumentHighlight(context.Background(), &protocol.DocumentHighlightParams{
		TextDocumentPositionParams: at("tpcc.star", sym.Pos.Line, sym.Pos.Col+2),
	})
	require.NoError(t, err)
	require.NotEmpty(t, highlights)
	require.Equal(t, protocol.DocumentHighlightKindWrite, highlights[0].Kind)
	require.Equal(t, protocol.DocumentHighlightKindRead, highlights[1].Kind)
}

// Every multi-line statement folds; the block of loads at the top folds too.
func TestFoldingRanges(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "stroppy/postgres-tpcc")

	idx, _ := ws.Index("tpcc.star")
	def := idx.function("run")
	require.NotNil(t, def)
	start, end := def.Span()

	folds, err := s.FoldingRanges(context.Background(), &protocol.FoldingRangeParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/tpcc.star")},
	})
	require.NoError(t, err)

	var hasRun, hasLoads bool
	for _, fold := range folds {
		if fold.StartLine == uint32(start.Line-1) && fold.EndLine == uint32(end.Line-1) {
			hasRun = true
		}
		if fold.Kind == protocol.FoldingRangeKindImports {
			hasLoads = true
		}
	}
	require.True(t, hasRun, "run folds")
	require.True(t, hasLoads, "the loads fold")
}

// Extending a selection walks out of a name to its statement.
func TestSelectionRanges(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "stroppy/postgres-tpcc")

	idx, _ := ws.Index("tpcc.star")
	sym, found := idx.Lookup("warehouses")
	require.True(t, found)

	ranges, err := s.SelectionRange(context.Background(), &protocol.SelectionRangeParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/tpcc.star")},
		Positions:    []protocol.Position{{Line: uint32(sym.Pos.Line - 1), Character: uint32(sym.Pos.Col - 1)}},
	})
	require.NoError(t, err)
	require.Len(t, ranges, 1)
	require.NotNil(t, ranges[0].Parent, "a name sits in a statement")
	require.Equal(t, uint32(sym.Pos.Line-1), ranges[0].Range.Start.Line)
	require.Positive(t, ranges[0].Range.End.Character-ranges[0].Range.Start.Character)
	require.True(t, coversRange(ranges[0].Parent.Range, ranges[0].Range), "the parent covers the name")
}

// coversRange reports whether an outer range contains an inner one.
func coversRange(outer, inner protocol.Range) bool {
	return (outer.Start.Line < inner.Start.Line || (outer.Start.Line == inner.Start.Line && outer.Start.Character <= inner.Start.Character)) &&
		(outer.End.Line > inner.End.Line || (outer.End.Line == inner.End.Line && outer.End.Character >= inner.End.Character))
}

// The call hierarchy: stand calls create_users (outgoing), create_users is
// called by stand (incoming); a function nobody calls has no incoming calls.
func TestCallHierarchy(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "acme/s3-compat")

	idx, _ := ws.Index("s3compat.star")
	def := idx.function("stand")
	require.NotNil(t, def)

	items, err := s.PrepareCallHierarchy(context.Background(), &protocol.CallHierarchyPrepareParams{
		TextDocumentPositionParams: at("s3compat.star", def.Name.NamePos.Line, def.Name.NamePos.Col+1),
	})
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "stand", items[0].Name)

	outgoing, err := s.OutgoingCalls(context.Background(), &protocol.CallHierarchyOutgoingCallsParams{Item: items[0]})
	require.NoError(t, err)
	require.Len(t, outgoing, 1)
	require.Equal(t, "create_users", outgoing[0].To.Name)

	incoming, err := s.IncomingCalls(context.Background(), &protocol.CallHierarchyIncomingCallsParams{Item: outgoing[0].To})
	require.NoError(t, err)
	require.Len(t, incoming, 2, "stand in the package, test_users_command in its tests")

	var callers []string
	for _, call := range incoming {
		callers = append(callers, call.From.Name)
	}

	require.ElementsMatch(t, []string{"stand", "test_users_command"}, callers)

	createUsers := idx.function("create_users")
	items, err = s.PrepareCallHierarchy(context.Background(), &protocol.CallHierarchyPrepareParams{
		TextDocumentPositionParams: at("s3compat.star", createUsers.Name.NamePos.Line, createUsers.Name.NamePos.Col+1),
	})
	require.NoError(t, err)
	require.Len(t, items, 1)

	outgoing, err = s.OutgoingCalls(context.Background(), &protocol.CallHierarchyOutgoingCallsParams{Item: items[0]})
	require.NoError(t, err)
	require.Empty(t, outgoing, "create_users calls no package function")
}

// The type behind an object: where the builtin that made it is applied.
func TestTypeDefinitionOfAnObject(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "stroppy/postgres-tpcc")

	idx, _ := ws.Index("tpcc.star")
	sym, found := idx.Lookup("tps")
	require.True(t, found)
	require.NotNil(t, sym.Constructor)

	result, err := s.TypeDefinition(context.Background(), &protocol.TypeDefinitionParams{
		TextDocumentPositionParams: at("tpcc.star", sym.Def.NamePos.Line, sym.Def.NamePos.Col+1),
	})
	require.NoError(t, err)

	locations, ok := result.(LocationSlice)
	require.True(t, ok)
	require.Len(t, locations, 1)

	fn, _ := sym.Constructor.Fn.Span()
	require.Equal(t, uint32(fn.Line-1), locations[0].Range.Start.Line)
}

// A range of the file formats when the whole file would.
func TestRangeFormattingKeepsLines(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "stroppy/postgres-tpcc")
	ws.Set("f.star", "x=1\ny = 2\nz  =  3\n")

	edits, err := s.RangeFormatting(context.Background(), &protocol.DocumentRangeFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/f.star")},
		Range:        protocol.Range{Start: protocol.Position{Line: 0}, End: protocol.Position{Line: 2}},
	})
	require.NoError(t, err)
	require.Len(t, edits, 1)
	require.Contains(t, edits[0].NewText, "x = 1")
}

// Tokens of a range are the file's tokens inside it.
func TestSemanticTokensOfARange(t *testing.T) {
	t.Parallel()

	s, _ := sessionOf(t, "stroppy/postgres-tpcc")

	full, err := s.SemanticTokensFull(context.Background(), &protocol.SemanticTokensParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/tpcc.star")},
	})
	require.NoError(t, err)

	part, err := s.SemanticTokensRange(context.Background(), &protocol.SemanticTokensRangeParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/tpcc.star")},
		Range:        protocol.Range{Start: protocol.Position{Line: 0}, End: protocol.Position{Line: 20}},
	})
	require.NoError(t, err)
	require.Less(t, len(part.Data), len(full.Data))

	delta, err := s.SemanticTokensFullDelta(context.Background(), &protocol.SemanticTokensDeltaParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/tpcc.star")},
	})
	require.NoError(t, err)
	require.NotNil(t, delta)
}

// Workspace symbols cover the package and its dependencies; the package's
// own symbols come first.
func TestWorkspaceSymbolsAcrossTheClosure(t *testing.T) {
	t.Parallel()

	s, _ := sessionOf(t, "stroppy/postgres-tpcc")

	result, err := s.Symbols(context.Background(), &protocol.WorkspaceSymbolParams{Query: "tps"})
	require.NoError(t, err)

	// The result is the protocol's union: a list of workspace symbols.
	symbols, ok := result.(protocol.WorkspaceSymbolSlice)
	require.True(t, ok, "a workspace symbol list, got %T", result)
	require.NotEmpty(t, symbols)

	var files []string
	for _, sym := range symbols {
		location, located := sym.Location.(*protocol.Location)
		require.True(t, located)
		files = append(files, location.URI.FsPath())
	}

	require.Contains(t, files, "/p/tpcc.star")
}

// The quick fixes, each from the diagnostic it resolves.
func TestFixes(t *testing.T) {
	t.Parallel()

	_, ws := sessionOf(t, "stroppy/postgres-tpcc")

	missing := Diagnostic{
		File: "locales/en.json", Severity: check.SevError, Code: check.CodeTextMissing,
		Params: map[string]string{"lang": "en", "key": "inputs.new_one"},
	}
	fixes := ws.Fixes("tpcc.star", []Diagnostic{missing})
	require.Len(t, fixes, 1)
	require.Contains(t, fixes[0].Title, "inputs.new_one")
	require.Equal(t, "locales/en.json", fixes[0].Edit[0].File)
	require.Contains(t, fixes[0].Edit[0].Text, `"inputs.new_one": "New one"`)

	notPassed := Diagnostic{
		File: "tpcc.star", Severity: check.SevError, Code: check.CodeNotInTest,
		Params: map[string]string{"kind": "measure", "name": "tps", "param": "measures"},
	}
	fixes = ws.Fixes("tpcc.star", []Diagnostic{notPassed})
	require.Len(t, fixes, 1)
	require.Contains(t, fixes[0].Edit[0].Text, "tps")

	mismatch := Diagnostic{
		File: "tpcc.star", Severity: check.SevWarning, Code: check.CodeNameKeyMismatch,
		Params: map[string]string{"name": "tps", "key": "tps"},
	}
	fixes = ws.Fixes("tpcc.star", []Diagnostic{mismatch})
	require.Empty(t, fixes, "nothing to rename when the name is the key")

	mismatch.Params["key"] = "tps_total"

	fixes = ws.Fixes("tpcc.star", []Diagnostic{mismatch})
	require.Len(t, fixes, 1)
	require.Contains(t, fixes[0].Title, "Rename tps to tps_total")

	undefined := Diagnostic{File: "tpcc.star", Severity: check.SevError, Code: check.CodeEvalFailed, Message: "undefined: stroppy"}
	fixes = ws.Fixes("tpcc.star", []Diagnostic{undefined})
	require.NotEmpty(t, fixes, "stroppy is exported by std: load it")
	require.Contains(t, fixes[0].Edit[0].Text, `load("stroppy/std@v0/stroppy.star", "stroppy")`)
}

// An undefined name that a ctx.fail or a refuse names is declared by its
// quick fix: the kind from how the file uses it.
func TestFixesDeclareReasons(t *testing.T) {
	t.Parallel()

	space := fuzzWorkspace(t)
	space.Set("r.star", "x = 1\n\ndef run(ctx, i, st):\n    ctx.fail(missing_reason, value = x)\n    refuse(disk_gone, need_gb = 1)\n")

	failure := Diagnostic{File: "r.star", Severity: check.SevError, Code: check.CodeEvalFailed, Message: "r.star:4:13: undefined: missing_reason"}
	fixes := space.Fixes("r.star", []Diagnostic{failure})
	require.Len(t, fixes, 1)
	require.Contains(t, fixes[0].Edit[0].Text, "missing_reason = failure(\"missing_reason\")")
	require.Equal(t, int32(2), fixes[0].Edit[0].Start.Line, "after the last assignment")

	refusal := Diagnostic{File: "r.star", Severity: check.SevError, Code: check.CodeEvalFailed, Message: "r.star:5:5: undefined: disk_gone"}
	fixes = space.Fixes("r.star", []Diagnostic{refusal})
	require.Len(t, fixes, 1)
	require.Contains(t, fixes[0].Edit[0].Text, "disk_gone = refusal(\"disk_gone\")")

	other := Diagnostic{File: "r.star", Severity: check.SevError, Code: check.CodeEvalFailed, Message: "r.star:4:13: undefined: plain_name"}
	require.Empty(t, space.Fixes("r.star", []Diagnostic{other}), "a name no reason uses is not declared")
}

// Completion offers the skeletons and the auto-imports; an auto-import
// carries the load it inserts.
func TestCompletionHasSnippetsAndImports(t *testing.T) {
	t.Parallel()

	s, _ := sessionOf(t, "stroppy/postgres-tpcc")

	result, err := s.Completion(context.Background(), &protocol.CompletionParams{
		TextDocumentPositionParams: at("tpcc.star", 1, 1),
	})
	require.NoError(t, err)

	list, ok := result.(*protocol.CompletionList)
	require.True(t, ok)

	var snippets, imports int
	for _, item := range list.Items {
		if item.InsertTextFormat == protocol.InsertTextFormatSnippet {
			snippets++
		}
		if len(item.AdditionalTextEdits) > 0 {
			imports++
		}
	}
	require.GreaterOrEqual(t, snippets, 10)
	require.Positive(t, imports)
}

// Locale keys are first-class: from a text to its object and back, rename
// covers both, and the locale files report what is missing, unused or
// mismatched.
func TestLocaleKeys(t *testing.T) {
	t.Parallel()

	_, ws := sessionOf(t, "stroppy/postgres-tpcc")

	// The key of the tps measure: `measures.tps`.
	idx, _ := ws.Index("tpcc.star")
	sym, _ := idx.Lookup("tps")
	keyStart, _ := sym.Constructor.Args[0].Span()
	key, ok := ws.KeyAt("tpcc.star", syntax.Position{Line: keyStart.Line, Col: keyStart.Col + 1})
	require.True(t, ok)
	require.Equal(t, "measures.tps", key)

	definition, found := ws.KeyDefinition("tpcc.star", keyStart)
	require.True(t, found)
	require.Len(t, definition, 2, "en and ru")

	refs := ws.KeyReferences("tpcc.star", keyStart)
	require.Len(t, refs, 2)

	edits := ws.RenameKey("tpcc.star", keyStart, "tps_total")
	require.Len(t, edits, 3, "the code and two languages")

	// From the locale file to the object.
	en, _ := ws.KeyAt("locales/en.json", syntax.Position{Line: definition[0].Pos.Line, Col: 1})
	require.Equal(t, "measures.tps", en)

	definition, found = ws.KeyDefinition("locales/en.json", syntax.Position{Line: definition[0].Pos.Line, Col: 1})
	require.True(t, found)
	require.Equal(t, "tpcc.star", definition[0].File)

	// Diagnostics of the locale files: a text missing, a text unused, a
	// placeholder mismatch.
	// A nested input path is the input's own; a group nobody names is not.
	en = strings.Replace(ws.Text("locales/en.json"), `"measures.tps"`, `"measures.tps_renamed"`, 1)
	en = strings.Replace(en, "{", `{"inputs.warehouses.first": "First", "hints.warehouses": "How many", "groups.nope": "Nope",`, 1)
	ws.Set("locales/en.json", en)

	findings := ws.LocaleDiagnostics()
	unused := map[string]bool{}
	var missing bool
	for _, f := range findings {
		switch f.Code {
		case check.CodeTextMissing:
			missing = missing || f.Params["key"] == "measures.tps"
		case check.CodeLocaleKeyUnused:
			unused[f.Params["key"]] = true
		}
	}
	require.True(t, missing)
	require.True(t, unused["measures.tps_renamed"])
	require.True(t, unused["groups.nope"])
	require.False(t, unused["inputs.warehouses.first"])
	require.False(t, unused["hints.warehouses"])
}

// pack.star: the versions of a dependency come from the registry, and its
// hover lists them.
func TestPackStarVersionsFromTheRegistry(t *testing.T) {
	t.Parallel()

	s, _ := sessionOf(t, "stroppy/postgres-tpcc")

	s.Registry = fixedRegistry{"stroppy/std@v0": {"0.12.0", "0.13.0-rc.1"}}

	require.Equal(t, []string{"0.12.0", "0.13.0-rc.1"}, s.versionsOf(context.Background(), "stroppy/std@v0"))
	require.Empty(t, s.versionsOf(context.Background(), "nope/x@v0"))
	require.Empty(t, s.versionsOf(context.Background(), "not a module"))
}

// fixedRegistry is a registry with fixed versions by module address.
type fixedRegistry map[string][]string

func (r fixedRegistry) Versions(_ context.Context, module version.Module) ([]version.Version, error) {
	var out []version.Version
	for _, v := range r[module.String()] {
		ver, err := version.Parse(v)
		if err != nil {
			continue
		}

		out = append(out, ver)
	}

	return out, nil
}

// closureExports lists the names the closure's modules export: std's
// `stroppy` among them, which is what an auto-import offers.
func TestClosureExportsIncludeStd(t *testing.T) {
	t.Parallel()

	_, ws := sessionOf(t, "stroppy/postgres-tpcc")

	var found bool
	for _, exp := range ws.closureExports() {
		if exp.Name == "stroppy" && exp.Module == "stroppy/std@v0/stroppy.star" {
			found = true
		}
	}
	require.True(t, found)
}

// A hover on a call's name (inside the call, filling no argument) is no
// parameter hover and never panics: the live stand found it.
func TestHoverOnACalleeName(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "stroppy/postgres-tpcc")

	idx, _ := ws.Index("tpcc.star")
	sym, found := idx.Lookup("warehouses")
	require.True(t, found)

	// `warehouses = input.int("warehouses", ...)`: the callee's name.
	calleeStart, _ := sym.Constructor.Fn.Span()
	callee := syntax.Position{Line: calleeStart.Line, Col: calleeStart.Col + 1}

	_, ok := ws.Hover("tpcc.star", callee)
	require.NotPanics(t, func() {
		_, _ = s.Hover(context.Background(), &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/tpcc.star")},
			Position:     protocol.Position{Line: uint32(callee.Line - 1), Character: uint32(callee.Col - 1)},
		}})
	})
	require.False(t, ok, "no argument is under the callee's name")
}

// A stub is a document under the layout's stub directory, both ways; the
// web client reads its text through the stub request, and a jump to a
// primitive opens it.
func TestStubDocuments(t *testing.T) {
	t.Parallel()

	s, ws := sessionOf(t, "stroppy/postgres-tpcc")
	document := uri.File("/abi/@stand.star")

	require.Equal(t, document, s.docURI("@stand.star"))
	require.Equal(t, "@stand.star", s.path(document))

	text, err := s.Stub(context.Background(), &protocol.TextDocumentIdentifier{URI: document})
	require.NoError(t, err)
	require.Contains(t, text, "def service(")

	_, err = s.Stub(context.Background(), &protocol.TextDocumentIdentifier{URI: uri.File("/p/tpcc.star")})
	require.ErrorIs(t, err, ErrNoStub)

	texts := map[string]string{"tpcc.star": ws.Text("tpcc.star")}
	use := find(t, texts, "tpcc.star", "service", 64)
	result, err := s.Definition(context.Background(), &protocol.DefinitionParams{
		TextDocumentPositionParams: at("tpcc.star", use.Line, use.Col),
	})
	require.NoError(t, err)

	locations, isSlice := result.(protocol.LocationSlice)
	require.True(t, isSlice)
	require.Len(t, locations, 1)
	require.Equal(t, document, locations[0].URI)
}

// A dependency's file or a stub the client opens stays the closure's: its
// text is not taken as a package file.
func TestOpenedDependencyStaysReadOnly(t *testing.T) {
	t.Parallel()

	for _, document := range []uri.URI{
		uri.File(stdDocument(t)),
		uri.File("/abi/@stand.star"),
	} {
		t.Run(string(document), func(t *testing.T) {
			t.Parallel()

			s, ws := sessionOf(t, "stroppy/postgres-tpcc")
			require.NoError(t, s.DidOpen(context.Background(), &protocol.DidOpenTextDocumentParams{
				TextDocument: protocol.TextDocumentItem{URI: document, Text: "broken = ("},
			}))

			_, own := ws.Index(s.path(document))
			require.False(t, own, "%s is not a package file", document)
		})
	}
}

func TestCursorInUnparsedDocument(t *testing.T) {
	t.Parallel()
	session, ws := sessionOf(t, "stroppy/postgres-tpcc")
	ws.Set("broken.star", "def unfinished(\n")
	pos := at("broken.star", 1, 5)
	_, err := session.TypeDefinition(t.Context(), &protocol.TypeDefinitionParams{TextDocumentPositionParams: pos})
	require.NoError(t, err)
	highlights, err := session.DocumentHighlight(t.Context(), &protocol.DocumentHighlightParams{TextDocumentPositionParams: pos})
	require.NoError(t, err)
	require.Empty(t, highlights)
}

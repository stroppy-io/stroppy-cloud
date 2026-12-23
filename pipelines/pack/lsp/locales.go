package lsp

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/go-json-experiment/json"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
)

// Locale files are first-class: a text's key is `<kind>.<key>` (design
// §7.1), the kind of the object it describes and the key the object was
// declared with. The editor walks from a key in code to its texts and back,
// renames both together, and reads the locale files for what is missing,
// unused or mismatched.
//
// quoteWidth is the width of the two quotes around a key in code.
const quoteWidth = 2

// placeholderRe is a text's placeholder: `{name}`.
var placeholderRe = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)

// keyedCalls are the builtins that make a keyed object, by the object type
// they return; the dotted input builtins (input.int, input.string...) share
// the `input` type. The pages widgets key their texts under sections/texts.
// keyedCallTypes are the builtins that make a keyed object, by the object
// type they return; the dotted input builtins (input.int, input.string...)
// share the `input` type.
func keyedCallTypes() map[string]string {
	return map[string]string{
		kindInput: abi.TInput, "step": abi.TStep, "measure": abi.TMeasure,
		"alert": abi.TAlert, "file": abi.TFile, kindFailure: abi.TFailure, "refusal": abi.TRefusal,
		"rank": abi.TRank, "column": abi.TColumn, "var": abi.TVar, "rule": abi.TRule,
	}
}

// widgetPrefix is the texts' prefix of a keyed pages widget ("" for none).
func widgetPrefix(widget string) string {
	switch widget {
	case "section":
		return "sections"
	case "text", "fmt":
		return "texts"
	}

	return ""
}

// localePrefix is the prefix of a keyed builtin's texts (`steps`, `sections`),
// "" for a builtin that carries no texts.
func localePrefix(call string) string {
	root, _, _ := strings.Cut(call, ".")

	if typ, keyed := keyedCallTypes()[root]; keyed {
		if kind, ok := check.KindOf(typ); ok {
			return kind.Text
		}

		return ""
	}

	return widgetPrefix(root)
}

// KeyedObject is a declaration that carries texts: the builtin it was made
// with, its key, where, and the names its texts may reference in
// placeholders (a failure's params).
type KeyedObject struct {
	Kind   string
	Key    string
	File   string
	Pos    syntax.Position
	Params []string
}

// LocaleKey is one text of a locale file.
type LocaleKey struct {
	Lang string
	Key  string
	// Line is the key's 1-based line in locales/<lang>.json.
	Line int32
	Text string
}

// locales is a package's locale files: the languages and their keys.
type locales struct {
	langs []string
	keys  map[string][]LocaleKey
}

// localesOf reads the package's locale files; a file that is not JSON
// contributes nothing (the live check reports it).
func (ws *Workspace) localesOf() *locales {
	ws.mu.RLock()
	defer ws.mu.RUnlock()

	out := &locales{keys: map[string][]LocaleKey{}}

	for name, text := range ws.texts {
		lang, ok := strings.CutPrefix(name, "locales/")
		if !ok || !strings.HasSuffix(name, ".json") {
			continue
		}

		out.langs = append(out.langs, strings.TrimSuffix(lang, ".json"))

		var flat map[string]string
		if err := json.Unmarshal([]byte(text), &flat); err != nil {
			continue
		}

		for key, value := range flat {
			out.keys[key] = append(out.keys[key], LocaleKey{
				Lang: strings.TrimSuffix(lang, ".json"), Key: key, Line: lineOf(text, key), Text: value,
			})
		}
	}

	sort.Strings(out.langs)

	return out
}

// KeyedObjects lists every keyed object of a file: the top-level
// declarations and the widgets nested in pages(...), wherever a keyed
// builtin is called with a literal key.
func (ws *Workspace) KeyedObjects(file string) []KeyedObject {
	idx, ok := ws.Index(file)
	if !ok || idx.File == nil {
		return nil
	}

	var out []KeyedObject

	syntax.Walk(idx.File, func(node syntax.Node) bool {
		if node == nil {
			return false
		}

		call, isCall := node.(*syntax.CallExpr)
		if !isCall {
			return true
		}

		prefix := localePrefix(callName(call))
		if prefix == "" {
			return true
		}

		key := firstString(call)
		if key == "" {
			return true
		}

		pos, _ := call.Span()
		if len(call.Args) > 0 {
			pos, _ = call.Args[0].Span()
		}

		out = append(out, KeyedObject{Kind: prefix, Key: key, File: file, Pos: pos, Params: placeholderParams(call)})

		if group, at, named := groupOf(call); named && prefix == textInputs {
			out = append(out, KeyedObject{Kind: textGroups, Key: group, File: file, Pos: at})
		}

		return true
	})

	return out
}

// Locale prefixes of the form's texts.
const (
	textInputs = "inputs"
	textHints  = "hints"
	textGroups = "groups"
	// textNeeds is what a run must do to get a measure (docs/packs.md).
	textNeeds = "needs"
)

// groupOf is the literal group = "..." of an input call.
func groupOf(call *syntax.CallExpr) (string, syntax.Position, bool) {
	for _, arg := range call.Args {
		bin, isBinary := arg.(*syntax.BinaryExpr)
		if !isBinary || bin.Op != syntax.EQ {
			continue
		}

		name, isIdent := bin.X.(*syntax.Ident)
		lit, isLiteral := bin.Y.(*syntax.Literal)

		if !isIdent || !isLiteral || name.Name != "group" {
			continue
		}

		switch value := lit.Value.(type) {
		case string:
			pos, _ := lit.Span()

			return value, pos, true
		default:
			continue
		}
	}

	return "", syntax.Position{}, false
}

// KeyAt is the locale key under a position: in a locale file the key of the
// line, in code the key of the keyed object the position is in (its key
// string or the builtin's name).
func (ws *Workspace) KeyAt(file string, pos syntax.Position) (string, bool) {
	if strings.HasPrefix(file, "locales/") {
		locales := ws.localesOf()
		lang := strings.TrimSuffix(strings.TrimPrefix(file, "locales/"), ".json")

		for _, key := range locales.keys {
			for _, entry := range key {
				if entry.Lang == lang && entry.Line == pos.Line {
					return entry.Key, true
				}
			}
		}

		return "", false
	}

	for _, obj := range ws.KeyedObjects(file) {
		if obj.Pos.Line == pos.Line && (pos.Col >= obj.Pos.Col &&
			pos.Col <= obj.Pos.Col+clamp32(utf8.RuneCountInString(obj.Key))+quoteWidth) {
			return obj.Kind + "." + obj.Key, true
		}
	}

	return "", false
}

// KeyDefinition is where a key is declared: for a position in a locale
// file, the object's declaration in code; for a position on an object in
// code, its texts in every language.
func (ws *Workspace) KeyDefinition(file string, pos syntax.Position) ([]Location, bool) {
	key, ok := ws.KeyAt(file, pos)
	if !ok {
		return nil, false
	}

	if strings.HasPrefix(file, "locales/") {
		var out []Location

		for _, obj := range ws.keyedAll() {
			if obj.Kind+"."+obj.Key == key {
				out = append(out, Location{File: obj.File, Pos: obj.Pos})
			}
		}

		return out, len(out) > 0
	}

	locales := ws.localesOf()

	var out []Location

	for _, entry := range locales.keys[key] {
		out = append(out, Location{File: "locales/" + entry.Lang + ".json", Pos: syntax.Position{Line: entry.Line, Col: 1}})
	}

	return out, len(out) > 0
}

// KeyReferences are every place a key lives: its objects in code and its
// texts in every language.
func (ws *Workspace) KeyReferences(file string, pos syntax.Position) []Location {
	key, ok := ws.KeyAt(file, pos)
	if !ok {
		return nil
	}

	defs, _ := ws.KeyDefinition(file, pos)
	refs := append([]Location{}, defs...)

	if !strings.HasPrefix(file, "locales/") {
		return refs
	}

	for _, entry := range ws.localesOf().keys[key] {
		refs = append(refs, Location{File: "locales/" + entry.Lang + ".json", Pos: syntax.Position{Line: entry.Line, Col: 1}})
	}

	return refs
}

// RenameKey renames a locale key in the code that declares it and in every
// language's file.
func (ws *Workspace) RenameKey(file string, pos syntax.Position, newName string) []Edit {
	key, ok := ws.KeyAt(file, pos)
	if !ok {
		return nil
	}

	kind, _, _ := strings.Cut(key, ".")
	_ = kind

	var out []Edit

	for _, obj := range ws.keyedAll() {
		if obj.Kind+"."+obj.Key != key {
			continue
		}

		out = append(out, Edit{
			File: obj.File, Start: syntax.Position{Line: obj.Pos.Line, Col: obj.Pos.Col + 1},
			End: syntax.Position{
				Line: obj.Pos.Line, Col: obj.Pos.Col + clamp32(utf8.RuneCountInString(obj.Key)) + 1,
			},
			Text: newName,
		})
	}

	for lang, text := range ws.localeTexts() {
		lines := strings.Split(text, "\n")

		for i, line := range lines {
			if !strings.Contains(line, `"`+key+`"`) {
				continue
			}

			col := clamp32(strings.Index(line, `"`+key+`"`)) + quoteWidth
			out = append(out, Edit{
				File: "locales/" + lang + ".json", Start: syntax.Position{Line: clamp32(i + 1), Col: col},
				End: syntax.Position{Line: clamp32(i + 1), Col: col + clamp32(utf8.RuneCountInString(key))}, Text: newName,
			})
		}
	}

	return out
}

// keyedAll is every keyed object of the package, every file.
func (ws *Workspace) keyedAll() []KeyedObject {
	ws.mu.RLock()

	files := make([]string, 0, len(ws.texts))
	for name := range ws.texts {
		if strings.HasSuffix(name, ".star") {
			files = append(files, name)
		}
	}

	ws.mu.RUnlock()

	sort.Strings(files)

	out := make([]KeyedObject, 0, len(files))
	for _, file := range files {
		out = append(out, ws.KeyedObjects(file)...)
	}

	return out
}

// localeTexts are the locale files by language.
func (ws *Workspace) localeTexts() map[string]string {
	ws.mu.RLock()
	defer ws.mu.RUnlock()

	out := map[string]string{}

	for name, text := range ws.texts {
		if lang, ok := strings.CutPrefix(name, "locales/"); ok && strings.HasSuffix(name, ".json") {
			out[strings.TrimSuffix(lang, ".json")] = text
		}
	}

	return out
}

// LocaleDiagnostics are the locale files' findings: a text missing for a
// declared object (at the locale file, pointing at where it belongs), a
// text nobody declares (unused), and a text whose placeholders differ from
// the object's parameters.
func (ws *Workspace) LocaleDiagnostics() []Diagnostic {
	locales := ws.localesOf()
	if len(locales.langs) == 0 {
		return nil
	}

	objects := ws.keyedAll()

	var out []Diagnostic

	declared := map[string]*KeyedObject{}

	for i := range objects {
		obj := &objects[i]
		declared[obj.Kind+"."+obj.Key] = obj

		// An input's texts are paths through its nested fields: the
		// evaluated package's checks name the missing ones.
		if obj.Kind == textInputs {
			continue
		}

		for _, lang := range locales.langs {
			if !hasKey(locales.keys[obj.Kind+"."+obj.Key], lang) {
				out = append(out, Diagnostic{
					File: "locales/" + lang + ".json", Line: 1, Col: 1, Severity: check.SevError,
					Code: check.CodeTextMissing, Message: "no text for " + obj.Kind + "." + obj.Key,
					Params: map[string]string{paramLang: lang, paramKey: obj.Kind + "." + obj.Key},
				})
			}
		}
	}

	for key, entries := range locales.keys {
		// What the package or the test says of itself.
		if key == check.TextTitle || key == check.TextAbout {
			continue
		}

		for _, entry := range entries {
			obj, known := declared[key]
			if !known {
				obj, known = declared[declaredRoot(key)]
			}

			if !known {
				out = append(out, Diagnostic{
					File: "locales/" + entry.Lang + ".json", Line: entry.Line, Col: 1, Severity: check.SevWarning,
					Code: check.CodeLocaleKeyUnused, Message: "no object declares the text " + key,
					Params: map[string]string{paramLang: entry.Lang, paramKey: key},
				})

				continue
			}

			if mismatch := placeholdersMatch(entry.Text, obj.Params); mismatch != "" {
				out = append(out, Diagnostic{
					File: "locales/" + entry.Lang + ".json", Line: entry.Line, Col: 1, Severity: check.SevError,
					Code: check.CodeParamsMismatch, Message: mismatch,
					Params: map[string]string{paramLang: entry.Lang, paramKey: key},
				})
			}
		}
	}

	return out
}

// declaredRoot is the text of the object an optional text belongs to: the
// input a nested input path or a hint starts with (inputs.segments.vus and
// hints.segments.vus -> inputs.segments), the measure of what it needs
// (needs.qphh -> measures.qphh).
func declaredRoot(key string) string {
	if measure, found := strings.CutPrefix(key, textNeeds+"."); found {
		return "measures." + measure
	}

	for _, prefix := range []string{textInputs + ".", textHints + "."} {
		if rest, found := strings.CutPrefix(key, prefix); found {
			root, _, _ := strings.Cut(rest, ".")

			return textInputs + "." + root
		}
	}

	return key
}

// hasKey reports whether a key has a text in a language.
func hasKey(entries []LocaleKey, lang string) bool {
	for _, entry := range entries {
		if entry.Lang == lang {
			return true
		}
	}

	return false
}

// placeholdersMatch compares a text's placeholders with the object's
// parameters: "" when they agree, the reason otherwise.
func placeholdersMatch(text string, params []string) string {
	if len(params) == 0 && !strings.Contains(text, "{") {
		return ""
	}

	wanted := map[string]bool{}
	for _, name := range params {
		wanted[name] = true
	}

	got := map[string]bool{}
	for _, m := range placeholderRe.FindAllStringSubmatch(text, -1) {
		got[m[1]] = true
	}

	var missing, extra []string

	for name := range wanted {
		if !got[name] {
			missing = append(missing, name)
		}
	}

	for name := range got {
		if !wanted[name] {
			extra = append(extra, name)
		}
	}

	sort.Strings(missing)
	sort.Strings(extra)

	switch {
	case len(missing) > 0 && len(extra) > 0:
		return "placeholders: declared " + strings.Join(params, ", ") + ", text uses " + strings.Join(extra, ", ")
	case len(missing) > 0:
		return "the text does not use the declared parameters " + strings.Join(missing, ", ")
	case len(extra) > 0:
		return "the text uses undeclared placeholders " + strings.Join(extra, ", ")
	}

	return ""
}

// placeholderParams are the declared parameter names of a failure or a
// refusal (params = [...]).
func placeholderParams(call *syntax.CallExpr) []string {
	for _, arg := range call.Args {
		pair, isKw := arg.(*syntax.BinaryExpr)
		if !isKw || pair.Op != syntax.EQ {
			continue
		}

		name, isIdent := pair.X.(*syntax.Ident)
		if !isIdent || name.Name != "params" {
			continue
		}

		list, isList := pair.Y.(*syntax.ListExpr)
		if !isList {
			continue
		}

		var out []string

		for _, item := range list.List {
			literal, isLiteral := item.(*syntax.Literal)
			if !isLiteral || literal.Token != syntax.STRING {
				continue
			}

			if value, isString := literal.Value.(string); isString {
				out = append(out, value)
			}
		}

		return out
	}

	return nil
}

// lineOf is the 1-based line of a key in a JSON text.
func lineOf(text, key string) int32 {
	for i, line := range strings.Split(text, "\n") {
		if strings.Contains(line, `"`+key+`"`) {
			return clamp32(i + 1)
		}
	}

	return 1
}

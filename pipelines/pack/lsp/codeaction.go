package lsp

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
)

// Quick fixes (design §7.1: texts are keys, relations are variables): every
// action is a WorkspaceEdit computed from a diagnostic's parameters and the
// file's own declarations. Nothing is stored: the editor applies the edit
// to the drafts.
//
// actions: add a missing text to every language's file; pass a referenced
// object to its test(...) parameter; name a variable after its key; load a
// name a dependency exports; declare the failure or refusal a ctx.fail or
// a refuse names.

// The kinds of a fix on the wire, and the object type of the test.
// Words shared by the diagnostics and the declarations: the object types,
// the quick-fix kind, the diagnostic parameters.
const (
	fixQuick    = "quickfix"
	fixRefactor = "refactor"
	wordTest    = "test"
	kindInput   = "input"
	kindFailure = "failure"
	kindRefusal = "refusal"
	paramKey    = "key"
	paramLang   = "lang"
)

// Fix is one code action: a title and the edits it applies.
type Fix struct {
	Title string
	Kind  string
	Edit  []Edit
	// Diagnostic is the finding the fix resolves (its identity on the wire).
	Diagnostic Diagnostic
}

// Fixes are the quick fixes for the diagnostics of a file.
func (ws *Workspace) Fixes(file string, diagnostics []Diagnostic) []Fix {
	var out []Fix

	for i := range diagnostics {
		finding := diagnostics[i]
		switch finding.Code {
		case check.CodeTextMissing:
			if lang, key := finding.Params["lang"], finding.Params["key"]; lang != "" && key != "" {
				out = append(out, ws.addLocaleText(lang, key, finding))
			}
		case check.CodeNotInTest:
			if name, param := finding.Params["name"], finding.Params["param"]; name != "" && param != "" {
				if fix, ok := ws.passToTest(name, param, finding); ok {
					out = append(out, fix)
				}
			}
		case check.CodeNameKeyMismatch:
			if name, key := finding.Params["name"], finding.Params["key"]; name != "" && key != "" {
				if fix, ok := ws.renameToKey(finding.File, name, key, finding); ok {
					out = append(out, fix)
				}
			}
		case check.CodeLocaleKeyUnused:
			if fix, ok := ws.removeLocaleText(finding.Params["lang"], finding.Params["key"], finding); ok {
				out = append(out, fix)
			}
		}
	}

	return append(out, ws.undefinedFixes(file, diagnostics)...)
}

// undefinedFixes are the fixes for undefined names: a dependency may export
// the name (auto-import), or a ctx.fail / refuse names it (declare it).
func (ws *Workspace) undefinedFixes(file string, diagnostics []Diagnostic) []Fix {
	var out []Fix

	for i := range diagnostics {
		finding := diagnostics[i]
		if finding.Code != check.CodeEvalFailed {
			continue
		}

		name, ok := undefinedName(finding.Message)
		if !ok {
			continue
		}

		out = append(out, ws.importName(file, name, finding)...)

		if fix, found := ws.declareReason(file, name, finding); found {
			out = append(out, fix)
		}
	}

	return out
}

// addLocaleText inserts a text into a language's file, sorted among the
// keys of its kind.
func (ws *Workspace) addLocaleText(lang, key string, finding Diagnostic) Fix {
	texts := ws.localeTexts()
	entries := map[string]string{}
	_ = json.Unmarshal([]byte(texts[lang]), &entries)

	entries[key] = defaultText(key)

	body, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return Fix{}
	}

	file := "locales/" + lang + ".json"
	start := syntax.Position{Line: 1, Col: 1}
	end := syntax.Position{Line: clamp32(strings.Count(texts[lang], "\n") + 1), Col: 1}

	return Fix{
		Title: "Add the text " + key + " to " + lang, Kind: fixQuick, Diagnostic: finding,
		Edit: []Edit{{File: file, Start: start, End: end, Text: string(body) + "\n"}},
	}
}

// removeLocaleText drops a text nobody declares from a language's file.
func (ws *Workspace) removeLocaleText(lang, key string, finding Diagnostic) (Fix, bool) {
	if lang == "" || key == "" {
		return Fix{}, false
	}

	texts := ws.localeTexts()

	entries := map[string]string{}
	if err := json.Unmarshal([]byte(texts[lang]), &entries); err != nil {
		return Fix{}, false
	}

	if _, ok := entries[key]; !ok {
		return Fix{}, false
	}

	delete(entries, key)

	body, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return Fix{}, false
	}

	start := syntax.Position{Line: 1, Col: 1}
	end := syntax.Position{Line: clamp32(strings.Count(texts[lang], "\n") + 1), Col: 1}

	return Fix{
		Title: "Remove the unused text " + key + " from " + lang, Kind: fixQuick, Diagnostic: finding,
		Edit: []Edit{{File: "locales/" + lang + ".json", Start: start, End: end, Text: string(body) + "\n"}},
	}, true
}

// passToTest adds a name to the test's parameter of its kind.
func (ws *Workspace) passToTest(name, param string, finding Diagnostic) (Fix, bool) {
	for _, file := range ws.starFiles() {
		idx, ok := ws.Index(file)
		if !ok || idx.File == nil {
			continue
		}

		for _, sym := range idx.Syms {
			if sym.Kind != KindObject || sym.Type != wordTest || sym.Constructor == nil {
				continue
			}

			edit, inserted := listInsert(sym.Constructor, param, name, file)
			if !inserted {
				continue
			}

			return Fix{
				Title: "Pass " + name + " to test(" + param + "=...)", Kind: fixQuick, Diagnostic: finding, Edit: []Edit{edit},
			}, true
		}
	}

	return Fix{}, false
}

// listInsert is the edit that appends a name to a call's keyword list
// argument, or adds the keyword when it is absent.
func listInsert(call *syntax.CallExpr, keyword, name, file string) (Edit, bool) {
	for _, arg := range call.Args {
		pair, isKw := arg.(*syntax.BinaryExpr)
		if !isKw || pair.Op != syntax.EQ {
			continue
		}

		ident, isIdent := pair.X.(*syntax.Ident)
		if !isIdent || ident.Name != keyword {
			continue
		}

		list, isList := pair.Y.(*syntax.ListExpr)
		if !isList {
			return Edit{}, false
		}

		if len(list.List) == 0 {
			at, _ := list.Span()

			insert := syntax.Position{Line: at.Line, Col: at.Col + 1}

			return Edit{File: file, Start: insert, End: insert, Text: name}, true
		}

		last := list.List[len(list.List)-1]
		_, end := last.Span()

		return Edit{File: file, Start: end, End: end, Text: ", " + name}, true
	}

	// The keyword is absent: add it before the closing parenthesis.
	_, rparen := call.Span()

	return Edit{
		File: file, Start: rparen, End: rparen,
		Text: fmt.Sprintf("\n    %s = [%s],\n", keyword, name),
	}, true
}

// renameToKey renames the variable a keyed object is bound to after the
// object's key.
func (ws *Workspace) renameToKey(file, name, key string, finding Diagnostic) (Fix, bool) {
	idx, ok := ws.Index(file)
	if !ok || idx.File == nil {
		return Fix{}, false
	}

	if name == key {
		return Fix{}, false
	}

	sym, found := idx.Lookup(name)
	if !found || sym.Def == nil {
		return Fix{}, false
	}

	return Fix{
		Title: "Rename " + name + " to " + key, Kind: fixRefactor, Diagnostic: finding,
		Edit: ws.Rename(file, sym.Def.NamePos, key),
	}, true
}

// importName loads a name a dependency exports (every module that does).
func (ws *Workspace) importName(file, name string, finding Diagnostic) []Fix {
	var out []Fix

	for _, exp := range ws.closureExports() {
		if exp.Name != name {
			continue
		}

		edit, ok := ws.LoadEdit(file, exp.Module, exp.Name)
		if !ok {
			continue
		}

		out = append(out, Fix{
			Title: "Load " + name + " from " + exp.Module, Kind: fixQuick, Diagnostic: finding, Edit: []Edit{edit},
		})
	}

	return out
}

// declareReason declares the failure or refusal a ctx.fail / refuse names:
// the kind comes from how the file uses the name, not from the message.
func (ws *Workspace) declareReason(file, name string, finding Diagnostic) (Fix, bool) {
	kind := ws.reasonKindOf(file, name)
	if kind == "" || !keyPattern.MatchString(name) {
		return Fix{}, false
	}

	idx, ok := ws.Index(file)
	if !ok || idx.File == nil {
		return Fix{}, false
	}

	// After the last top-level assignment: the declarations live above the
	// functions.
	at := syntax.Position{Line: lastTopLevelAssign(idx) + 1, Col: 1}

	return Fix{
		Title: "Declare " + name + " = " + kind + "(\"" + name + "\")", Kind: fixQuick, Diagnostic: finding,
		Edit: []Edit{{File: file, Start: at, End: at, Text: name + " = " + kind + "(\"" + name + "\")\n"}},
	}, true
}

// reasonKindOf is how a file uses a name: "failure" inside ctx.fail(name),
// "refusal" as the first argument of refuse(name, ...), "" otherwise.
func (ws *Workspace) reasonKindOf(file, name string) string {
	idx, ok := ws.Index(file)
	if !ok || idx.File == nil {
		return ""
	}

	kind := ""

	syntax.Walk(idx.File, func(node syntax.Node) bool {
		if node == nil || kind != "" {
			return false
		}

		call, isCall := node.(*syntax.CallExpr)
		if !isCall || len(call.Args) == 0 {
			return true
		}

		arg, isIdent := call.Args[0].(*syntax.Ident)
		if !isIdent || arg.Name != name {
			return true
		}

		switch callee := call.Fn.(type) {
		case *syntax.DotExpr:
			if base, isBase := callee.X.(*syntax.Ident); isBase && base.Name == "ctx" && callee.Name.Name == "fail" {
				kind = kindFailure
			}
		case *syntax.Ident:
			if callee.Name == "refuse" {
				kind = kindRefusal
			}
		}

		return kind == ""
	})

	return kind
}

// lastTopLevelAssign is the line of the file's last top-level assignment.
func lastTopLevelAssign(idx *Index) int32 {
	var last int32

	for _, stmt := range idx.File.Stmts {
		if _, isAssign := stmt.(*syntax.AssignStmt); isAssign {
			if _, end := stmt.Span(); end.Line > last {
				last = end.Line
			}
		}
	}

	if last == 0 {
		return 1
	}

	return last
}

// starFiles are the package's Starlark files, sorted.
func (ws *Workspace) starFiles() []string {
	ws.mu.RLock()
	defer ws.mu.RUnlock()

	var out []string

	for name := range ws.texts {
		if strings.HasSuffix(name, ".star") {
			out = append(out, name)
		}
	}

	sort.Strings(out)

	return out
}

// undefinedName reads the name out of a resolver error (`x.star:8:13:
// undefined: nope` or a message mentioning it).
func undefinedName(message string) (string, bool) {
	_, name, found := strings.Cut(message, "undefined: ")
	if !found {
		return "", false
	}

	name, _, _ = strings.Cut(name, " ")
	name = strings.Trim(name, ".,:;")

	return name, name != ""
}

// defaultText is the text a new key starts with: the key's last part,
// humanized, so every language reads something sensible until edited.
func defaultText(key string) string {
	_, last, _ := strings.Cut(key, ".")

	return strings.ToUpper(last[:1]) + strings.ReplaceAll(last[1:], "_", " ")
}

// keyPattern is the pattern of an object key.
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

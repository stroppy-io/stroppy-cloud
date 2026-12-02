package lsp

import (
	"sort"
	"strings"

	"go.starlark.net/syntax"
)

// Snippets are the skeletons of the language: every builtin a package is
// made of, with its parameters as tab stops. Auto-imports offer the names a
// dependency exports that the file has not loaded yet, and insert the load
// with the name.

// snippet is a completion that inserts a template.
type snippet struct {
	label  string
	sort   string
	detail string
	body   string
}

// snippets is the skeleton list, by label.
func snippets() []snippet {
	return []snippet{
		{
			"test", "!test", "The test: inputs, steps, measures, alerts, the entry point",
			"${1:name} = test(\"${2:key}\",\n    inputs = [${3}],\n    stand = ${4:stand},\n    steps = [${5}],\n" +
				"    measures = [${6}],\n    alerts = [${7}],\n    files = [${8}],\n    failures = [${9}],\n" +
				"    refusals = [${10}],\n    run = ${11:run},\n",
		},
		{
			"step", "!step", "A step of the run: progress, ETA, the window of results",
			"${1:s_name} = step(\"${2:key}\"${3:, expected = ${4:minutes(20)}})",
		},
		{
			"measure", "!measure", "A measure: a live series and a result",
			"${1:name} = measure(\"${2:key}\", unit = \"${3:none}\", better = \"${4:higher}\")",
		},
		{
			"alert", "!alert", "An alert: a check of a series during the run",
			"${1:name} = alert(\"${2:key}\", ${3:query}, ${4:threshold})",
		},
		{
			"file", "!file", "A file of the run: a report, a config",
			"${1:name} = file(\"${2:key}\", kind = \"${3:json}\")",
		},
		{
			"failure", "!failure", "A declared reason of a test failure",
			"${1:name} = failure(\"${2:key}\"${3:, params = [\"${4:error}\"]})",
		},
		{
			"refusal", "!refusal", "A declared reason of a refused launch",
			"${1:name} = refusal(\"${2:key}\"${3:, params = [\"${4:need_gb}\"]})",
		},
		{
			"input.int", "!input.int", "An integer input of the launch form",
			"${1:name} = input.int(\"${2:key}\", min = ${3:0}, max = ${4:100}, default = ${5:10})",
		},
		{
			"input.string", "!input.string", "A string input of the launch form",
			"${1:name} = input.string(\"${2:key}\"${3:, default = \"${4}\"})",
		},
		{
			"input.bool", "!input.bool", "A boolean input of the launch form",
			"${1:name} = input.bool(\"${2:key}\", default = ${3:False})",
		},
		{
			"input.float", "!input.float", "A float input of the launch form",
			"${1:name} = input.float(\"${2:key}\", min = ${3:0.0}, max = ${4:1.0}, default = ${5:0.5})",
		},
		{
			"input.dict", "!input.dict", "A dictionary input of the launch form",
			"${1:name} = input.dict(\"${2:key}\")",
		},
		{
			"input.list", "!input.list", "A list input of the launch form",
			"${1:name} = input.list(\"${2:key}\")",
		},
		{
			"def run", "!def run", "The body of the test: only actions",
			"def run(ctx, i, st):\n    ${1:pass}",
		},
		{
			"def stand", "!def stand", "Declares machines, services and resources",
			"def stand(i, env):\n    ${1:pass}",
		},
		{
			"def can_start", "!def can_start", "Refuses the launch on bound hardware",
			"def can_start(i, st):\n    ${1:pass}",
		},
	}
}

// snippetItems are the skeletons as completion items.
func snippetItems() []CompletionItem {
	list := snippets()

	out := make([]CompletionItem, 0, len(list))
	for _, s := range list {
		out = append(out, CompletionItem{
			Label: s.label, Kind: KindFunction, Detail: s.detail, Snippet: s.body, SortText: s.sort,
		})
	}

	return out
}

// Import is a name a dependency exports, with the load that brings it.
type Import struct {
	// Module is the load's address as written: stroppy/std@v0/stroppy.star.
	Module string
	// Name is the exported name.
	Name string
	// Doc is the name's documentation (the symbol's description).
	Doc string
}

// AutoImports are the exports of the closure's dependencies that the file
// has not loaded yet: choosing one inserts `load("module", "name")` with the
// name. The package's own exports come first, then std's and the rest in
// address order.
func (ws *Workspace) AutoImports(file string) []CompletionItem {
	idx, ok := ws.Index(file)
	if !ok {
		return nil
	}

	loaded := map[string]bool{}
	for _, sym := range idx.Loadeds() {
		loaded[sym.Remote] = true
	}

	var out []CompletionItem

	for _, exp := range ws.closureExports() {
		_, here := idx.Lookup(exp.Name)
		if loaded[exp.Name] || here {
			continue
		}

		out = append(out, CompletionItem{
			Label: exp.Name, Kind: KindLoaded, Detail: exp.Module, Doc: exp.Doc, SortText: "~" + exp.Name,
			Import: &Import{Module: exp.Module, Name: exp.Name},
		})
	}

	return out
}

// LoadEdit is the edit that loads a name from a module at the top of a file,
// after its last load statement.
func (ws *Workspace) LoadEdit(file, module, name string) (Edit, bool) {
	idx, ok := ws.Index(file)
	if !ok {
		return Edit{}, false
	}

	line := int32(1)

	for _, stmt := range idx.File.Stmts {
		load, isLoad := stmt.(*syntax.LoadStmt)
		if !isLoad {
			continue
		}

		if end, _ := load.Span(); end.Line+1 > line {
			line = end.Line + 1
		}
	}

	if line == 1 && len(idx.File.Stmts) > 0 {
		// No load yet: before the first statement.
		start, _ := idx.File.Stmts[0].Span()
		line = start.Line
	}

	at := syntax.Position{Line: line, Col: 1}

	return Edit{File: file, Start: at, End: at, Text: "load(\"" + module + "\", \"" + name + "\")\n"}, true
}

// closureExports are the top-level names every module of the closure
// exports, the package first.
func (ws *Workspace) closureExports() []Import {
	ws.mu.RLock()

	texts := make(map[string]string, len(ws.texts)+len(ws.deps))
	for name, text := range ws.texts {
		texts[ws.pkg.String()+"/"+name] = text
	}

	addresses := make([]string, 0, len(ws.deps))
	for addr, module := range ws.deps {
		addresses = append(addresses, addr)
		for name, file := range module.Files {
			texts[addr+"/"+name] = string(file.Content)
		}
	}

	ws.mu.RUnlock()

	sort.Strings(addresses)
	order := append([]string{ws.pkg.String()}, addresses...)

	var out []Import

	for _, addr := range order {
		if addr == ws.pkg.String() {
			out = append(out, exportsOf(ws.table, addr, texts, true)...)

			continue
		}

		out = append(out, exportsOf(ws.table, addr, texts, false)...)
	}

	return out
}

// exportsOf are the top-level names of a module's Starlark files.
func exportsOf(table *ABI, addr string, texts map[string]string, own bool) []Import {
	var out []Import

	for path, text := range texts {
		if !strings.HasPrefix(path, addr+"/") || !strings.HasSuffix(path, ".star") {
			continue
		}

		idx := Parse(table, path, text)
		if idx.File == nil {
			continue
		}

		for _, sym := range idx.Syms {
			if sym.Kind == KindLoaded || strings.HasPrefix(sym.Name, "_") {
				continue
			}

			module := strings.TrimPrefix(path, "/")
			out = append(out, Import{Module: module, Name: sym.Name, Doc: describe(sym).Detail})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}

		return out[i].Name < out[j].Name
	})

	_ = own

	return out
}

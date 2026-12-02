package lsp

import (
	"sort"
	"strings"

	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// CompletionItem is one completion: the text to insert, what it is and
// its documentation.
type CompletionItem struct {
	Label  string
	Kind   SymbolKind
	Detail string
	Doc    string
	// Snippet is a template to insert (LSP snippet syntax) instead of the label.
	Snippet string
	// SortText orders the item ahead of plain matches ("" = by label).
	SortText string
	// Import is the load an auto-import inserts with the name.
	Import *Import
}

// Complete is what fits at the position: the parameters of the ABI call
// the cursor is in (by type, default and text), the members of a record
// after a dot, or the names in scope at top level.
func (ws *Workspace) Complete(name string, pos syntax.Position) []CompletionItem {
	items, topLevel := ws.completeAt(name, pos)
	if !topLevel {
		return items
	}

	return append(items, append(snippetItems(), ws.AutoImports(name)...)...)
}

// completeAt is what fits the call or the dot at the position; topLevel is
// true at the top level of a file, where the skeletons and the auto-imports
// belong too.
func (ws *Workspace) completeAt(name string, pos syntax.Position) ([]CompletionItem, bool) {
	idx, ok := ws.Index(name)
	if !ok || idx.File == nil {
		return nil, false
	}

	if dot, isMember := idx.dotAt(pos); isMember {
		return ws.members(idx, dot), false
	}

	if call, param, inCall := ws.callAt(idx, pos); inCall {
		if builtin, found := ws.table.Builtin(callName(call)); found {
			return ws.callItems(idx, builtin, call, param), false
		}
	}

	return ws.scopeItems(idx), true
}

// callItems are the keyword parameters the call has not given yet, and
// for a parameter whose type is an object, the names in scope that hold
// one (or a function for a callable, anything for any).
func (ws *Workspace) callItems(idx *Index, builtin *abi.Builtin, call *syntax.CallExpr, param int) []CompletionItem {
	items := ws.valueItems(idx, builtin, param)
	given := givenKeywords(call)
	positional := positionalCount(call)

	for i, param := range builtin.Params {
		if param.Variadic || param.KwArgs || given[param.Name] || i < positional {
			continue
		}

		items = append(items, CompletionItem{
			Label: param.Name + "=", Kind: KindValue, Detail: param.Render(), Doc: param.Doc,
		})
	}

	return items
}

// valueItems are the names in scope that fit the parameter at param: an
// object of the parameter's type (a list's element for list parameters),
// a function for a callable, anything for any; nil when the parameter is
// a plain scalar (a literal is typed, not completed) or unknown.
func (ws *Workspace) valueItems(idx *Index, builtin *abi.Builtin, param int) []CompletionItem {
	if param < 0 || param >= len(builtin.Params) {
		return nil
	}

	want, ok := wantedType(builtin.Params[param].Type)
	if !ok {
		return nil
	}

	var items []CompletionItem

	for _, sym := range idx.Syms {
		if sym.Kind == KindObject && sym.Type == want || sym.Kind == KindFunction && want == string(KindFunction) {
			items = append(items, describe(sym))
		}
	}

	return items
}

// wantedType is what a parameter accepts as a completion: the object type
// it takes (a list's element for list parameters) or the marker for any
// callable; nothing for a plain scalar (typed, not completed).
func wantedType(typ *abi.Type) (string, bool) {
	if typ.Kind == abi.KList && typ.Elem != nil {
		typ = typ.Elem
	}

	switch typ.Kind {
	case abi.KRef:
		return typ.Ref, true
	case abi.KCallable, abi.KFn:
		return string(KindFunction), true
	case abi.KUnion:
		for _, member := range typ.Elems {
			if member.Kind == abi.KRef {
				return member.Ref, true
			}
		}
	default:
		return "", false
	}

	return "", false
}

// describe is a symbol as a completion item.
func describe(sym *Symbol) CompletionItem {
	detail := sym.Type
	if sym.Kind == KindFunction {
		detail = "function"
	}

	return CompletionItem{Label: sym.Name, Kind: sym.Kind, Detail: detail}
}

// givenKeywords are the keyword names a call already passes.
func givenKeywords(call *syntax.CallExpr) map[string]bool {
	out := map[string]bool{}

	for _, arg := range call.Args {
		if kw, isKw := arg.(*syntax.BinaryExpr); isKw && kw.Op == syntax.EQ {
			if key, isIdent := kw.X.(*syntax.Ident); isIdent {
				out[key.Name] = true
			}
		}
	}

	return out
}

// members are what follows a dot: an ABI record's builtins (`input.`
// → int, float...), a dependency record's top-level names (`stroppy.`),
// the test's inputs (`i.`), its stand's keys (`st.`), env's fields.
func (ws *Workspace) members(idx *Index, dot *syntax.DotExpr) []CompletionItem {
	base, isIdent := dot.X.(*syntax.Ident)
	if !isIdent {
		return nil
	}

	switch base.Name {
	case "i":
		return inputMembers(idx)
	case "st":
		return standMembers(idx)
	case "env":
		return recordMembers(ws.table, "env")
	}

	sym, found := idx.Lookup(base.Name)
	if !found || sym.Kind != KindLoaded {
		return builtinMembers(ws.table, base.Name)
	}

	if strings.HasPrefix(sym.Type, "@") {
		return builtinMembers(ws.table, sym.Remote)
	}

	return ws.dependencyMembers(sym)
}

// builtinMembers are the ABI builtins under a record root (`input` →
// `input.int`...), the root's own name stripped.
func builtinMembers(table *ABI, root string) []CompletionItem {
	names := table.recordNames(root)
	items := make([]CompletionItem, 0, len(names))

	for _, name := range table.recordNames(root) {
		builtin, _ := table.Builtin(name)
		items = append(items, CompletionItem{
			Label: strings.TrimPrefix(name, root+"."), Kind: KindValue, Detail: builtin.Signature(), Doc: builtin.Doc,
		})
	}

	return items
}

// dependencyMembers are a dependency module's top-level names.
func (ws *Workspace) dependencyMembers(sym *Symbol) []CompletionItem {
	target, loads := ws.target("", sym)
	if !loads {
		return nil
	}

	def, ok := ws.exportedDefinition(target, sym.Remote)
	if !ok {
		return nil
	}

	src := ws.depText(def.File)
	if src == "" {
		src = ws.Text(def.File)
	}

	dep := Parse(ws.table, def.File, src)

	// A module record (`stroppy = struct(release = ..., ...)`) offers its
	// fields; any other module its top-level names.
	if record, isStruct := structRecord(dep, sym.Remote); isStruct {
		return structMembers(record)
	}

	items := make([]CompletionItem, 0, len(dep.Syms))
	for _, member := range dep.Syms {
		items = append(items, describe(member))
	}

	return items
}

// structRecord is the struct(...) call a dependency's name holds.
func structRecord(dep *Index, remote string) (*syntax.CallExpr, bool) {
	record, found := dep.Lookup(remote)
	if !found || record.Constructor == nil || callName(record.Constructor) != "struct" {
		return nil, false
	}

	return record.Constructor, true
}

// structMembers are a struct(...) call's keyword names.
func structMembers(call *syntax.CallExpr) []CompletionItem {
	var items []CompletionItem

	for _, arg := range call.Args {
		if kw, isKw := arg.(*syntax.BinaryExpr); isKw && kw.Op == syntax.EQ {
			if key, isIdent := kw.X.(*syntax.Ident); isIdent {
				items = append(items, CompletionItem{Label: key.Name, Kind: KindValue})
			}
		}
	}

	return items
}

// inputMembers are the test's input keys: the first string arguments of
// the `input.*` constructors of the file, in source order.
func inputMembers(idx *Index) []CompletionItem {
	items := make([]CompletionItem, 0, len(idx.Syms))

	for _, sym := range idx.Syms {
		if sym.Kind == KindObject && sym.Type == "input" {
			items = append(items, CompletionItem{Label: objectKey(sym), Kind: KindObject, Detail: "input"})
		}
	}

	return items
}

// standMembers are the stand's keys: the role, service and job keys
// constructed anywhere in the file (the stand function's body).
func standMembers(idx *Index) []CompletionItem {
	items := make([]CompletionItem, 0, len(idx.Syms))
	seen := map[string]bool{}

	syntax.Walk(idx.File, func(node syntax.Node) bool {
		call, isCall := node.(*syntax.CallExpr)
		if !isCall {
			return true
		}

		key := firstString(call)
		if seen[key] || key == "" {
			return true
		}

		switch callName(call) {
		case "role", "service", "job":
			seen[key] = true
			items = append(items, CompletionItem{Label: key, Kind: KindObject, Detail: callName(call)})
		}

		return true
	})

	return items
}

// firstString is a call's first string argument ("" when none).
func firstString(call *syntax.CallExpr) string {
	if len(call.Args) == 0 {
		return ""
	}

	if lit, ok := call.Args[0].(*syntax.Literal); ok {
		if s, isString := lit.Value.(string); isString {
			return s
		}
	}

	return ""
}

// recordMembers are an ABI object type's attributes.
func recordMembers(table *ABI, typeName string) []CompletionItem {
	typ, ok := table.ObjectType(typeName)
	if !ok {
		return nil
	}

	items := make([]CompletionItem, 0, len(typ.Attrs))
	for _, attr := range typ.Attrs {
		items = append(items, CompletionItem{
			Label: attr.Name, Kind: KindValue, Detail: attr.Type.String(), Doc: attr.Doc,
		})
	}

	return items
}

// scopeItems are the names in scope at top level: the file's symbols and
// the ABI builtins, by name.
func (ws *Workspace) scopeItems(idx *Index) []CompletionItem {
	items := make([]CompletionItem, 0, len(idx.Syms)+len(ws.table.builtins))

	for _, sym := range idx.Syms {
		items = append(items, describe(sym))
	}

	for _, name := range ws.table.builtinNames() {
		builtin, _ := ws.table.Builtin(name)
		items = append(items, CompletionItem{Label: name, Kind: KindValue, Detail: builtin.Signature(), Doc: builtin.Doc})
	}

	sort.Slice(items, func(i, j int) bool { return items[i].Label < items[j].Label })

	return items
}

package lsp

import (
	"fmt"
	"strings"

	"go.starlark.net/syntax"
)

// Hover is documented information at a position, as markdown.
type Hover struct {
	Contents string
	// Pos and End are the range the hover is attached to.
	Pos, End syntax.Position
}

// Hover documents the name at pos: an ABI builtin by its signature and
// text, an object by its type, key and constructor, a function by its
// signature, a call argument by its parameter, a record member by the ABI.
func (ws *Workspace) Hover(name string, pos syntax.Position) (Hover, bool) {
	idx, ok := ws.Index(name)
	if !ok || idx.File == nil {
		return Hover{}, false
	}

	// A member access `x.name`: the name is the DotExpr's own node.
	if dot, isMember := idx.dotAt(pos); isMember {
		if hover, found := builtinHover(ws.table, dotName(dot), dot.Name.NamePos, dot.Name.Name); found {
			return hover, true
		}

		if hover, found := ws.memberHover(idx, dot); found {
			return hover, true
		}
	}

	if node, isIdent := idx.At(pos).(*syntax.Ident); isIdent {
		if hover, found := ws.identHover(idx, node); found {
			return hover, true
		}
	}

	return ws.argumentHover(idx, pos)
}

// identHover documents an identifier: a top-level symbol or its use.
func (ws *Workspace) identHover(idx *Index, ident *syntax.Ident) (Hover, bool) {
	sym, found := idx.Lookup(ident.Name)
	if !found || sym.Def != ident && !isReference(idx, sym, ident) {
		return Hover{}, false
	}

	switch sym.Kind {
	case KindLoaded:
		return ws.loadedHover(sym, ident)
	case KindObject:
		return ws.objectHover(sym, ident), true
	case KindFunction:
		return functionHover(idx, sym, ident), true
	default:
		return valueHover(sym, ident), true
	}
}

// isReference reports whether the identifier is a use of the symbol.
func isReference(idx *Index, sym *Symbol, ident *syntax.Ident) bool {
	for _, ref := range idx.References(sym) {
		if ref == ident.NamePos {
			return true
		}
	}

	return false
}

// argumentHover documents a call argument under the cursor by the
// builtin parameter it fills.
func (ws *Workspace) argumentHover(idx *Index, pos syntax.Position) (Hover, bool) {
	call, param, ok := ws.callAt(idx, pos)
	if !ok {
		return Hover{}, false
	}

	// The position may sit in a call without filling an argument (on the
	// callee's name, between arguments): no parameter then.
	builtin, found := ws.table.Builtin(callName(call))
	if !found || param < 0 || param >= len(builtin.Params) {
		return Hover{}, false
	}

	p := builtin.Params[param]

	return Hover{
		Contents: fmt.Sprintf("```starlark\n%s\n```\n%s", p.Render(), p.Doc),
		Pos:      pos, End: pos,
	}, true
}

// callAt is the innermost call around a position and the index of its
// parameter the position's argument fills: by keyword name, else by the
// position among the call's positional arguments.
func (ws *Workspace) callAt(idx *Index, pos syntax.Position) (*syntax.CallExpr, int, bool) {
	var call *syntax.CallExpr

	syntax.Walk(idx.File, func(node syntax.Node) bool {
		if candidate, isCall := node.(*syntax.CallExpr); isCall {
			start, end := candidate.Span()
			if covers(start, end, pos) {
				call = candidate
			}
		}

		return true
	})

	if call == nil {
		return nil, 0, false
	}

	return call, ws.paramIndex(call, pos), true
}

// paramIndex is the parameter an argument at pos fills: a keyword's own
// index in the builtin when the argument is `name = value`, else the
// argument's position among the positionals. -1 when pos is outside the
// arguments (the callee).
func (ws *Workspace) paramIndex(call *syntax.CallExpr, pos syntax.Position) int {
	position := 0

	for _, arg := range call.Args {
		if kw, isKw := arg.(*syntax.BinaryExpr); isKw && kw.Op == syntax.EQ {
			if key, isIdent := kw.X.(*syntax.Ident); isIdent {
				start, end := kw.Span()
				if covers(start, end, pos) {
					return ws.keywordIndex(call, key.Name)
				}

				continue
			}
		}

		start, end := arg.Span()
		if covers(start, end, pos) {
			return position
		}

		position++
	}

	return -1
}

// keywordIndex is a keyword argument's parameter index in its builtin:
// the keyword's position among the builtin's parameters, or -1 for a
// builtin without that parameter.
func (ws *Workspace) keywordIndex(call *syntax.CallExpr, keyword string) int {
	builtin, ok := ws.table.Builtin(callName(call))
	if !ok {
		return -1
	}

	for i := range builtin.Params {
		if builtin.Params[i].Name == keyword {
			return i
		}
	}

	return -1
}

// loadedHover documents a loaded name: an ABI builtin by its signature
// and text, a dependency's symbol by its own object or function hover.
func (ws *Workspace) loadedHover(sym *Symbol, ident *syntax.Ident) (Hover, bool) {
	if strings.HasPrefix(sym.Type, "@") {
		return builtinHover(ws.table, sym.Remote, ident.NamePos, ident.Name)
	}

	target, loads := ws.target("", sym)
	if !loads {
		return Hover{}, false
	}

	def, ok := ws.exportedDefinition(target, sym.Remote)
	if !ok {
		return Hover{}, false
	}

	src := ws.Text(def.File)
	if src == "" {
		src = ws.depText(def.File)
	}

	dep := Parse(ws.table, def.File, src)

	remote, found := dep.Lookup(sym.Remote)
	if !found {
		return Hover{}, false
	}

	if remote.Kind == KindObject {
		return ws.objectHover(remote, ident), true
	}

	return functionHover(dep, remote, ident), true
}

// builtinHover is an ABI builtin's signature and text.
func builtinHover(table *ABI, name string, atPos syntax.Position, word string) (Hover, bool) {
	builtin, ok := table.Builtin(name)
	if !ok {
		return Hover{}, false
	}

	return Hover{
		Contents: fmt.Sprintf("```starlark\n%s\n```\n%s", builtin.Signature(), builtin.Doc),
		Pos:      atPos, End: posAfter(atPos, word),
	}, true
}

// objectHover documents an object made by a constructor: its type, its
// key and the constructor's signature.
func (ws *Workspace) objectHover(sym *Symbol, ident *syntax.Ident) Hover {
	text := fmt.Sprintf("**%s** %#q", sym.Type, objectKey(sym))

	if builtin, ok := ws.table.Builtin(callName(sym.Constructor)); ok {
		text += "\n\n```starlark\n" + builtin.Signature() + "\n```"
	}

	return Hover{Contents: text, Pos: ident.NamePos, End: posAfter(ident.NamePos, ident.Name)}
}

// objectKey is the object's key: its constructor's first string argument.
func objectKey(sym *Symbol) string {
	if sym.Constructor == nil || len(sym.Constructor.Args) == 0 {
		return ""
	}

	if lit, ok := sym.Constructor.Args[0].(*syntax.Literal); ok {
		if key, isString := lit.Value.(string); isString {
			return key
		}
	}

	return "?"
}

// functionHover is a def's signature.
func functionHover(idx *Index, sym *Symbol, ident *syntax.Ident) Hover {
	def := idx.function(sym.Name)
	if def == nil {
		return valueHover(sym, ident)
	}

	params := make([]string, 0, len(def.Params))
	for _, param := range def.Params {
		switch named := param.(type) {
		case *syntax.Ident:
			params = append(params, named.Name)
		case *syntax.BinaryExpr:
			if param, isIdent := named.X.(*syntax.Ident); isIdent {
				params = append(params, param.Name+"=...")
			}
		}
	}

	return Hover{
		Contents: fmt.Sprintf("```starlark\ndef %s(%s)\n```", sym.Name, strings.Join(params, ", ")),
		Pos:      ident.NamePos, End: posAfter(ident.NamePos, ident.Name),
	}
}

// valueHover is a plain top-level value.
func valueHover(sym *Symbol, ident *syntax.Ident) Hover {
	return Hover{Contents: fmt.Sprintf("%#q", sym.Name), Pos: ident.NamePos, End: posAfter(ident.NamePos, ident.Name)}
}

// memberHover documents a dependency record's member (`stroppy.release`):
// the member's own hover in the dependency's source.
func (ws *Workspace) memberHover(idx *Index, dot *syntax.DotExpr) (Hover, bool) {
	base, isIdent := dot.X.(*syntax.Ident)
	if !isIdent {
		return Hover{}, false
	}

	sym, found := idx.Lookup(base.Name)
	if !found || sym.Kind != KindLoaded || strings.HasPrefix(sym.Type, "@") {
		return Hover{}, false
	}

	target, loads := ws.target("", sym)
	if !loads {
		return Hover{}, false
	}

	def, ok := ws.exportedDefinition(target, dot.Name.Name)
	if !ok {
		return Hover{}, false
	}

	src := ws.Text(def.File)
	if src == "" {
		src = ws.depText(def.File)
	}

	dep := Parse(ws.table, def.File, src)

	member, found := dep.Lookup(dot.Name.Name)
	if !found {
		return Hover{}, false
	}

	hover := valueHover(member, dot.Name)
	if member.Kind == KindObject {
		hover = ws.objectHover(member, dot.Name)
	}

	if member.Kind == KindFunction {
		hover = functionHover(dep, member, dot.Name)
	}

	hover.Pos, hover.End = dot.Name.NamePos, posAfter(dot.Name.NamePos, dot.Name.Name)

	return hover, true
}

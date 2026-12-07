// Package lsp is the language server of the package platform (§18): the
// same parser that executes the code (go.starlark.net/syntax and its
// resolver) drives every feature, so the editor and the host never
// disagree about the dialect. Types and documentation come from the ABI
// descriptors (pack/abi), nothing is written twice.
package lsp

import (
	"go.starlark.net/resolve"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
)

// SymbolKind is what a top-level binding holds.
type SymbolKind string

// Symbol kinds.
const (
	// KindObject: a value made by an ABI constructor (step, measure...).
	KindObject SymbolKind = "object"
	// KindFunction: a def at the top level.
	KindFunction SymbolKind = "function"
	// KindLoaded: a name bound by load().
	KindLoaded SymbolKind = "loaded"
	// KindValue: any other top-level assignment.
	KindValue SymbolKind = "value"
)

// Symbol is a top-level binding of a file.
type Symbol struct {
	Name string
	Kind SymbolKind
	// Type is the object type name (abi.TStep...) for KindObject, the
	// loaded module for KindLoaded, "" otherwise.
	Type string
	// Def is the identifier that binds the name; Pos its position.
	Def  *syntax.Ident
	Pos  syntax.Position
	Bind *resolve.Binding
	// Constructor is the call that made an object (KindObject): its first
	// argument is the object's key.
	Constructor *syntax.CallExpr
	// For KindLoaded: Load is its load statement, LoadIndex the symbol's
	// index into the statement's To and From lists, Remote the name in the
	// loaded module, Type the module as written in the load.
	Load      *syntax.LoadStmt
	LoadIndex int
	Remote    string
}

// moduleName is a load statement's module string.
func moduleName(load *syntax.LoadStmt) string {
	if module, isString := load.Module.Value.(string); isString {
		return module
	}

	return ""
}

// Index is one file's analysis: its syntax, its top-level symbols and the
// resolver's bindings behind them.
type Index struct {
	Path string
	// File is nil when Err is set.
	File *syntax.File
	Err  error
	Syms []*Symbol
	// Loads are the load statements in source order.
	Loads  []*syntax.LoadStmt
	byName map[string]*Symbol
}

// bindingOf reads an identifier's resolver binding.
func bindingOf(ident *syntax.Ident) (*resolve.Binding, bool) {
	switch bound := ident.Binding.(type) {
	case *resolve.Binding:
		return bound, bound != nil
	default:
		return nil, false
	}
}

// Parse analyses a file with the platform's dialect, comments retained
// for the editor. A syntax error is the Index's Err (the caller shows it;
// the rest is empty).
func Parse(table *ABI, path, src string) *Index {
	idx := &Index{Path: path, byName: map[string]*Symbol{}}

	tree, err := check.Dialect().Parse(path, src, syntax.RetainComments)
	if err != nil {
		idx.Err = err

		return idx
	}

	// A resolve error (an undefined name) is a diagnostic, not a reason to
	// drop the analysis: the resolver binds every name it could.
	idx.Err = resolve.File(tree, table.IsPredeclared, starlark.Universe.Has)

	idx.File = tree
	idx.collect(table)

	return idx
}

// collect gathers the top-level symbols and the loads.
func (idx *Index) collect(table *ABI) {
	for _, stmt := range idx.File.Stmts {
		switch node := stmt.(type) {
		case *syntax.AssignStmt:
			for _, target := range assignTargets(node.LHS) {
				idx.add(target, node.RHS, table)
			}
		case *syntax.DefStmt:
			idx.add(node.Name, nil, table)
		case *syntax.LoadStmt:
			idx.Loads = append(idx.Loads, node)

			for i, to := range node.To {
				sym := idx.add(to, nil, table)
				if sym == nil {
					continue
				}

				sym.Kind, sym.Load, sym.LoadIndex, sym.Remote = KindLoaded, node, i, node.From[i].Name
				sym.Type = moduleName(node)
			}
		}
	}
}

// assignTargets are the identifiers an assignment binds: one, or a tuple.
func assignTargets(lhs syntax.Expr) []*syntax.Ident {
	switch target := lhs.(type) {
	case *syntax.Ident:
		return []*syntax.Ident{target}
	case *syntax.TupleExpr:
		out := make([]*syntax.Ident, 0, len(target.List))

		for _, item := range target.List {
			out = append(out, assignTargets(item)...)
		}

		return out
	}

	return nil
}

// add records one top-level binding; nil when the resolver bound nothing.
func (idx *Index) add(ident *syntax.Ident, value syntax.Expr, table *ABI) *Symbol {
	bound, ok := bindingOf(ident)
	if !ok {
		return nil
	}

	sym := &Symbol{Name: ident.Name, Def: ident, Pos: ident.NamePos, Bind: bound, Kind: KindValue}

	if value == nil {
		sym.Kind = KindFunction
	}

	switch made := value.(type) {
	case *syntax.CallExpr:
		if sym.Type = table.ConstructorType(callName(made)); sym.Type != "" {
			sym.Kind, sym.Constructor = KindObject, made
		}
	case *syntax.LambdaExpr:
		sym.Kind = KindFunction
	}

	idx.Syms = append(idx.Syms, sym)
	idx.byName[sym.Name] = sym

	return sym
}

// Lookup is the top-level symbol by name.
func (idx *Index) Lookup(name string) (*Symbol, bool) {
	sym, ok := idx.byName[name]

	return sym, ok
}

// function is the def statement of a top-level function by name; nil
// when the name is not a def.
func (idx *Index) function(name string) *syntax.DefStmt {
	if idx.File == nil {
		return nil
	}

	for _, stmt := range idx.File.Stmts {
		if def, isDef := stmt.(*syntax.DefStmt); isDef && def.Name.Name == name {
			return def
		}
	}

	return nil
}

// Loadeds are the file's load-bound symbols in source order.
func (idx *Index) Loadeds() []*Symbol {
	var out []*Symbol

	for _, sym := range idx.Syms {
		if sym.Kind == KindLoaded {
			out = append(out, sym)
		}
	}

	return out
}

// References are the identifiers in this file bound to the symbol, its
// definition excluded.
func (idx *Index) References(sym *Symbol) []syntax.Position {
	var out []syntax.Position

	syntax.Walk(idx.File, func(node syntax.Node) bool {
		ident, isIdent := node.(*syntax.Ident)
		if !isIdent || ident == sym.Def {
			return true
		}

		// Inside a function the use binds to a free binding whose First is the
		// same definition: both are references.
		if bound, ok := bindingOf(ident); ok && (bound == sym.Bind || bound.First == sym.Def) {
			out = append(out, ident.NamePos)
		}

		return true
	})

	return out
}

// At is the innermost node at a position (nil when the file is empty
// there).
func (idx *Index) At(pos syntax.Position) syntax.Node {
	if idx.File == nil {
		return nil
	}

	var best syntax.Node

	syntax.Walk(idx.File, func(node syntax.Node) bool {
		if node == nil {
			return false
		}

		start, end := node.Span()
		if !covers(start, end, pos) {
			return false
		}

		best = node

		return true
	})

	return best
}

// dotAt is the member access whose name sits at pos (`x.name` with the
// cursor on name); false elsewhere.
func (idx *Index) dotAt(pos syntax.Position) (*syntax.DotExpr, bool) {
	var found *syntax.DotExpr

	syntax.Walk(idx.File, func(node syntax.Node) bool {
		if dot, isDot := node.(*syntax.DotExpr); isDot && samePlace(dot.Name.NamePos, pos) {
			found = dot
		}

		return true
	})

	return found, found != nil
}

// samePlace reports whether two positions name the same line and column.
func samePlace(a, b syntax.Position) bool { return a.Line == b.Line && a.Col == b.Col }

// covers reports whether a position lies within [start, end].
func covers(start, end, pos syntax.Position) bool {
	return !before(pos, start) && before(pos, end)
}

// before reports whether a is before b (lines, then columns).
func before(a, b syntax.Position) bool {
	if a.Line != b.Line {
		return a.Line < b.Line
	}

	return a.Col < b.Col
}

// callName is a call's callee as written: `step`, `input.int`, `ctx.wait.tcp`.
func callName(call *syntax.CallExpr) string {
	switch fn := call.Fn.(type) {
	case *syntax.Ident:
		return fn.Name
	case *syntax.DotExpr:
		return dotName(fn)
	}

	return ""
}

func dotName(dot *syntax.DotExpr) string {
	switch base := dot.X.(type) {
	case *syntax.Ident:
		return base.Name + "." + dot.Name.Name
	case *syntax.DotExpr:
		return dotName(base) + "." + dot.Name.Name
	}

	return ""
}

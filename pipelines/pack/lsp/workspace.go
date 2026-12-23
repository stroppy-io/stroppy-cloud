package lsp

import (
	"math"
	"path"
	"strings"
	"sync"
	"unicode/utf8"

	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	packpath "github.com/stroppy-io/stroppy-cloud/pipelines/pack/path"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Location is a place in a file of the workspace: the package-relative
// path of a package file, or owner/name@vN/path.star of a dependency's.
type Location struct {
	File string
	Pos  syntax.Position
}

// Edit is a text replacement in a package file.
type Edit struct {
	File  string
	Start syntax.Position
	End   syntax.Position
	Text  string
}

// Workspace is the editor's view: the package's files (editable, kept
// in memory as the client holds them) over the read-only closure of its
// dependencies. Loads resolve through it, so a definition jump reaches a
// dependency's source.
type Workspace struct {
	pkg   version.Module
	deps  host.Closure
	table *ABI
	// mu guards files and texts: the protocol runs requests in parallel
	// (its async handler), an edit is one writer among many readers.
	mu    sync.RWMutex
	files map[string]*Index
	texts map[string]string
	// parsed are the dependency files parsed on demand (workspace symbols).
	parsed map[string]*Index
	// stubs are the core modules' rendered stubs, by module.
	stubs map[string]Stub
	// Limits bound the live checks; zero means the host's defaults.
	Limits host.Limits
	// LogsQL validates the logs queries of the live checks (nil: every one
	// is reported as unchecked).
	LogsQL check.LogsQL
}

// Open builds the workspace over a resolved closure: the files named in
// texts are the editable package files, the rest of the closure is
// read-only.
func Open(table *ABI, pkg version.Module, closure host.Closure, texts map[string]string) *Workspace {
	space := &Workspace{pkg: pkg, deps: closure, table: table, files: map[string]*Index{}, texts: map[string]string{}}

	for name, text := range texts {
		space.Set(name, text)
	}

	return space
}

// Set replaces a package file's text (an edit from the client) and
// re-analyses it; only Starlark files are analyzed, the rest is kept as
// the client holds it.
func (space *Workspace) Set(name, text string) {
	space.mu.Lock()
	defer space.mu.Unlock()

	space.texts[name] = text

	if strings.HasSuffix(name, ".star") {
		space.files[name] = Parse(space.table, name, text)
	}
}

// Index is a package file's analysis.
func (space *Workspace) Index(name string) (*Index, bool) {
	space.mu.RLock()
	defer space.mu.RUnlock()

	idx, found := space.files[name]

	return idx, found
}

// Text is a package file's text as the client holds it.
func (space *Workspace) Text(name string) string {
	space.mu.RLock()
	defer space.mu.RUnlock()

	return space.texts[name]
}

// Paths are the package files' paths.
func (space *Workspace) Paths() []string {
	space.mu.RLock()
	defer space.mu.RUnlock()

	out := make([]string, 0, len(space.files))
	for name := range space.files {
		out = append(out, name)
	}

	return out
}

// LineText is a line (1-based) of a file of the workspace: a package file
// as the client holds it, or a dependency's; "" beyond the end.
func (space *Workspace) LineText(file string, line int32) string {
	space.mu.RLock()
	text, own := space.texts[file]
	space.mu.RUnlock()

	if !own {
		// Not a package file: a dependency's, when the name parses as one.
		text = space.depText(file)
	}

	if line <= 0 || text == "" {
		return ""
	}

	lines := strings.Split(text, "\n")
	if int(line) > len(lines) {
		return ""
	}

	return lines[line-1]
}

// LineCount is a package file's number of lines.
func (space *Workspace) LineCount(file string) int {
	return strings.Count(space.Text(file), "\n") + 1
}

// target is the closure file a load statement of a file addresses, as the
// closure names it: a dependency's file (its address), or a file of the
// loading package relative to the loading file. False for a builtin module
// or a name that parses as neither.
func (space *Workspace) target(from string, loaded *Symbol) (string, bool) {
	module := loaded.Type
	if strings.HasPrefix(module, "@") {
		return "", false
	}

	if strings.Contains(module, "@") {
		mod, file, err := version.ParseAddress(module)
		if err != nil {
			return "", false
		}

		return Address{Module: mod, File: file}.String(), true
	}

	local, err := packpath.ParsePath(path.Join(path.Dir(from), module))
	if err != nil {
		return "", false
	}

	return local.String(), true
}

// depText is a dependency file's source ("" when the name is not a
// dependency address or the file is not in the closure).
func (space *Workspace) depText(file string) string {
	addr, err := ParseAddress(file)
	if err != nil {
		return ""
	}

	module, found := space.deps.Get(addr.Module.String())
	if !found {
		return ""
	}

	source, ok := module.Files[addr.File]
	if !ok {
		return ""
	}

	return string(source.Content)
}

// Definition is where the name at pos is bound: in the same file, in
// another package file through a load, in a dependency's source, or for a
// core primitive in its module's stub (abistub.go).
func (space *Workspace) Definition(name string, pos syntax.Position) (Location, bool) {
	idx, ok := space.indexed(name)
	if !ok || idx.File == nil {
		return Location{}, false
	}

	ident, isIdent := idx.At(pos).(*syntax.Ident)
	if !isIdent {
		return Location{}, false
	}

	if dot := dotOf(idx.File, ident); dot != nil {
		return space.fieldDefinition(name, dot)
	}

	bound, isBound := bindingOf(ident)
	if !isBound || bound.First == nil {
		// A name bound without a load: a predeclared primitive's stub.
		return space.primitive(ident.Name)
	}

	// A top-level name (defined or used here): its symbol knows the file.
	if sym, found := idx.Lookup(ident.Name); found && sym.Def == bound.First {
		if sym.Kind != KindLoaded {
			return Location{File: name, Pos: sym.Pos}, true
		}

		if strings.HasPrefix(sym.Type, "@") {
			return space.stubPlace(sym.Type, sym.Remote)
		}

		target, loads := space.target(name, sym)
		if !loads {
			return Location{}, false
		}

		return space.exportedDefinition(target, sym.Remote)
	}

	// A local or a parameter: its own first binding.
	return Location{File: name, Pos: bound.First.NamePos}, true
}

// primitive is a core builtin's or record's def in its module's stub.
func (space *Workspace) primitive(dotted string) (Location, bool) {
	module, found := space.table.ModuleOf(dotted)
	if !found {
		return Location{}, false
	}

	return space.stubPlace(module, dotted)
}

// fieldDefinition is where the field of a dot is bound: a core builtin
// under a record (input.int, ctx.step) in its stub; a field of a struct
// (stroppy.release) at its keyword, jumping on to the name the keyword is
// bound to (std's def release); an attribute of a core object
// (primary.image, db.first) in the object type's stub.
func (space *Workspace) fieldDefinition(name string, dot *syntax.DotExpr) (Location, bool) {
	if def, found := space.primitive(dotName(dot)); found {
		return def, true
	}

	if owner, found := space.owner(name, dot.X); found {
		if def, isField := space.structField(owner, dot.Name.Name); isField {
			return def, true
		}
	}

	object, typed := space.typeOf(name, dot.X)
	if !typed {
		return Location{}, false
	}

	typ, known := space.table.ObjectType(object)
	if !known {
		return Location{}, false
	}

	return space.stubPlace(typ.Module, attrPlace(object, dot.Name.Name))
}

// owner is where the value a dot reads from is bound: a name's binding, a
// nested field's (ctx.wait in ctx.wait.tcp).
func (space *Workspace) owner(name string, expr syntax.Expr) (Location, bool) {
	switch x := expr.(type) {
	case *syntax.Ident:
		return space.Definition(name, x.NamePos)
	case *syntax.DotExpr:
		return space.fieldDefinition(name, x)
	default:
		return Location{}, false
	}
}

// structField is a field's keyword in the struct(...) assigned at a
// binding; a keyword bound to a name jumps on to that name's definition.
func (space *Workspace) structField(binding Location, field string) (Location, bool) {
	idx, ok := space.indexed(binding.File)
	if !ok || idx.File == nil {
		return Location{}, false
	}

	call, isCall := assignedAt(idx.File, binding.Pos).(*syntax.CallExpr)
	if !isCall || callName(call) != "struct" {
		return Location{}, false
	}

	for _, arg := range call.Args {
		kwarg, isKwarg := arg.(*syntax.BinaryExpr)
		if !isKwarg || kwarg.Op != syntax.EQ {
			continue
		}

		key, isKey := kwarg.X.(*syntax.Ident)
		if !isKey || key.Name != field {
			continue
		}

		if value, isName := kwarg.Y.(*syntax.Ident); isName {
			if def, bound := space.Definition(binding.File, value.NamePos); bound {
				return def, true
			}
		}

		return Location{File: binding.File, Pos: key.NamePos}, true
	}

	return Location{}, false
}

// conventionType is the core object the platform hands a package's
// functions by parameter name: run(ctx, i, st), stand(i, env).
func conventionType(name string) (string, bool) {
	switch name {
	case "ctx":
		return abi.TCtx, true
	case "st":
		return abi.TSt, true
	case "env":
		return abi.TEnv, true
	case "i":
		return abi.TInputs, true
	default:
		return "", false
	}
}

// typeDepth bounds the chain of names and attributes typeOf follows: a
// self-referring assignment (a = a.b) ends there instead of recursing.
const typeDepth = 16

// typeOf is the core object type an expression evaluates to, as far as
// the file tells: a constructor's call (service(...)), a method's result
// (db.first()), an attribute of a typed value, a name assigned one of
// these, a parameter the platform types by its name.
func (space *Workspace) typeOf(name string, expr syntax.Expr) (string, bool) {
	return space.typeWithin(name, expr, typeDepth)
}

func (space *Workspace) typeWithin(name string, expr syntax.Expr, depth int) (string, bool) {
	if depth == 0 {
		return "", false
	}

	switch value := expr.(type) {
	case *syntax.CallExpr:
		if typ := space.table.ConstructorType(callName(value)); typ != "" {
			return typ, true
		}

		method, isMethod := value.Fn.(*syntax.DotExpr)
		if !isMethod {
			return "", false
		}

		attr, found := space.attrWithin(name, method, depth-1)
		if !found || attr.Type.Result == nil {
			return "", false
		}

		return refOf(attr.Type.Result)
	case *syntax.DotExpr:
		attr, found := space.attrWithin(name, value, depth-1)
		if !found || attr.Method {
			return "", false
		}

		return refOf(attr.Type)
	case *syntax.Ident:
		return space.nameType(name, value, depth)
	default:
		return "", false
	}
}

// nameType is the type of the value a name is assigned, or the platform's
// type of a parameter by its name.
func (space *Workspace) nameType(name string, ident *syntax.Ident, depth int) (string, bool) {
	if binding, found := space.Definition(name, ident.NamePos); found {
		if idx, ok := space.indexed(binding.File); ok && idx.File != nil {
			if assigned := assignedAt(idx.File, binding.Pos); assigned != nil {
				return space.typeWithin(binding.File, assigned, depth-1)
			}
		}
	}

	return conventionType(ident.Name)
}

// attrWithin is the core attribute a dot reads from a typed value.
func (space *Workspace) attrWithin(name string, dot *syntax.DotExpr, depth int) (*abi.Attr, bool) {
	object, typed := space.typeWithin(name, dot.X, depth)
	if !typed {
		return nil, false
	}

	typ, known := space.table.ObjectType(object)
	if !known {
		return nil, false
	}

	for _, attr := range typ.Attrs {
		if attr.Name == dot.Name.Name {
			return attr, true
		}
	}

	return nil, false
}

// refOf is the object type a value type names: a reference, or the one
// reference of an optional (`service | None`).
func refOf(typ *abi.Type) (string, bool) {
	switch typ.Kind {
	case abi.KRef:
		return typ.Ref, true
	case abi.KUnion:
		ref := ""

		for _, member := range typ.Elems {
			switch {
			case member.Kind == abi.KNone:
			case member.Kind == abi.KRef && ref == "":
				ref = member.Ref
			default:
				return "", false
			}
		}

		return ref, ref != ""
	default:
		return "", false
	}
}

// assignedAt is the value assigned to the name bound at a position,
// anywhere in the file (a top-level global, a local in a def); nil when
// the name is bound otherwise (a parameter, a loop variable).
func assignedAt(file *syntax.File, pos syntax.Position) syntax.Expr {
	var value syntax.Expr

	syntax.Walk(file, func(node syntax.Node) bool {
		assign, isAssign := node.(*syntax.AssignStmt)
		if !isAssign || value != nil {
			return value == nil
		}

		// The same place, whichever parse of the file the position came from.
		if lhs, isIdent := assign.LHS.(*syntax.Ident); isIdent && lhs.NamePos.Line == pos.Line && lhs.NamePos.Col == pos.Col {
			value = assign.RHS
		}

		return value == nil
	})

	return value
}

// dotOf is the field access an identifier names the field of (nil when
// the identifier is not a field name).
func dotOf(file *syntax.File, ident *syntax.Ident) *syntax.DotExpr {
	var found *syntax.DotExpr

	syntax.Walk(file, func(node syntax.Node) bool {
		if dot, isDot := node.(*syntax.DotExpr); isDot && dot.Name == ident {
			found = dot
		}

		return found == nil
	})

	return found
}

// exportedDefinition is a name's binding in a file it is loaded from: a
// package file or a dependency's.
func (space *Workspace) exportedDefinition(target, remote string) (Location, bool) {
	idx, ok := space.indexed(target)
	if !ok || idx.File == nil {
		return Location{}, false
	}

	if sym, found := idx.Lookup(remote); found && sym.Def != nil {
		return Location{File: target, Pos: sym.Pos}, true
	}

	return Location{}, false
}

// stub is a module's rendered stub, made once per workspace.
func (space *Workspace) stub(module string) (Stub, bool) {
	space.mu.Lock()
	defer space.mu.Unlock()

	if rendered, found := space.stubs[module]; found {
		return rendered, true
	}

	descriptor, found := space.table.Module(module)
	if !found {
		return Stub{}, false
	}

	if space.stubs == nil {
		space.stubs = map[string]Stub{}
	}

	rendered := RenderStub(descriptor)
	space.stubs[module] = rendered

	return rendered, true
}

// stubPlace is where a name lands in its module's stub.
func (space *Workspace) stubPlace(module, name string) (Location, bool) {
	rendered, found := space.stub(module)
	if !found {
		return Location{}, false
	}

	pos, placed := rendered.Place(name)
	if !placed {
		return Location{}, false
	}

	return Location{File: StubFile(module), Pos: pos}, true
}

// stubText is a stub file's text ("" for any other file).
func (space *Workspace) stubText(file string) string {
	rendered, found := space.stub(stubModule(file))
	if !found {
		return ""
	}

	return rendered.Text
}

// References are every use of the name at pos across the package: the
// definition, the identifiers bound to it in its file, and in the other
// package files the load-bound identifiers that import it and their uses.
func (space *Workspace) References(name string, pos syntax.Position) []Location {
	idx, ok := space.Index(name)
	if !ok || idx.File == nil {
		return nil
	}

	ident, isIdent := idx.At(pos).(*syntax.Ident)
	if !isIdent {
		return nil
	}

	sym, found := idx.Lookup(ident.Name)
	if !found || sym.Def != ident {
		return nil
	}

	out := []Location{{File: name, Pos: sym.Pos}}
	for _, ref := range idx.References(sym) {
		out = append(out, Location{File: name, Pos: ref})
	}

	for _, other := range space.Paths() {
		for _, imported := range space.importers(other, name, sym.Name) {
			out = append(out, Location{File: other, Pos: imported.Pos})

			for _, ref := range space.files[other].References(imported) {
				out = append(out, Location{File: other, Pos: ref})
			}
		}
	}

	return out
}

// importers are the symbols of a file that load the name from a package
// file.
func (space *Workspace) importers(other, from, name string) []*Symbol {
	idx, ok := space.files[other]
	if !ok || idx.File == nil || other == from {
		return nil
	}

	var out []*Symbol

	for _, loaded := range idx.Loadeds() {
		if target, loads := space.target(other, loaded); loaded.Remote == name && loads && target == from {
			out = append(out, loaded)
		}
	}

	return out
}

// Rename is the edits that rename the name at pos everywhere it is used:
// the definition and references in its file and, in the other package
// files, the importing identifiers and the load's remote name. Only
// package files are edited: a dependency's names are read-only.
func (space *Workspace) Rename(name string, pos syntax.Position, newName string) []Edit {
	idx, ok := space.Index(name)
	if !ok || idx.File == nil {
		return nil
	}

	ident, isIdent := idx.At(pos).(*syntax.Ident)
	if !isIdent {
		return nil
	}

	sym, found := idx.Lookup(ident.Name)
	if !found || sym.Def != ident {
		return nil
	}

	refs := space.References(name, pos)

	edits := make([]Edit, 0, len(refs)+1)
	for _, ref := range refs {
		edits = append(edits, Edit{File: ref.File, Start: ref.Pos, End: posAfter(ref.Pos, sym.Name), Text: newName})
	}

	for _, other := range space.Paths() {
		for _, imported := range space.importers(other, name, sym.Name) {
			remote := imported.Load.From[imported.LoadIndex]
			edits = append(edits, Edit{
				File: other, Start: remote.NamePos, End: posAfter(remote.NamePos, sym.Name), Text: newName,
			})
		}
	}

	return edits
}

// posAfter is the position right after a name starting at pos (columns
// are bytes, as the parser counts them).
func posAfter(pos syntax.Position, name string) syntax.Position {
	// The parser's columns are runes, not bytes.
	growth := utf8.RuneCountInString(name)
	if growth > math.MaxInt32 {
		growth = math.MaxInt32
	}

	pos.Col += int32(growth)

	return pos
}

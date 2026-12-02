package lsp

import (
	"math"
	"path"
	"strings"
	"sync"

	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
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
	// Limits bound the live checks; zero means the host's defaults.
	Limits host.Limits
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
	text := space.texts[file]
	space.mu.RUnlock()

	if text == "" {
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

// resolveLoad maps a load's module to a closure file: an address
// (owner/name@vN/path.star), a relative path inside the loading package,
// or a builtin module ("" — no file).
func (space *Workspace) resolveLoad(from, module string) string {
	if strings.HasPrefix(module, "@") {
		return ""
	}

	if at := strings.IndexByte(module, '@'); at > 0 {
		return module
	}

	return space.pkg.String() + "/" + path.Join(path.Dir(from), module)
}

// depText is a dependency file's source ("" when it is not in the closure).
func (space *Workspace) depText(addr string) string {
	// owner/name@vN/path.star: the file starts after the address's slash.
	at := strings.IndexByte(addr, '@')
	slash := strings.IndexByte(addr[at:], '/')
	mod, file := addr[:at+slash], addr[at+slash+1:]

	module, found := space.deps.Get(mod)
	if !found {
		return ""
	}

	source, ok := module.Files[file]
	if !ok {
		return ""
	}

	return string(source.Content)
}

// target is the closure file a load statement of a file addresses.
func (space *Workspace) target(from string, loaded *Symbol) string {
	return space.resolveLoad(from, loaded.Type)
}

// Definition is where the name at pos is bound: in the same file, in
// another package file through a load, or in a dependency's source.
func (space *Workspace) Definition(name string, pos syntax.Position) (Location, bool) {
	idx, ok := space.Index(name)
	if !ok || idx.File == nil {
		return Location{}, false
	}

	ident, isIdent := idx.At(pos).(*syntax.Ident)
	if !isIdent {
		return Location{}, false
	}

	bound, isBound := bindingOf(ident)
	if !isBound || bound.First == nil {
		return Location{}, false
	}

	// A top-level name (defined or used here): its symbol knows the file.
	if sym, found := idx.Lookup(ident.Name); found && sym.Def == bound.First {
		if sym.Kind != KindLoaded {
			return Location{File: name, Pos: sym.Pos}, true
		}

		return space.exportedDefinition(space.target(name, sym), sym.Remote)
	}

	// A local or a parameter: its own first binding.
	return Location{File: name, Pos: bound.First.NamePos}, true
}

// exportedDefinition is a name's binding in a file it is loaded from: a
// package file or a dependency's.
func (space *Workspace) exportedDefinition(target, remote string) (Location, bool) {
	if target == "" {
		return Location{}, false
	}

	if idx, ok := space.files[target]; ok {
		if sym, found := idx.Lookup(remote); found && sym.Def != nil {
			return Location{File: target, Pos: sym.Pos}, true
		}

		return Location{}, false
	}

	src := space.depText(target)
	if src == "" {
		return Location{}, false
	}

	dep := Parse(space.table, target, src)
	if sym, found := dep.Lookup(remote); found && sym.Def != nil {
		return Location{File: target, Pos: sym.Pos}, true
	}

	return Location{}, false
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
		if loaded.Remote == name && space.target(other, loaded) == space.pkg.String()+"/"+from {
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
	growth := len(name)
	if growth > math.MaxInt32 {
		growth = math.MaxInt32
	}

	pos.Col += int32(growth)

	return pos
}

package lsp

import (
	"sort"
	"strings"

	"go.starlark.net/syntax"
)

// Has reports whether a file is in the workspace: a package file the client
// holds, or a dependency's file in the closure.
func (space *Workspace) Has(file string) bool {
	space.mu.RLock()
	_, own := space.texts[file]
	space.mu.RUnlock()

	if own {
		return true
	}

	addr, err := ParseAddress(file)
	if err != nil {
		return false
	}

	module, found := space.deps.Get(addr.Module.String())
	if !found {
		return false
	}

	_, there := module.Files[addr.File]

	return there
}

// Call is a function named somewhere: the function, the file and the place.
type Call struct {
	Name string
	File string
	Pos  syntax.Position
}

// callers are the places the package's files call a function by name.
func (space *Workspace) callers(file, name string) []Call {
	idx, ok := space.Index(file)
	if !ok || idx.File == nil {
		return nil
	}

	var out []Call

	for _, other := range space.starFiles() {
		o, found := space.Index(other)
		if !found || o.File == nil {
			continue
		}

		syntax.Walk(o.File, func(node syntax.Node) bool {
			if node == nil {
				return false
			}

			call, isCall := node.(*syntax.CallExpr)
			if !isCall {
				return true
			}

			if callee, isIdent := call.Fn.(*syntax.Ident); isIdent && callee.Name == name {
				out = append(out, Call{Name: name, File: other, Pos: callee.NamePos})
			}

			return true
		})
	}

	return out
}

// callees are the package functions a function's body calls.
func (space *Workspace) callees(file string, def *syntax.DefStmt) []Call {
	idx, ok := space.Index(file)
	if !ok || idx.File == nil {
		return nil
	}

	seen := map[string]bool{}

	var out []Call

	for _, stmt := range def.Body {
		syntax.Walk(stmt, func(node syntax.Node) bool {
			if node == nil {
				return false
			}

			call, isCall := node.(*syntax.CallExpr)
			if !isCall {
				return true
			}

			callee, isIdent := call.Fn.(*syntax.Ident)
			if !isIdent || seen[callee.Name] {
				return true
			}

			if sym, found := idx.Lookup(callee.Name); found && sym.Kind == KindFunction {
				seen[callee.Name] = true
				out = append(out, Call{Name: callee.Name, File: file, Pos: callee.NamePos})
			}

			return true
		})
	}

	return out
}

// indexed is a file's analysis: a package file's own, or a dependency's
// parsed on demand and kept.
func (space *Workspace) indexed(file string) (*Index, bool) {
	if idx, ok := space.Index(file); ok {
		return idx, true
	}

	space.mu.Lock()
	defer space.mu.Unlock()

	if space.parsed == nil {
		space.parsed = map[string]*Index{}
	}

	if idx, ok := space.parsed[file]; ok {
		return idx, true
	}

	text := space.depText(file)
	if text == "" {
		return nil, false
	}

	idx := Parse(space.table, file, text)
	space.parsed[file] = idx

	return idx, true
}

// Dependencies are the closure's modules by address, sorted, the package's
// own address first.
func (space *Workspace) Dependencies() []string {
	space.mu.RLock()

	out := make([]string, 0, len(space.deps))
	for addr := range space.deps {
		if addr == space.pkg.String() {
			continue
		}

		out = append(out, addr)
	}

	space.mu.RUnlock()

	sort.Strings(out)

	return out
}

// DependencyFiles are a module's Starlark files, sorted.
func (space *Workspace) DependencyFiles(addr string) []string {
	space.mu.RLock()
	defer space.mu.RUnlock()

	module, found := space.deps.Get(addr)
	if !found {
		return nil
	}

	var out []string

	for name := range module.Files {
		if strings.HasSuffix(name, ".star") {
			out = append(out, name)
		}
	}

	sort.Strings(out)

	return out
}

// functionByName is a file's top-level function of a name.
func (space *Workspace) functionByName(file, name string) *syntax.DefStmt {
	idx, ok := space.Index(file)
	if !ok {
		return nil
	}

	return idx.function(name)
}

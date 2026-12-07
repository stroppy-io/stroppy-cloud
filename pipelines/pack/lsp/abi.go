package lsp

import (
	"maps"
	"slices"
	"sort"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
)

// ABI is the platform's vocabulary for the editor, read from the ABI
// descriptors once per server: every builtin by the name a package calls
// it by (`step`, `input.int`, `ctx.wait.tcp`), every object type with its
// attributes, and the predeclared names a file sees without a load.
type ABI struct {
	predeclared []string
	reg         *abi.Registry
	builtins    map[string]*abi.Builtin
	// records are the module roots a load binds (input, ctx, wait), and
	// constructors the object types the builtins create.
	records      map[string]string
	constructors map[string]string
}

// NewABI reads the full ABI.
func NewABI() *ABI {
	table := &ABI{
		reg: abi.NewRegistry(abi.Modules(), provider.Modules()), builtins: map[string]*abi.Builtin{},
		records: map[string]string{}, constructors: map[string]string{},
	}

	// The host binds these modules without a load (host.thread); the
	// editor resolves free names against the same set.
	mods, _ := builtins.Modules(table.reg, nil, abi.ModTest, abi.ModStand, abi.ModSource, abi.ModUI, abi.ModPack)
	for name := range builtins.Predeclared() {
		mods[name] = nil
	}

	table.predeclared = slices.Sorted(maps.Keys(mods))

	for _, module := range table.reg.Modules {
		for _, builtin := range module.Builtins {
			table.builtins[builtin.Name] = builtin

			if builtin.Result != nil && builtin.Result.Kind == abi.KRef {
				table.constructors[builtin.Name] = builtin.Result.Ref
			}

			if dot := strings.IndexByte(builtin.Name, '.'); dot > 0 {
				root := builtin.Name[:dot]
				if _, seen := table.records[root]; !seen {
					table.records[root] = module.Name
				}
			}
		}
	}

	return table
}

// Builtin is a builtin by its call name.
func (table *ABI) Builtin(name string) (*abi.Builtin, bool) {
	b, ok := table.builtins[name]

	return b, ok
}

// ConstructorType is the object type a call name creates (`step` makes a
// `step`): a builtin whose result is an object reference; "" for the rest.
func (table *ABI) ConstructorType(callName string) string {
	typ, ok := table.constructors[callName]
	if !ok {
		return ""
	}

	return typ
}

// ObjectType is an object type by name (its attributes and methods).
func (table *ABI) ObjectType(name string) (*abi.ObjectType, bool) { return table.reg.ObjectType(name) }

// RecordType is the module a record root belongs to (`ctx` is `@ctx`).
func (table *ABI) RecordType(root string) (string, bool) {
	module, ok := table.records[root]

	return module, ok
}

// ModuleOf is the module a builtin or a record belongs to, by the name a
// package calls it (`service`, `input.int`, `input`, `ctx.wait`).
func (table *ABI) ModuleOf(name string) (string, bool) {
	if builtin, found := table.builtins[name]; found {
		return builtin.Module, true
	}

	if module, found := table.records[name]; found {
		return module, true
	}

	// A nested record (ctx.wait): the module of the builtins under it.
	for _, builtinName := range table.recordNames(name) {
		return table.builtins[builtinName].Module, true
	}

	return "", false
}

// Module is an ABI module by its load name.
func (table *ABI) Module(name string) (*abi.Module, bool) { return table.reg.Module(name) }

// recordNames are the ABI builtins under a record root, sorted: `input`
// names input.int, input.float...
func (table *ABI) recordNames(root string) []string {
	var out []string

	for name := range table.builtins {
		if strings.HasPrefix(name, root+".") {
			out = append(out, name)
		}
	}

	sort.Strings(out)

	return out
}

// builtinNames are every builtin's call name, sorted.
func (table *ABI) builtinNames() []string {
	out := make([]string, 0, len(table.builtins))
	for name := range table.builtins {
		out = append(out, name)
	}

	sort.Strings(out)

	return out
}

// Predeclared are the names every file sees without a load: Starlark's
// universe plus the host's own (struct, json, and the pack builtin).
// Predeclared are the names bound without a load, in the host's own
// order: Starlark's universe, then the modules the host binds.
func (table *ABI) Predeclared() []string {
	out := make([]string, 0, len(starlark.Universe)+len(table.predeclared))
	for name := range starlark.Universe {
		out = append(out, name)
	}

	return append(out, table.predeclared...)
}

// IsPredeclared reports whether a name is bound without a load.
func (table *ABI) IsPredeclared(name string) bool {
	return starlark.Universe.Has(name) || slices.Contains(table.predeclared, name)
}

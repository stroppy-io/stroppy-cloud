package abi

import (
	"fmt"
	"strings"
)

// ScopeShared is the owner of the shared area: stroppy/*.
const ScopeShared = "stroppy"

// Module names as `load("<module>", ...)` spells them.
const (
	ModTest    = "@test"
	ModStand   = "@stand"
	ModSource  = "@source"
	ModUI      = "@ui"
	ModCtx     = "@ctx"
	ModTesting = "@testing"
	ModPack    = "@pack"
	// ProviderPrefix starts a provider module name (`@provider/yandex`).
	ProviderPrefix = "@provider/"
)

// ABI is the version of the core's primitives a package requires
// (`pack(abi = N)`); the core only adds, so a package with abi <= ABI runs.
const ABI = 1

// Param is one parameter of a builtin: a type, a default and a doc string.
type Param struct {
	Name string
	Type *Type
	Doc  string
	// Default is the rendered default ("" = None for optional parameters);
	// Required means there is none.
	Default  string
	Required bool
	// Variadic is a `*args` parameter; KwArgs is a `**kwargs` one.
	Variadic bool
	KwArgs   bool
}

// NewParam builds a required parameter.
func NewParam(name string, t *Type, doc string) Param {
	return Param{Name: name, Type: t, Doc: doc, Required: true}
}

// OptParam builds an optional parameter with its default.
func OptParam(name string, t *Type, def string, doc string) Param {
	return Param{Name: name, Type: Opt(t), Default: def, Doc: doc}
}

// VariadicParam builds a `*args` parameter.
func VariadicParam(name string, t *Type, doc string) Param {
	return Param{Name: name, Type: t, Doc: doc, Variadic: true}
}

// KwParamsParam builds a `**kwargs` parameter.
func KwParamsParam(name string, key, value *Type, doc string) Param {
	return Param{Name: name, Type: Dict(key, value), Doc: doc, KwArgs: true}
}

// FnParam builds a parameter whose type is a function.
func FnParam(name string, params []*Type, result *Type, doc string) Param {
	return Param{Name: name, Type: Fn(params, result), Doc: doc, Required: true}
}

// OptFnParam builds an optional function parameter.
func OptFnParam(name string, params []*Type, result *Type, doc string) Param {
	return OptParam(name, Fn(params, result), "None", doc)
}

// Optional reports whether the parameter may be omitted.
func (p Param) Optional() bool { return !p.Required || p.Variadic || p.KwArgs }

// Render is the parameter as it reads in a signature: `key: str`,
// `expected: duration | fn(i) -> duration | None = None`.
func (p Param) Render() string {
	name := p.Name
	switch {
	case p.Variadic:
		name = "*" + name
	case p.KwArgs:
		name = "**" + name
	}
	s := name + ": " + p.Type.String()
	if p.Optional() && !p.Variadic && !p.KwArgs {
		s += " = " + p.Default
	}
	return s
}

// Builtin is a constructor or function of a module.
type Builtin struct {
	Name   string
	Module string
	Params []Param
	Result *Type
	Doc    string
}

// Signature renders the builtin as `step(key: str, ...) -> step`.
func (b *Builtin) Signature() string {
	parts := make([]string, len(b.Params))
	for i, p := range b.Params {
		parts[i] = p.Render()
	}
	return b.Name + "(" + strings.Join(parts, ", ") + ") -> " + b.Result.String()
}

// ObjectType describes the attributes of an object created by a builtin:
// what `measure` exposes (`value`, `series`), what a `machine` carries.
type ObjectType struct {
	Name   string
	Doc    string
	Attrs  []*Attr
	Module string
}

// Attr is an attribute of an object type.
type Attr struct {
	Name   string
	Type   *Type
	Doc    string
	Method bool
}

// Method builds a method attribute.
func Method(name string, params []Param, result *Type, doc string) *Attr {
	types := make([]*Type, len(params))
	for i, p := range params {
		types[i] = p.Type
	}
	return &Attr{Name: name, Type: Fn(types, result), Doc: doc, Method: true}
}

// Field builds a data attribute.
func Field(name string, t *Type, doc string) *Attr { return &Attr{Name: name, Type: t, Doc: doc} }

// Module is a `load("@name", ...)` unit: builtins and the object types
// they create.
type Module struct {
	Name     string
	Doc      string
	Builtins []*Builtin
	Objects  []*ObjectType
}

// Builtin returns a builtin by name.
func (m *Module) Builtin(name string) (*Builtin, bool) {
	for _, b := range m.Builtins {
		if b.Name == name {
			return b, true
		}
	}
	return nil, false
}

// Object returns an object type by name.
func (m *Module) Object(name string) (*ObjectType, bool) {
	for _, o := range m.Objects {
		if o.Name == name {
			return o, true
		}
	}
	return nil, false
}

// Registry is every module of the ABI plus the provider modules.
type Registry struct {
	Modules   []*Module
	Providers map[string]*Module
	byName    map[string]*Module
}

// NewRegistry indexes the modules: core modules and provider modules are
// found by their load name.
func NewRegistry(modules []*Module, providers map[string]*Module) *Registry {
	r := &Registry{Modules: modules, Providers: providers, byName: map[string]*Module{}}
	for _, m := range modules {
		r.byName[m.Name] = m
	}
	for name, m := range providers {
		r.byName[ProviderPrefix+name] = m
	}
	return r
}

// Module returns a module by its load name (`@test`, `@provider/yandex`).
func (r *Registry) Module(name string) (*Module, bool) {
	m, ok := r.byName[name]
	return m, ok
}

// Builtin finds a builtin by module and name.
func (r *Registry) Builtin(module, name string) (*Builtin, bool) {
	m, ok := r.Module(module)
	if !ok {
		return nil, false
	}
	return m.Builtin(name)
}

// ObjectType finds an object type by name in any module.
func (r *Registry) ObjectType(name string) (*ObjectType, bool) {
	for _, m := range r.Modules {
		if o, ok := m.Object(name); ok {
			return o, true
		}
	}
	return nil, false
}

// Default returns the full ABI registry.
func Default() *Registry { return NewRegistry(modules, nil) }

// Error is a wrong use of the ABI by Starlark code.
type Error struct {
	Message string
}

func (e *Error) Error() string { return e.Message }

// errf builds an ABI error.
func errf(format string, args ...any) error { return &Error{Message: fmt.Sprintf(format, args...)} }

// Exports lists the names a module exports under load("@mod", ...): the
// records (the first segment of a dotted builtin, like input or ctx.wait)
// and the plain builtins.
func Exports(m *Module) []string {
	seen := map[string]bool{}
	var out []string
	for _, b := range m.Builtins {
		name, _, _ := strings.Cut(b.Name, ".")
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

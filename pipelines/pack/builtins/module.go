package builtins

import (
	"fmt"
	"sort"
	"strings"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Impl is the Go body of a builtin: it receives the validated arguments by
// parameter name and returns the value. Errors are plain: Starlark adds
// the position.
type Impl func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error)

// Impls are the bodies by builtin: "@test.step", "ctx.wait.tcp".
type Impls map[string]Impl

// Key is the map key of a builtin.
func Key(desc *abi.Builtin) string { return desc.Module + "." + desc.Name }

// Module builds what load("@name", ...) binds: every export of the module.
// A builtin without a body in impls is still exported, but calling it
// refuses: the module is complete for the editor and for publish checks
// while the bodies that act (ctx.*) belong to the run alone.
func Module(reg *abi.Registry, impls Impls, name string) (starlark.StringDict, error) {
	module, ok := reg.Module(name)
	if !ok {
		return nil, fmt.Errorf("%w %q", errUnknownModule, name)
	}

	tree := map[string]any{}

	for _, desc := range module.Builtins {
		parts := strings.Split(desc.Name, ".")

		node := tree
		for _, part := range parts[:len(parts)-1] {
			next, hasChild := node[part].(map[string]any)
			if !hasChild {
				next = map[string]any{}
				node[part] = next
			}

			node = next
		}

		node[parts[len(parts)-1]] = desc
	}

	out := starlark.StringDict{}
	for n, val := range tree {
		out[n] = render(impls, n, val, recordType(n))
	}

	return out, nil
}

// recordType is the Starlark type of a module's record: the ctx record is
// the typed value run(ctx, i, st) receives; other records are modules.
func recordType(name string) string {
	if name == "ctx" {
		return abi.TCtx
	}

	return "module"
}

// render turns one tree node into a builtin or a record of builtins.
func render(impls Impls, prefix string, node any, typ string) starlark.Value {
	switch val := node.(type) {
	case *abi.Builtin:
		return builtin(impls, val)
	case map[string]any:
		names := make([]string, 0, len(val))
		for n := range val {
			names = append(names, n)
		}

		sort.Strings(names)

		attrs := starlark.StringDict{}
		for _, n := range names {
			attrs[n] = render(impls, prefix+"."+n, val[n], "module")
		}

		return NewObject(typ, "", nil, attrs, nil, abi.Position{})
	}

	return starlark.None
}

// builtin wraps a descriptor and its body into a Starlark builtin.
func builtin(impls Impls, desc *abi.Builtin) starlark.Value {
	return starlark.NewBuiltin(desc.Name, func(
		thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple,
	) (starlark.Value, error) {
		parsed, err := Unpack(desc, args, kwargs)
		if err != nil {
			return nil, err
		}

		impl := impls[Key(desc)]
		if impl == nil {
			return nil, fmt.Errorf("%s.%s %w", desc.Module, desc.Name, errNotAvailable)
		}

		return impl(thread, parsed)
	})
}

// Doc is the documentation line of a builtin for the editor: its
// signature and text.
func Doc(desc *abi.Builtin) string { return desc.Signature() + "\n" + desc.Doc }

// Modules builds several modules at once.
func Modules(reg *abi.Registry, impls Impls, names ...string) (starlark.StringDict, error) {
	out := starlark.StringDict{}

	for _, n := range names {
		module, err := Module(reg, impls, n)
		if err != nil {
			return nil, err
		}

		for k, val := range module {
			out[k] = val
		}
	}

	return out, nil
}

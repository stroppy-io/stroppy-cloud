package abi

import (
	"fmt"
	"slices"
	"strings"
)

// Kind is a constructor of the ABI's type language.
type Kind int

// Type constructors.
const (
	KAny Kind = iota
	KBool
	KInt
	KFloat
	KStr
	KDuration
	KCallable
	KList
	KDict
	KTuple
	KUnion
	KRef
	KFn
	KEnum
	KNone
)

// Starlark type names the core kinds match.
const (
	typeNameBool     = "bool"
	typeNameInt      = "int"
	typeNameFloat    = "float"
	typeNameString   = "string"
	typeNameDuration = "duration"
	typeNameNone     = "NoneType"
	typeTextNone     = "None"
)

// Type is a value type of the ABI, rendered as it reads in a signature:
// `str`, `list[input]`, `fn(i, env) -> list[decl]`, `duration | None`.
type Type struct {
	Kind    Kind
	Elem    *Type    // list, tuple element
	Key     *Type    // dict key
	Value   *Type    // dict value
	Elems   []*Type  // tuple, union members
	Ref     string   // object type name (KRef)
	Params  []*Type  // function parameters
	Result  *Type    // function result
	Values  []string // enum values
	NoUnion bool     // enum renders as one word (`higher`) instead of `higher | lower`
}

// Any is any Starlark value.
func Any() *Type { return &Type{Kind: KAny} }

// Bool is a boolean.
func Bool() *Type { return &Type{Kind: KBool} }

// Int is an integer.
func Int() *Type { return &Type{Kind: KInt} }

// Float is a number (int or float).
func Float() *Type { return &Type{Kind: KFloat} }

// Str is a string.
func Str() *Type { return &Type{Kind: KStr} }

// Duration is the duration type (minutes(n), seconds(n)).
func Duration() *Type { return &Type{Kind: KDuration} }

// Callable is any function value.
func Callable() *Type { return &Type{Kind: KCallable} }

// List is a homogeneous list.
func List(elem *Type) *Type { return &Type{Kind: KList, Elem: elem} }

// Dict is a mapping.
func Dict(key, value *Type) *Type { return &Type{Kind: KDict, Key: key, Value: value} }

// Tuple is a fixed-arity sequence.
func Tuple(elems ...*Type) *Type { return &Type{Kind: KTuple, Elems: elems} }

// Union is one of several types.
func Union(members ...*Type) *Type {
	flat := make([]*Type, 0, len(members))
	for _, m := range members {
		if m.Kind == KUnion {
			flat = append(flat, m.Elems...)
		} else {
			flat = append(flat, m)
		}
	}

	return &Type{Kind: KUnion, Elems: flat}
}

// Opt makes a type optional: `X | None`.
func Opt(t *Type) *Type { return Union(t, None()) }

// Ref names an object type created by a constructor (`step`, `measure`).
func Ref(name string) *Type { return &Type{Kind: KRef, Ref: name} }

// Fn is a function type.
func Fn(params []*Type, result *Type) *Type { return &Type{Kind: KFn, Params: params, Result: result} }

// Enum is one of a fixed set of strings.
func Enum(values ...string) *Type { return &Type{Kind: KEnum, Values: values} }

// None is None.
func None() *Type { return &Type{Kind: KNone} }

// String renders the type.
func (t *Type) String() string {
	if t == nil {
		return "None"
	}

	if name, ok := scalarName(t.Kind); ok {
		return name
	}

	switch t.Kind {
	case KList:
		return "list[" + t.Elem.String() + "]"
	case KDict:
		return "dict[" + t.Key.String() + ", " + t.Value.String() + "]"
	case KTuple:
		return "(" + strings.Join(rendered(t.Elems), ", ") + ")"
	case KUnion:
		return strings.Join(rendered(t.Elems), " | ")
	case KRef:
		return t.Ref
	case KFn:
		return t.fn()
	case KEnum:
		return t.enum()
	case KNone:
		return typeTextNone
	default:
		return fmt.Sprintf("type(%d)", t.Kind)
	}
}

// scalarName is the rendering of a scalar kind; ok is false for the
// composite kinds.
func scalarName(kind Kind) (string, bool) {
	switch kind {
	case KAny:
		return "any", true
	case KBool:
		return typeNameBool, true
	case KInt:
		return typeNameInt, true
	case KFloat:
		return "number", true
	case KStr:
		return "str", true
	case KDuration:
		return typeNameDuration, true
	case KCallable:
		return "callable", true
	case KNone:
		return typeTextNone, true
	default:
		return "", false
	}
}

// fn renders a function type: `fn(i, env) -> list[decl]`.
func (t *Type) fn() string {
	call := "fn(" + strings.Join(rendered(t.Params), ", ") + ")"
	if t.Result == nil {
		return call
	}

	return call + " -> " + t.Result.String()
}

// enum renders an enum: one word, or the quoted values joined.
func (t *Type) enum() string {
	if t.NoUnion {
		return t.Values[0]
	}

	quoted := make([]string, len(t.Values))
	for i, v := range t.Values {
		quoted[i] = fmt.Sprintf("%q", v)
	}

	return strings.Join(quoted, " | ")
}

// rendered is every member type rendered.
func rendered(types []*Type) []string {
	out := make([]string, len(types))
	for i, t := range types {
		out[i] = t.String()
	}

	return out
}

// Accepts reports whether a Starlark type name (as reported by
// starlark.Value.Type()) is a value of this type.
func (t *Type) Accepts(typeName string) bool {
	// The caller resolves object types by their own names (step, measure...):
	// every non-core type is reported by name and matched by KRef.
	switch t.Kind {
	case KAny:
		return true
	case KUnion:
		return slices.ContainsFunc(t.Elems, func(member *Type) bool { return member.Accepts(typeName) })
	case KCallable, KFn:
		return isCallable(typeName)
	case KList:
		return typeName == "list" || typeName == "tuple"
	case KTuple:
		return typeName == "tuple"
	case KDict:
		return typeName == "dict"
	case KRef:
		return typeName == t.Ref
	default:
		return slices.Contains(coreNames(t.Kind), typeName)
	}
}

// isCallable reports whether a type name is a function value.
func isCallable(typeName string) bool {
	return strings.HasPrefix(typeName, "function") ||
		strings.HasPrefix(typeName, "builtin_function_or_method") || typeName == "bound_method"
}

// coreNames are the Starlark type names of the scalar kinds.
func coreNames(kind Kind) []string {
	switch kind {
	case KBool:
		return []string{typeNameBool}
	case KInt:
		return []string{typeNameInt}
	case KFloat:
		return []string{typeNameInt, typeNameFloat}
	case KStr:
		return []string{typeNameString}
	case KDuration:
		return []string{typeNameDuration}
	case KEnum, KNone:
		return []string{typeNameNone}
	default:
		return nil
	}
}

// IsFn reports whether the type is a function (typed or any callable).
func (t *Type) IsFn() bool { return t != nil && (t.Kind == KFn || t.Kind == KCallable) }

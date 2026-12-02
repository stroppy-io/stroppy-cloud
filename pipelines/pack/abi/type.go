package abi

import (
	"fmt"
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
	switch t.Kind {
	case KAny:
		return "any"
	case KBool:
		return "bool"
	case KInt:
		return "int"
	case KFloat:
		return "number"
	case KStr:
		return "str"
	case KDuration:
		return "duration"
	case KCallable:
		return "callable"
	case KList:
		return "list[" + t.Elem.String() + "]"
	case KDict:
		return "dict[" + t.Key.String() + ", " + t.Value.String() + "]"
	case KTuple:
		parts := make([]string, len(t.Elems))
		for i, e := range t.Elems {
			parts[i] = e.String()
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case KUnion:
		parts := make([]string, len(t.Elems))
		for i, e := range t.Elems {
			parts[i] = e.String()
		}
		return strings.Join(parts, " | ")
	case KRef:
		return t.Ref
	case KFn:
		parts := make([]string, len(t.Params))
		for i, p := range t.Params {
			parts[i] = p.String()
		}
		if t.Result == nil {
			return "fn(" + strings.Join(parts, ", ") + ")"
		}
		return "fn(" + strings.Join(parts, ", ") + ") -> " + t.Result.String()
	case KEnum:
		if t.NoUnion {
			return t.Values[0]
		}
		quoted := make([]string, len(t.Values))
		for i, v := range t.Values {
			quoted[i] = fmt.Sprintf("%q", v)
		}
		return strings.Join(quoted, " | ")
	case KNone:
		return "None"
	}
	return fmt.Sprintf("type(%d)", t.Kind)
}

// Accepts reports whether a Starlark type name (as reported by
// starlark.Value.Type()) is a value of this type.
func (t *Type) Accepts(typeName string) bool {
	if t.Kind == KAny {
		return true
	}
	// The caller resolves object types by their own names (step, measure...):
	// every non-core type is reported by name and matched by KRef.
	switch t.Kind {
	case KBool:
		return typeName == "bool"
	case KInt:
		return typeName == "int"
	case KFloat:
		return typeName == "int" || typeName == "float"
	case KStr:
		return typeName == "string"
	case KDuration:
		return typeName == "duration"
	case KCallable:
		return strings.HasPrefix(typeName, "function") || strings.HasPrefix(typeName, "builtin_function_or_method") || typeName == "bound_method"
	case KList:
		return typeName == "list" || typeName == "tuple"
	case KDict:
		return typeName == "dict"
	case KTuple:
		return typeName == "tuple"
	case KUnion:
		for _, m := range t.Elems {
			if m.Accepts(typeName) {
				return true
			}
		}
		return false
	case KRef:
		return typeName == t.Ref
	case KFn:
		return Callable().Accepts(typeName)
	case KEnum, KNone:
		return typeName == "NoneType"
	}
	return false
}

// IsFn reports whether the type is a function (typed or any callable).
func (t *Type) IsFn() bool { return t != nil && (t.Kind == KFn || t.Kind == KCallable) }

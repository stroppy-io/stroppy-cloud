package builtins

import (
	"errors"
	"fmt"
	"time"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Token names of the binary and comparison operators (kept apart from
// syntax's tokens so the value types stay small).
type syntaxToken = syntax.Token

const (
	tokenAdd = syntax.PLUS
	tokenSub = syntax.MINUS
	tokenEQL = syntax.EQL
	tokenNEQ = syntax.NEQ
	tokenLT  = syntax.LT
	tokenLE  = syntax.LE
	tokenGT  = syntax.GT
	tokenGE  = syntax.GE
)

// Unpack checks a call against the builtin's descriptor and returns the
// arguments by parameter name: positional first, then keywords; a missing
// required parameter, an unknown one, a duplicate or a type mismatch is an
// error naming the parameter. Variadic and **kwargs parameters collect the
// rest.
func Unpack(b *abi.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (map[string]starlark.Value, error) {
	out := map[string]starlark.Value{}
	var variadic, kw *abi.Param
	pos := 0
	for i := range b.Params {
		p := &b.Params[i]
		switch {
		case p.Variadic:
			variadic = p
		case p.KwArgs:
			kw = p
		default:
			// A parameter after a *args one is keyword-only.
			if variadic == nil && pos < len(args) {
				v := args[pos]
				if err := check(b.Name, p.Name, p.Type, v); err != nil {
					return nil, err
				}
				out[p.Name] = v
				pos++
			}
		}
	}
	if pos < len(args) && variadic == nil {
		return nil, fmt.Errorf("%s: got %d arguments, want at most %d", b.Name, len(args), pos)
	}
	rest := args[min(pos, len(args)):]
	extraKwargs := []starlark.Tuple{}
	for _, kv := range kwargs {
		name, ok := starlark.AsString(kv[0])
		if !ok {
			return nil, fmt.Errorf("%s: keyword argument name: got %s, want str", b.Name, kv[0].Type())
		}
		p := paramOf(b, name)
		if p == nil || p.Variadic || p.KwArgs {
			extraKwargs = append(extraKwargs, kv)
			continue
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("%s: got multiple values for parameter %q", b.Name, name)
		}
		if err := check(b.Name, name, p.Type, kv[1]); err != nil {
			return nil, err
		}
		out[name] = kv[1]
	}
	if variadic != nil {
		list := &starlark.List{}
		for _, v := range rest {
			if err := check(b.Name, variadic.Name, variadic.Type, v); err != nil {
				return nil, err
			}
			if err := list.Append(v); err != nil {
				return nil, err
			}
		}
		out[variadic.Name] = list
	}
	if kw == nil && len(extraKwargs) > 0 {
		name, _ := starlark.AsString(extraKwargs[0][0])
		return nil, fmt.Errorf("%s: unexpected keyword argument %q", b.Name, name)
	}
	if kw != nil {
		d := starlark.NewDict(len(extraKwargs))
		for _, kv := range extraKwargs {
			if err := check(b.Name, kw.Name, kw.Type.Value, kv[1]); err != nil {
				return nil, err
			}
			if err := d.SetKey(kv[0], kv[1]); err != nil {
				return nil, err
			}
		}
		out[kw.Name] = d
	}
	for i := range b.Params {
		p := &b.Params[i]
		_, given := out[p.Name]
		if !given && !p.Optional() {
			return nil, fmt.Errorf("%s: missing argument for %q", b.Name, p.Name)
		}
		if !given && !p.Variadic && !p.KwArgs {
			out[p.Name] = defaultValue(p.Default)
		}
	}
	return out, nil
}

// defaultValue materializes a documented default: "[]" is an empty list,
// "{}" an empty dict, "None" None. Literal defaults (numbers, strings) are
// kept as documentation only: the body reads them from the parameter.
func defaultValue(def string) starlark.Value {
	switch def {
	case "[]":
		return starlark.NewList([]starlark.Value{})
	case "{}":
		return starlark.NewDict(0)
	}
	return starlark.None
}

func paramOf(b *abi.Builtin, name string) *abi.Param {
	for i := range b.Params {
		if b.Params[i].Name == name {
			return &b.Params[i]
		}
	}
	return nil
}

// check validates one value against the ABI type.
func check(where, name string, t *abi.Type, v starlark.Value) error {
	if t == nil {
		return nil
	}
	if t.Kind == abi.KUnion {
		var deepest error
		for _, m := range t.Elems {
			err := check(where, name, m, v)
			if err == nil {
				return nil
			}
			// A member that matched the value's shape reports the inner
			// problem (ports[0]: got string); keep that over the shape error.
			if m.Accepts(v.Type()) {
				deepest = err
			}
		}
		if deepest != nil {
			return deepest
		}
		return fmt.Errorf("%s: %s: got %s, want %s", where, name, v.Type(), t)
	}
	if t.Kind == abi.KRef {
		if o, ok := v.(*Object); ok && o.typ == t.Ref {
			return nil
		}
		return fmt.Errorf("%s: %s: got %s, want %s", where, name, v.Type(), t.Ref)
	}
	if t.Kind == abi.KEnum {
		s, ok := starlark.AsString(v)
		if !ok {
			return fmt.Errorf("%s: %s: got %s, want one of %s", where, name, v.Type(), t)
		}
		for _, val := range t.Values {
			if s == val {
				return nil
			}
		}
		return fmt.Errorf("%s: %s: %q is not one of %s", where, name, s, t)
	}
	if t.Kind == abi.KFn {
		if _, ok := v.(starlark.Callable); ok {
			return nil
		}
		return fmt.Errorf("%s: %s: got %s, want %s", where, name, v.Type(), t)
	}
	if !t.Accepts(v.Type()) {
		return fmt.Errorf("%s: %s: got %s, want %s", where, name, v.Type(), t)
	}
	switch t.Kind {
	case abi.KList:
		return checkElems(where, name, t.Elem, v)
	case abi.KTuple:
		tup, ok := v.(starlark.Tuple)
		if !ok || len(tup) != len(t.Elems) {
			return fmt.Errorf("%s: %s: got %s with %d elements, want %s", where, name, v.Type(), len(tup), t)
		}
		for i, e := range tup {
			if err := check(where, fmt.Sprintf("%s[%d]", name, i), t.Elems[i], e); err != nil {
				return err
			}
		}
	case abi.KDict:
		d, ok := v.(*starlark.Dict)
		if !ok {
			return errNotIterable
		}
		for _, kv := range d.Items() {
			if err := check(where, name+" key", t.Key, kv[0]); err != nil {
				return err
			}
			if err := check(where, name+"["+kv[0].String()+"]", t.Value, kv[1]); err != nil {
				return err
			}
		}
	case abi.KAny, abi.KBool, abi.KInt, abi.KFloat, abi.KStr, abi.KDuration, abi.KCallable, abi.KUnion, abi.KRef, abi.KFn, abi.KEnum, abi.KNone:
		return nil
	}
	return nil
}

func checkElems(where, name string, elem *abi.Type, v starlark.Value) error {
	it := starlark.Iterate(v)
	defer it.Done()
	var e starlark.Value
	for i := 0; it.Next(&e); i++ {
		if err := check(where, fmt.Sprintf("%s[%d]", name, i), elem, e); err != nil {
			return err
		}
	}
	return nil
}

// errNotIterable is a non-iterable value where the type check passed
// (it cannot happen for the ABI's own types).
var errNotIterable = errors.New("not iterable")

// goNone is the Go form of None (JSON null).
func goNone() any { return nil }

// AsDuration returns the Duration of a value that passed a duration check.
func AsDuration(v starlark.Value) (time.Duration, bool) {
	d, ok := v.(*Duration)
	if !ok {
		return 0, false
	}
	return d.D, true
}

// Number reads an int or float value as float64.
func Number(v starlark.Value) (float64, bool) {
	switch n := v.(type) {
	case starlark.Int:
		return float64(n.Float()), true
	case starlark.Float:
		return float64(n), true
	}
	return 0, false
}

// Int reads an int value.
func Int(v starlark.Value) (int, bool) {
	var n int
	err := starlark.AsInt(v, &n)
	return n, err == nil
}

// StrList reads a list of strings.
func StrList(v starlark.Value) ([]string, error) {
	var out []string
	it := starlark.Iterate(v)
	defer it.Done()
	var e starlark.Value
	for it.Next(&e) {
		s, ok := starlark.AsString(e)
		if !ok {
			return nil, fmt.Errorf("got %s, want str", e.Type())
		}
		out = append(out, s)
	}
	return out, nil
}

// StringDictOf reads a dict of strings.
func StringDictOf(v starlark.Value) (map[string]string, error) {
	d, ok := v.(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("got %s, want dict", v.Type())
	}
	out := make(map[string]string, d.Len())
	for _, kv := range d.Items() {
		k, ok := starlark.AsString(kv[0])
		if !ok {
			return nil, fmt.Errorf("key: got %s, want str", kv[0].Type())
		}
		s, ok := starlark.AsString(kv[1])
		if !ok {
			return nil, fmt.Errorf("%s: got %s, want str", k, kv[1].Type())
		}
		out[k] = s
	}
	return out, nil
}

// Go converts a plain Starlark value (dict, list, str, int, float, bool,
// None) to its Go form for JSON; objects and durations are not plain.
func Go(v starlark.Value) (any, error) {
	switch x := v.(type) {
	case nil, starlark.NoneType:
		return goNone, nil
	case starlark.Bool:
		return bool(x), nil
	case starlark.Int:
		if i, ok := x.Int64(); ok {
			return i, nil
		}
		return x.String(), nil
	case starlark.Float:
		return float64(x), nil
	case starlark.String:
		return string(x), nil
	case *starlark.List:
		out := []any{}
		for i := range x.Len() {
			e, err := Go(x.Index(i))
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, nil
	case starlark.Tuple:
		out := []any{}
		for i := range x.Len() {
			e, err := Go(x.Index(i))
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, nil
	case *starlark.Dict:
		out := map[string]any{}
		for _, kv := range x.Items() {
			k, ok := starlark.AsString(kv[0])
			if !ok {
				return nil, fmt.Errorf("dict key: got %s, want str", kv[0].Type())
			}
			e, err := Go(kv[1])
			if err != nil {
				return nil, err
			}
			out[k] = e
		}
		return out, nil
	}
	return nil, fmt.Errorf("got %s, want a plain value", v.Type())
}

// IsNone reports whether the value is None or absent.
func IsNone(v starlark.Value) bool { return v == nil || v == starlark.None }

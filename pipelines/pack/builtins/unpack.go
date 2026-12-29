package builtins

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Errors of argument checking; a message is the problem after the
// parameter it names.
var (
	errUnknownModule     = errors.New("unknown module")
	errNotAvailable      = errors.New("is not available here")
	errWantAtMost        = errors.New("want at most")
	errWantStr           = errors.New("want str")
	errMultipleValues    = errors.New("got multiple values for parameter")
	errUnexpectedKeyword = errors.New("unexpected keyword argument")
	errMissingArgument   = errors.New("missing argument for")
	errWant              = errors.New("want")
	errNotOneOf          = errors.New("is not one of")
	errWantDict          = errors.New("want dict")
	errWantList          = errors.New("want list")
	errWantPlain         = errors.New("want a plain value")
)

// Unpack checks a call against the builtin'text descriptor and returns the
// arguments by parameter name: positional first, then keywords; a missing
// required parameter, an unknown one, a duplicate or a type mismatch is an
// error naming the parameter. Variadic and **kwargs parameters collect the
// rest.
func Unpack(desc *abi.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (map[string]starlark.Value, error) {
	out := map[string]starlark.Value{}

	var variadic, kwargsParam *abi.Param

	pos := 0

	for i := range desc.Params {
		param := &desc.Params[i]

		switch {
		case param.Variadic:
			variadic = param
		case param.KwArgs:
			kwargsParam = param
		default:
			// A parameter after a *args one is keyword-only.
			if variadic == nil && pos < len(args) {
				value := args[pos]
				if err := check(desc.Name, param.Name, param.Type, value); err != nil {
					return nil, err
				}

				out[param.Name] = value
				pos++
			}
		}
	}

	if pos < len(args) && variadic == nil {
		return nil, fmt.Errorf("%s: got %d arguments, %w %d", desc.Name, len(args), errWantAtMost, pos)
	}

	rest := args[min(pos, len(args)):]

	extraKwargs, err := keywords(desc, out, kwargs)
	if err != nil {
		return nil, err
	}

	if variadic != nil {
		if err := pack(desc, variadic, rest, out); err != nil {
			return nil, err
		}
	}

	if err := packKwargs(desc, kwargsParam, extraKwargs, out); err != nil {
		return nil, err
	}

	return out, fill(desc, out)
}

// keywords checks every keyword argument and fills out; the ones no
// parameter takes (collected by **kwargs) are returned.
func keywords(desc *abi.Builtin, out map[string]starlark.Value, kwargs []starlark.Tuple) ([]starlark.Tuple, error) {
	var extra []starlark.Tuple

	for _, item := range kwargs {
		name, isStr := starlark.AsString(item[0])
		if !isStr {
			return nil, fmt.Errorf("%s: keyword argument name: got %s, %w", desc.Name, item[0].Type(), errWantStr)
		}

		param := paramOf(desc, name)
		if param == nil || param.Variadic || param.KwArgs {
			extra = append(extra, item)

			continue
		}

		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("%s: %w %q", desc.Name, errMultipleValues, name)
		}

		if err := check(desc.Name, name, param.Type, item[1]); err != nil {
			return nil, err
		}

		out[name] = item[1]
	}

	return extra, nil
}

// pack collects the positional rest into the variadic parameter'text list.
func pack(desc *abi.Builtin, variadic *abi.Param, rest starlark.Tuple, out map[string]starlark.Value) error {
	list := &starlark.List{}

	for _, value := range rest {
		if err := check(desc.Name, variadic.Name, variadic.Type, value); err != nil {
			return err
		}

		if err := list.Append(value); err != nil {
			return fmt.Errorf("%s: %s: %w", desc.Name, variadic.Name, err)
		}
	}

	out[variadic.Name] = list

	return nil
}

// packKwargs collects the extra keyword arguments into the **kwargs
// parameter'text dict; without such a parameter an extra one is an error.
func packKwargs(
	desc *abi.Builtin, kwargsParam *abi.Param, extra []starlark.Tuple, out map[string]starlark.Value,
) error {
	if kwargsParam == nil {
		if len(extra) == 0 {
			return nil
		}

		name, _ := starlark.AsString(extra[0][0])

		return fmt.Errorf("%s: %w %q", desc.Name, errUnexpectedKeyword, name)
	}

	dict := starlark.NewDict(len(extra))
	for _, item := range extra {
		if err := check(desc.Name, kwargsParam.Name, kwargsParam.Type.Value, item[1]); err != nil {
			return err
		}

		if err := dict.SetKey(item[0], item[1]); err != nil {
			return fmt.Errorf("%s: %s: %w", desc.Name, kwargsParam.Name, err)
		}
	}

	out[kwargsParam.Name] = dict

	return nil
}

// fill requires every required parameter and materializes the documented
// defaults of the optional ones that were not given.
func fill(desc *abi.Builtin, out map[string]starlark.Value) error {
	for i := range desc.Params {
		param := &desc.Params[i]

		_, given := out[param.Name]
		if !given && !param.Optional() {
			return fmt.Errorf("%s: %w %q", desc.Name, errMissingArgument, param.Name)
		}

		if !given && !param.Variadic && !param.KwArgs {
			out[param.Name] = defaultValue(param.Default)
		}
	}

	return nil
}

// defaultValue materializes a documented default: "[]" is an empty list,
// "{}" an empty dict, a quoted text that string, "None" None. Numbers and
// expressions are documentation only: the body knows them.
func defaultValue(def string) starlark.Value {
	switch def {
	case "[]":
		return starlark.NewList([]starlark.Value{})
	case "{}":
		return starlark.NewDict(0)
	}

	if text, err := strconv.Unquote(def); err == nil {
		return starlark.String(text)
	}

	return starlark.None
}

func paramOf(desc *abi.Builtin, name string) *abi.Param {
	for i := range desc.Params {
		if desc.Params[i].Name == name {
			return &desc.Params[i]
		}
	}

	return nil
}

// check validates one value against the ABI type.
func check(where, name string, typ *abi.Type, value starlark.Value) error {
	if typ == nil {
		return nil
	}

	switch typ.Kind {
	case abi.KUnion:
		return checkUnion(where, name, typ, value)
	case abi.KRef:
		return checkRef(where, name, typ, value)
	case abi.KEnum:
		return checkEnum(where, name, typ, value)
	case abi.KFn:
		return checkFn(where, name, typ, value)
	case abi.KList:
		return checkAccepted(where, name, typ, value, func() error { return checkElems(where, name, typ.Elem, value) })
	case abi.KTuple:
		return checkAccepted(where, name, typ, value, func() error { return checkTuple(where, name, typ, value) })
	case abi.KDict:
		return checkAccepted(where, name, typ, value, func() error { return checkDict(where, name, typ, value) })
	case abi.KAny, abi.KBool, abi.KInt, abi.KFloat, abi.KStr, abi.KDuration, abi.KCallable, abi.KNone:
		return checkAccepted(where, name, typ, value, nil)
	}

	return nil
}

// checkAccepted requires the value'text Starlark type to be one the ABI type
// accepts, then runs the element check.
func checkAccepted(where, name string, typ *abi.Type, value starlark.Value, elements func() error) error {
	if !typ.Accepts(value.Type()) {
		return fmt.Errorf("%s: %s: got %s, %w %s", where, name, value.Type(), errWant, typ)
	}

	if elements == nil {
		return nil
	}

	return elements()
}

// checkUnion accepts a value matching any member; a member that matched
// the value'text shape reports the inner problem (ports[0]: got string) over
// the shape error.
func checkUnion(where, name string, typ *abi.Type, value starlark.Value) error {
	var deepest error

	for _, member := range typ.Elems {
		err := check(where, name, member, value)
		if err == nil {
			return nil
		}

		if member.Accepts(value.Type()) {
			deepest = err
		}
	}

	if deepest != nil {
		return deepest
	}

	return fmt.Errorf("%s: %s: got %s, %w %s", where, name, value.Type(), errWant, typ)
}

// checkRef requires an object of the named ABI type.
func checkRef(where, name string, typ *abi.Type, value starlark.Value) error {
	if o, ok := value.(*Object); ok && o.typ == typ.Ref {
		return nil
	}

	return fmt.Errorf("%s: %s: got %s, %w %s", where, name, value.Type(), errWant, typ.Ref)
}

// checkEnum requires a string among the enum'text values.
func checkEnum(where, name string, typ *abi.Type, value starlark.Value) error {
	text, isStr := starlark.AsString(value)
	if !isStr {
		return fmt.Errorf("%s: %s: got %s, %w one of %s", where, name, value.Type(), errWant, typ)
	}

	for _, val := range typ.Values {
		if text == val {
			return nil
		}
	}

	return fmt.Errorf("%s: %s: %q %w %s", where, name, text, errNotOneOf, typ)
}

// checkFn requires a callable.
func checkFn(where, name string, typ *abi.Type, value starlark.Value) error {
	if _, isCallable := value.(starlark.Callable); isCallable {
		return nil
	}

	return fmt.Errorf("%s: %s: got %s, %w %s", where, name, value.Type(), errWant, typ)
}

// checkTuple checks every element of a fixed-arity tuple against its type.
func checkTuple(where, name string, typ *abi.Type, value starlark.Value) error {
	tup, isTuple := value.(starlark.Tuple)
	if !isTuple || len(tup) != len(typ.Elems) {
		return fmt.Errorf("%s: %s: got %s with %d elements, %w %s", where, name, value.Type(), len(tup), errWant, typ)
	}

	for i, e := range tup {
		if err := check(where, fmt.Sprintf("%s[%d]", name, i), typ.Elems[i], e); err != nil {
			return err
		}
	}

	return nil
}

// checkDict checks every key and value of a dict.
func checkDict(where, name string, typ *abi.Type, value starlark.Value) error {
	dict, isDict := value.(*starlark.Dict)
	if !isDict {
		return errNotIterable
	}

	for _, item := range dict.Items() {
		if err := check(where, name+" key", typ.Key, item[0]); err != nil {
			return err
		}

		if err := check(where, name+"["+item[0].String()+"]", typ.Value, item[1]); err != nil {
			return err
		}
	}

	return nil
}

// checkElems checks every element of an iterable against the element type.
func checkElems(where, name string, elem *abi.Type, value starlark.Value) error {
	it := starlark.Iterate(value)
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
// (it cannot happen for the ABI'text own types).
var errNotIterable = errors.New("not iterable")

// goNone is the Go form of None (JSON null).
func goNone() any { return nil }

// AsDuration returns the Duration of a value that passed a duration check.
func AsDuration(value starlark.Value) (time.Duration, bool) {
	dict, ok := value.(*Duration)
	if !ok {
		return 0, false
	}

	return dict.D, true
}

// Number reads an int or float value as float64.
func Number(value starlark.Value) (float64, bool) {
	switch n := value.(type) {
	case starlark.Int:
		return float64(n.Float()), true
	case starlark.Float:
		return float64(n), true
	}

	return 0, false
}

// Int reads an int value.
func Int(value starlark.Value) (int, bool) {
	var n int

	err := starlark.AsInt(value, &n)

	return n, err == nil
}

// StrList reads a list of strings; None is an empty one.
func StrList(value starlark.Value) ([]string, error) {
	if IsNone(value) {
		return nil, nil
	}

	items := starlark.Iterate(value)
	if items == nil {
		return nil, fmt.Errorf("got %s, %w", value.Type(), errWantList)
	}
	defer items.Done()

	var out []string

	var e starlark.Value

	for items.Next(&e) {
		text, ok := starlark.AsString(e)
		if !ok {
			return nil, fmt.Errorf("got %s, %w", e.Type(), errWantStr)
		}

		out = append(out, text)
	}

	return out, nil
}

// StringDictOf reads a dict of strings.
func StringDictOf(value starlark.Value) (map[string]string, error) {
	dict, ok := value.(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("got %s, %w", value.Type(), errWantDict)
	}

	out := make(map[string]string, dict.Len())
	for _, item := range dict.Items() {
		key, isStr := starlark.AsString(item[0])
		if !isStr {
			return nil, fmt.Errorf("key: got %s, %w", item[0].Type(), errWantStr)
		}

		text, isStr := starlark.AsString(item[1])
		if !isStr {
			return nil, fmt.Errorf("%s: got %s, %w", key, item[1].Type(), errWantStr)
		}

		out[key] = text
	}

	return out, nil
}

// Go converts a plain Starlark value (dict, list, str, int, float, bool,
// None) to its Go form for JSON; objects and durations are not plain.
func Go(value starlark.Value) (any, error) { return toGo(value, false) }

// GoValue is Go for an input's value: a duration, at any depth, is a
// time.Duration, the form the launch form's schema takes.
func GoValue(value starlark.Value) (any, error) { return toGo(value, true) }

func toGo(value starlark.Value, durations bool) (any, error) {
	if d, isDuration := value.(*Duration); isDuration && durations {
		return d.D, nil
	}

	switch val := value.(type) {
	case nil, starlark.NoneType:
		return goNone, nil
	case starlark.Bool:
		return bool(val), nil
	case starlark.Int:
		return goInt(val), nil
	case starlark.Float:
		return float64(val), nil
	case starlark.String:
		return string(val), nil
	case *starlark.List:
		return goSequence(val.Len(), val.Index, durations)
	case starlark.Tuple:
		return goSequence(val.Len(), val.Index, durations)
	case *starlark.Dict:
		return goDict(val, durations)
	}

	return nil, fmt.Errorf("got %s, %w", value.Type(), errWantPlain)
}

// goInt is an int that fits int64, else its digits (a huge int is text).
func goInt(val starlark.Int) any {
	if i, ok := val.Int64(); ok {
		return i
	}

	return val.String()
}

// goSequence converts every element of a list or a tuple.
func goSequence(length int, at func(int) starlark.Value, durations bool) ([]any, error) {
	out := []any{}

	for i := range length {
		e, err := toGo(at(i), durations)
		if err != nil {
			return nil, err
		}

		out = append(out, e)
	}

	return out, nil
}

// goDict converts a dict with string keys.
func goDict(val *starlark.Dict, durations bool) (map[string]any, error) {
	out := map[string]any{}

	for _, item := range val.Items() {
		key, isStr := starlark.AsString(item[0])
		if !isStr {
			return nil, fmt.Errorf("dict key: got %s, %w", item[0].Type(), errWantStr)
		}

		e, err := toGo(item[1], durations)
		if err != nil {
			return nil, err
		}

		out[key] = e
	}

	return out, nil
}

// IsNone reports whether the value is None or absent.
func IsNone(value starlark.Value) bool { return value == nil || value == starlark.None }

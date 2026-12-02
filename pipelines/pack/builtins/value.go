// Package builtins is the Starlark side of the ABI: the values every
// primitive creates (objects, durations, records), the descriptor-driven
// argument checking and the modules handed to load("@test", ...).
package builtins

import (
	cmps "cmp"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"go.starlark.net/lib/json"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Object is a value created by an ABI constructor (step, measure, role, a
// machine fixture, a widget): a type name, an optional key, the validated
// arguments as fields, extra attributes (methods such as measure.value) and
// the Go payload the core reads.
type Object struct {
	typ    string
	key    string
	fields starlark.StringDict
	attrs  starlark.StringDict
	// payload is the typed shape (*abi.Step, *abi.Role, ...).
	payload any
	pos     abi.Position
}

// NewObject builds an object.
func NewObject(typ, key string, fields, attrs starlark.StringDict, payload any, pos abi.Position) *Object {
	if attrs == nil {
		attrs = starlark.StringDict{}
	}
	return &Object{typ: typ, key: key, fields: fields, attrs: attrs, payload: payload, pos: pos}
}

// Type is the ABI object type name.
func (o *Object) Type() string { return o.typ }

// String renders the object shortly.
func (o *Object) String() string {
	if o.key != "" {
		return fmt.Sprintf("<%s %q>", o.typ, o.key)
	}
	keys := make([]string, 0, len(o.fields))
	for k := range o.fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return fmt.Sprintf("<%s {%s}>", o.typ, strings.Join(keys, ", "))
}

// Freeze is a no-op: objects are built frozen.
func (o *Object) Freeze() {}

// Truth is always true.
func (o *Object) Truth() starlark.Bool { return starlark.True }

// Hash is the identity hash: objects are compared by identity.
func (o *Object) Hash() (uint32, error) {
	h := fnv.New32a()
	fmt.Fprint(h, o)
	return h.Sum32(), nil
}

// Attr returns a method (which wins over a same-named constructor argument,
// as measure.series over its series argument) or a field.
func (o *Object) Attr(name string) (starlark.Value, error) {
	if v, ok := o.attrs[name]; ok {
		return v, nil
	}
	if v, ok := o.fields[name]; ok {
		return v, nil
	}
	return nil, nil
}

// AttrNames lists fields then attributes.
func (o *Object) AttrNames() []string {
	names := make([]string, 0, len(o.fields)+len(o.attrs))
	for n := range o.fields {
		names = append(names, n)
	}
	for n := range o.attrs {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Key is the object's key ("" when keyless).
func (o *Object) Key() string { return o.key }

// Fields are the constructor arguments.
func (o *Object) Fields() starlark.StringDict { return o.fields }

// Field returns one argument.
func (o *Object) Field(name string) starlark.Value { return o.fields[name] }

// Payload is the typed shape.
func (o *Object) Payload() any { return o.payload }

// SetAttrs adds attributes (built after the object: methods bound to it).
func (o *Object) SetAttrs(attrs starlark.StringDict) {
	for k, v := range attrs {
		o.attrs[k] = v
	}
}

// Pos is where the object was created.
func (o *Object) Pos() abi.Position { return o.pos }

// Iterate yields (name, value) pairs like a struct's items().
func (o *Object) Iterate() starlark.Iterator {
	names := o.AttrNames()
	return &objectIterator{names: names, i: 0, o: o}
}

type objectIterator struct {
	names []string
	i     int
	o     *Object
}

func (it *objectIterator) Next(p *starlark.Value) bool {
	if it.i >= len(it.names) {
		return false
	}
	n := it.names[it.i]
	v := it.o.fields[n]
	if v == nil {
		v = it.o.attrs[n]
	}
	*p = starlark.Tuple{starlark.String(n), v}
	it.i++
	return true
}

func (it *objectIterator) Done() {}

// SetPayload attaches the Go payload to an object value; false when the
// value is not an object.
// SetPayload attaches the Go payload to an object value.
func SetPayload(o *Object, payload any) { o.payload = payload }

// PayloadOf reads an object value's payload (nil when none).
func PayloadOf(o *Object) any { return o.payload }

// AsObject casts a value to an Object of the wanted type name.
func AsObject(v starlark.Value, typ string) (*Object, bool) {
	if o, ok := v.(*Object); ok {
		return o, o.typ == typ
	}
	return nil, false
}

// AsList reads a list value (false for tuples and anything else).
func AsList(v starlark.Value) (*starlark.List, bool) {
	if l, ok := v.(*starlark.List); ok {
		return l, true
	}
	return nil, false
}

// AsPayload reads an object's payload as T when the value is an object
// carrying exactly that type (a column object carries a widget).
func AsPayload[T any](v starlark.Value) (T, bool) {
	var zero T
	if o, ok := v.(*Object); ok && o != nil {
		if p, is := o.payload.(T); is {
			return p, true
		}
	}
	return zero, false
}

// PayloadAs reads an object's payload as T: the type the object's kind
// carries (a step carries *abi.Step), so a miss is a programming error
// reported as such.
func PayloadAs[T any](v starlark.Value) (T, error) {
	var zero T
	if p, ok := AsPayload[T](v); ok {
		return p, nil
	}
	return zero, fmt.Errorf("internal: %s carries another payload", v.Type())
}

// ObjectsOf lists the objects of a type in an iterable (list or tuple).
func ObjectsOf(v starlark.Value, typ string) ([]*Object, error) {
	it := starlark.Iterate(v)
	if it == nil {
		return nil, fmt.Errorf("expected a list of %s, got %s", typ, v.Type())
	}
	defer it.Done()
	var out []*Object
	var e starlark.Value
	for it.Next(&e) {
		o, ok := AsObject(e, typ)
		if !ok {
			return nil, fmt.Errorf("expected %s, got %s", typ, e.Type())
		}
		out = append(out, o)
	}
	return out, nil
}

// Duration is the duration type: minutes(n), seconds(n); a string where a
// duration is expected is a type error.
type Duration struct {
	D time.Duration
}

// NewDuration builds one.
func NewDuration(d time.Duration) *Duration { return &Duration{D: d} }

// Type is "duration".
func (d *Duration) Type() string { return abi.TDuration }

// Freeze is a no-op.
func (d *Duration) Freeze() {}

// Truth is nonzero.
func (d *Duration) Truth() starlark.Bool { return starlark.Bool(d.D != 0) }

// Hash hashes the nanoseconds.
func (d *Duration) Hash() (uint32, error) { return starlark.MakeInt64(int64(d.D)).Hash() }

// String renders like Go.
func (d *Duration) String() string { return d.D.String() }

// Compare orders durations.
func (d *Duration) CompareSameType(op syntaxToken, y starlark.Value, depth int) (bool, error) {
	if other, ok := y.(*Duration); ok {
		return threeway(op, cmps.Compare(d.D, other.D)), nil
	}
	return false, fmt.Errorf("duration compared with %s", y.Type())
}

// Attr exposes seconds and minutes as numbers.
func (d *Duration) Attr(name string) (starlark.Value, error) {
	switch name {
	case "seconds":
		return starlark.Float(d.D.Seconds()), nil
	case "minutes":
		return starlark.Float(d.D.Minutes()), nil
	}
	return nil, nil
}

// AttrNames lists the attributes.
func (d *Duration) AttrNames() []string { return []string{"minutes", "seconds"} }

// Binary adds and subtracts durations; a string operand is refused.
func (d *Duration) Binary(op syntaxToken, y starlark.Value, side starlark.Side) (starlark.Value, error) {
	if side == starlark.Right {
		return nil, nil
	}
	var o *Duration
	switch other := y.(type) {
	case *Duration:
		o = other
	default:
		if op == tokenSub || op == tokenAdd {
			return nil, fmt.Errorf("unsupported binary op: duration %s %s (a duration is minutes(n) or seconds(n), not a string)", op, y.Type())
		}
		return nil, nil
	}
	if op == tokenAdd {
		return NewDuration(d.D + o.D), nil
	}
	if op == tokenSub {
		return NewDuration(d.D - o.D), nil
	}
	return nil, nil
}

// comparisons maps a comparison token to its test on a three-way result.
var comparisons = map[syntaxToken]func(cmp int) bool{
	tokenEQL: func(c int) bool { return c == 0 },
	tokenNEQ: func(c int) bool { return c != 0 },
	tokenLT:  func(c int) bool { return c < 0 },
	tokenLE:  func(c int) bool { return c <= 0 },
	tokenGT:  func(c int) bool { return c > 0 },
	tokenGE:  func(c int) bool { return c >= 0 },
}

// threeway evaluates a comparison from a three-way result.
func threeway(op syntaxToken, cmp int) bool {
	if test, ok := comparisons[op]; ok {
		return test(cmp)
	}
	return false
}

// struct(**kwargs) is a frozen record: the way std returns a value with
// attributes (stroppy.release(...), cols).
func structBuiltin(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	if len(args) > 0 {
		return nil, fmt.Errorf("struct: unexpected positional arguments")
	}
	fields := starlark.StringDict{}
	for _, kv := range kwargs {
		name, _ := starlark.AsString(kv[0])
		fields[name] = kv[1]
	}
	return NewObject(abi.TStruct, "", fields, nil, nil, Pos(thread)), nil
}

// Pos is the current Starlark position of the thread (zero when called
// from Go outside any Starlark frame).
func Pos(thread *starlark.Thread) abi.Position {
	if thread.CallStackDepth() < 2 {
		return abi.Position{}
	}
	p := thread.CallFrame(1).Pos
	return abi.Position{File: p.Filename(), Line: int(p.Line), Col: int(p.Col)}
}

// jsonModule is the standard json module of go.starlark.net.
func jsonModule() starlark.Value { return json.Module }

// Predeclared returns the values every file sees besides the standard
// builtins: struct and the standard json module.
func Predeclared() starlark.StringDict {
	return starlark.StringDict{
		"struct": starlark.NewBuiltin("struct", structBuiltin),
		"json":   jsonModule(),
	}
}

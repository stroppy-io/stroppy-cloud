// Package builtins is the Starlark side of the ABI: the values every
// primitive creates (objects, durations, records), the descriptor-driven
// argument checking and the modules handed to load("@test", ...).
package builtins

import (
	cmps "cmp"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"go.starlark.net/lib/json"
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

// Freeze is a no-operator: objects are built frozen.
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
	if value, ok := o.attrs[name]; ok {
		return value, nil
	}

	if value, ok := o.fields[name]; ok {
		return value, nil
	}

	return nil, nil
}

// AttrNames lists fields then attributes.
func (o *Object) AttrNames() []string {
	names := make([]string, 0, len(o.fields)+len(o.attrs))
	for name := range o.fields {
		names = append(names, name)
	}

	for name := range o.attrs {
		names = append(names, name)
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

// SetAttrs adds attributes (built after the object: methods bound to iter).
func (o *Object) SetAttrs(attrs starlark.StringDict) {
	for k, value := range attrs {
		o.attrs[k] = value
	}
}

// Pos is where the object was created.
func (o *Object) Pos() abi.Position { return o.pos }

// Iterate yields (name, value) pairs like a struct's items().
func (o *Object) Iterate() starlark.Iterator {
	names := o.AttrNames()

	return &objectIterator{names: names, o: o}
}

type objectIterator struct {
	names []string
	i     int
	o     *Object
}

func (iter *objectIterator) Next(out *starlark.Value) bool {
	if iter.i >= len(iter.names) {
		return false
	}

	name := iter.names[iter.i]

	value := iter.o.fields[name]
	if value == nil {
		value = iter.o.attrs[name]
	}

	*out = starlark.Tuple{starlark.String(name), value}
	iter.i++

	return true
}

func (iter *objectIterator) Done() {}

// SetPayload attaches the Go payload to an object value.
func SetPayload(o *Object, payload any) { o.payload = payload }

// AsObject casts a value to an Object of the wanted type name.
func AsObject(value starlark.Value, typ string) (*Object, bool) {
	if o, ok := value.(*Object); ok {
		return o, o.typ == typ
	}

	return nil, false
}

// AsList reads a list value (false for tuples and anything else).
func AsList(value starlark.Value) (*starlark.List, bool) {
	if l, ok := value.(*starlark.List); ok {
		return l, true
	}

	return nil, false
}

// AsPayload reads an object's payload as T when the value is an object
// carrying exactly that type (a column object carries a widget).
func AsPayload[T any](value starlark.Value) (T, bool) {
	var zero T

	if o, ok := value.(*Object); ok && o != nil {
		if out, is := o.payload.(T); is {
			return out, true
		}
	}

	return zero, false
}

// PayloadAs reads an object's payload as T: the type the object's kind
// carries (a step carries *abi.Step), so a miss is a programming error
// reported as such.
func PayloadAs[T any](value starlark.Value) (T, error) {
	var zero T

	if out, ok := AsPayload[T](value); ok {
		return out, nil
	}

	return zero, fmt.Errorf("internal: %s %w", value.Type(), errOtherPayload)
}

// ObjectsOf lists the objects of a type in an iterable (list or tuple).
func ObjectsOf(value starlark.Value, typ string) ([]*Object, error) {
	iter := starlark.Iterate(value)
	if iter == nil {
		return nil, fmt.Errorf("%w a list of %s, got %s", errExpected, typ, value.Type())
	}
	defer iter.Done()

	var (
		out  []*Object
		elem starlark.Value
	)

	for iter.Next(&elem) {
		o, ok := AsObject(elem, typ)
		if !ok {
			return nil, fmt.Errorf("%w %s, got %s", errExpected, typ, elem.Type())
		}

		out = append(out, o)
	}

	return out, nil
}

// Duration is the duration type: minutes(name), seconds(name); a string where a
// duration is expected is a type error.
type Duration struct {
	D time.Duration
}

// NewDuration builds one.
func NewDuration(d time.Duration) *Duration { return &Duration{D: d} }

// Type is "duration".
func (d *Duration) Type() string { return abi.TDuration }

// Freeze is a no-operator.
func (d *Duration) Freeze() {}

// Truth is nonzero.
func (d *Duration) Truth() starlark.Bool { return starlark.Bool(d.D != 0) }

// Hash hashes the nanoseconds.
func (d *Duration) Hash() (uint32, error) {
	hash, err := starlark.MakeInt64(int64(d.D)).Hash()
	if err != nil {
		return 0, fmt.Errorf("duration: %w", err)
	}

	return hash, nil
}

// String renders like Go.
func (d *Duration) String() string { return d.D.String() }

// Compare orders durations.
func (d *Duration) CompareSameType(operator syntaxToken, right starlark.Value, _ int) (bool, error) {
	if other, isDuration := right.(*Duration); isDuration {
		return threeway(operator, cmps.Compare(d.D, other.D)), nil
	}

	return false, fmt.Errorf("duration %w %s", errComparedWith, right.Type())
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
func (d *Duration) Binary(operator syntaxToken, right starlark.Value, side starlark.Side) (starlark.Value, error) {
	if side == starlark.Right {
		return nil, nil
	}

	other, isDuration := right.(*Duration)
	if !isDuration {
		if operator == tokenSub || operator == tokenAdd {
			return nil, fmt.Errorf(
				"%w: duration %s %s (a duration is minutes(n) or seconds(n), not a string)",
				errUnsupportedBinary, operator, right.Type(),
			)
		}

		return nil, nil
	}

	switch operator {
	case tokenAdd:
		return NewDuration(d.D + other.D), nil
	case tokenSub:
		return NewDuration(d.D - other.D), nil
	default:
		return nil, nil
	}
}

// threeway evaluates a comparison from a three-way result.
func threeway(operator syntaxToken, cmp int) bool {
	switch operator {
	case tokenEQL:
		return cmp == 0
	case tokenNEQ:
		return cmp != 0
	case tokenLT:
		return cmp < 0
	case tokenLE:
		return cmp <= 0
	case tokenGT:
		return cmp > 0
	case tokenGE:
		return cmp >= 0
	default:
		return false
	}
}

// Errors of the value types.
var (
	errStructPositional  = errors.New("struct: unexpected positional arguments")
	errOtherPayload      = errors.New("carries another payload")
	errExpected          = errors.New("expected")
	errComparedWith      = errors.New("compared with")
	errUnsupportedBinary = errors.New("unsupported binary op")
)

// structBuiltin is struct(**kwargs): a frozen record, the way std returns
// a value with attributes (stroppy.release(...), cols).
func structBuiltin(
	thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple,
) (starlark.Value, error) {
	if len(args) > 0 {
		return nil, errStructPositional
	}

	fields := starlark.StringDict{}

	for _, kv := range kwargs {
		name, _ := starlark.AsString(kv[0])
		fields[name] = kv[1]
	}

	return NewObject(abi.TStruct, "", fields, nil, nil, Pos(thread)), nil
}

// callerFrame is the frame below Pos's own: a call from Go outside any
// Starlark frame has no position to report.
const callerFrame = 2

// Pos is the current Starlark position of the thread (zero when called
// from Go outside any Starlark frame).
func Pos(thread *starlark.Thread) abi.Position {
	if thread.CallStackDepth() < callerFrame {
		return abi.Position{}
	}

	out := thread.CallFrame(1).Pos

	// The file as the editor opens it: a file executes under its place in
	// the closure (owner/name@version/path), a record names the file alone.
	file := out.Filename()
	if at := strings.LastIndexByte(file, '/'); at >= 0 {
		file = file[at+1:]
	}

	return abi.Position{File: file, Line: int(out.Line), Col: int(out.Col)}
}

// Owner is the address of the package whose file called a builtin: a file
// executes under its place in the closure (owner/name@version/path), and
// everything before the last slash is that package.
func Owner(thread *starlark.Thread) string {
	if thread.CallStackDepth() < callerFrame {
		return ""
	}

	file := thread.CallFrame(1).Pos.Filename()
	place := strings.LastIndexByte(file, '/')

	if place < 0 || !strings.Contains(file[:place], "@") {
		return ""
	}

	return file[:place]
}

// Predeclared returns the values every file sees besides the standard
// builtins: struct and the standard json module.
func Predeclared() starlark.StringDict {
	return starlark.StringDict{
		"struct": starlark.NewBuiltin("struct", structBuiltin),
		"json":   json.Module,
	}
}

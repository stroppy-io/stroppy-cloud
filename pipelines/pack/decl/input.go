package decl

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.starlark.net/starlark"
	"google.golang.org/protobuf/encoding/protojson"

	schemapb "github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// input.* build the same schemapb schema the product uses today: a field
// per input (Title, Desc, Group), Choice for enums, When for conditional
// fields, Default from the default, and the test's rules as form-wide
// CEL rules. Forms, validation and CEL stay as they are.

// Errors of the form.
var (
	errWantStr       = errors.New("want str")
	errOptionsOne    = errors.New("options: at least one")
	errOptionsKind   = errors.New("want list or dict")
	errNoPack        = errors.New("no pack")
	errFormNotBuilt  = errors.New("form not built")
	errNotStarlark   = errors.New("cannot express as a Starlark value")
	errWantSource    = errors.New("want a source or a measure")
	errWantWidget    = errors.New("want a widget, an input or a list of them")
	errWantReference = errors.New("want an input or a platform label")
)

// fieldOf builds one input's schemapb field from its arguments.
type fieldOf func(key string, args map[string]starlark.Value) (schemapb.FieldDef, error)

func inputBuiltin(kind string, build fieldOf) body {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		name := key(args)

		def, err := build(name, args)
		if err != nil {
			return nil, fmt.Errorf("input.%s %q: %w", kind, name, err)
		}

		input := &abi.Input{Key: name, Kind: kind, Pos: pos(thread)}
		if s, ok := starlark.AsString(args["when"]); ok && !builtins.IsNone(args["when"]) {
			input.When = s
		}

		if !builtins.IsNone(args["default"]) {
			input.HasDef = true
			input.Def = args["default"]
		} else if input.When == "" {
			// A field without a default must be filled in: required.
			def = required(def)
		}

		input.Field = common(def, name, input.When).Done()

		return obj(abi.TInput, name, args, input, thread), nil
	}
}

// common sets Title, Desc, Group and When on the field builders inputs use.
func common(def schemapb.FieldDef, name, when string) schemapb.FieldDef {
	desc, group, title := "Input "+name+".", schemapb.GroupName("Inputs"), name

	switch builder := def.(type) {
	case *schemapb.NumB[int64]:
		return builder.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.NumB[float64]:
		return builder.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.BoolB:
		return builder.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.StrB:
		return builder.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.ChoiceB:
		return builder.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.JSONB:
		return builder.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.DurationB:
		return builder.Title(title).Desc(desc).Group(group).When(when)
	}

	return def
}

// required marks a field required through the builder kinds inputs use.
func required(def schemapb.FieldDef) schemapb.FieldDef {
	switch builder := def.(type) {
	case *schemapb.NumB[int64]:
		return builder.Required()
	case *schemapb.NumB[float64]:
		return builder.Required()
	case *schemapb.BoolB:
		return builder.Required()
	case *schemapb.StrB:
		return builder.Required()
	case *schemapb.ChoiceB:
		return builder.Required()
	case *schemapb.JSONB:
		return builder.Required()
	case *schemapb.DurationB:
		return builder.Required()
	}

	return def
}

func optInt(value starlark.Value) (int, bool) {
	if builtins.IsNone(value) {
		return 0, false
	}

	return builtins.Int(value)
}

func optStr(value starlark.Value) (string, bool) {
	if builtins.IsNone(value) {
		return "", false
	}

	return starlark.AsString(value)
}

func optDur(value starlark.Value) (time.Duration, bool) {
	if builtins.IsNone(value) {
		return 0, false
	}

	return builtins.AsDuration(value)
}

func intInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Int64(schemapb.FieldName(name))
	if value, ok := optInt(args["min"]); ok {
		builder.Gte(int64(value))
	}

	if value, ok := optInt(args["max"]); ok {
		builder.Lte(int64(value))
	}

	if value, ok := optInt(args["default"]); ok {
		builder.Default(int64(value))
	}

	if s, ok := optStr(args["unit"]); ok {
		builder.Unit(s)
	}

	return builder, nil
}

func floatInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Double(schemapb.FieldName(name))
	if value, ok := builtins.Number(args["min"]); ok && !builtins.IsNone(args["min"]) {
		builder.Gte(value)
	}

	if value, ok := builtins.Number(args["max"]); ok && !builtins.IsNone(args["max"]) {
		builder.Lte(value)
	}

	if value, ok := builtins.Number(args["default"]); ok && !builtins.IsNone(args["default"]) {
		builder.Default(value)
	}

	return builder, nil
}

func boolInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Bool(schemapb.FieldName(name))
	if b, ok := boolOf(args["default"]); ok {
		builder.Default(b)
	}

	return builder, nil
}

func stringInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Str(schemapb.FieldName(name))

	if value, ok := optInt(args["min_len"]); ok && value >= 0 {
		builder.MinLen(uint64(value))
	}

	if value, ok := optInt(args["max_len"]); ok && value >= 0 {
		builder.MaxLen(uint64(value))
	}

	if s, ok := optStr(args["pattern"]); ok {
		builder.Pattern(s)
	}

	if s, ok := optStr(args["default"]); ok {
		builder.Default(s)
	}

	if b, ok := boolOf(args["secret"]); ok && b {
		builder.Secret()
	}

	return builder, nil
}

func choiceInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Choice(schemapb.FieldName(name))

	switch opts := args["options"].(type) {
	case *starlark.List:
		var vals []string

		for i := range opts.Len() {
			s, ok := starlark.AsString(opts.Index(i))
			if !ok {
				return nil, fmt.Errorf("options: got %s: %w", opts.Index(i).Type(), errWantStr)
			}

			vals = append(vals, s)
		}

		if len(vals) == 0 {
			return nil, errOptionsOne
		}

		builder.StrOpts(vals...)
	case *starlark.Dict:
		if opts.Len() == 0 {
			return nil, errOptionsOne
		}

		for _, item := range opts.Items() {
			value, ok := starlark.AsString(item[0])
			if !ok {
				return nil, fmt.Errorf("options: key: got %s: %w", item[0].Type(), errWantStr)
			}

			label, _ := starlark.AsString(item[1])
			builder.Opt(schemapb.StrV(value), label)
		}
	default:
		return nil, fmt.Errorf("options: got %s: %w", args["options"].Type(), errOptionsKind)
	}

	if s, ok := optStr(args["default"]); ok {
		builder.Default(schemapb.StrV(s))
	} else {
		builder.Default(builder.Done().GetChoice().GetOptions()[0].GetValue())
	}

	return builder, nil
}

func jsonInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.JSON(schemapb.FieldName(name))

	if value := args["default"]; !builtins.IsNone(value) {
		plain, err := builtins.Go(value)
		if err != nil {
			return nil, err
		}

		defaultValue, err := schemapb.FromGo(plain)
		if err != nil {
			return nil, fmt.Errorf("JSON default: %w", err)
		}

		builder.Default(defaultValue)
	}

	return builder, nil
}

func durationInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Duration(schemapb.FieldName(name))
	if d, ok := optDur(args["min"]); ok {
		builder.Gte(d)
	}

	if d, ok := optDur(args["max"]); ok {
		builder.Lte(d)
	}

	if d, ok := optDur(args["default"]); ok {
		builder.Default(d)
	}

	return builder, nil
}

func sizeInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Choice(schemapb.FieldName(name)).StrOpts(abi.Sizes()...)
	if s, ok := optStr(args["default"]); ok {
		builder.Default(schemapb.StrV(s))
	} else {
		builder.Default(schemapb.StrV("m"))
	}

	return builder, nil
}

// BuildSchema compiles the launch form of the test into test.Schema.
func BuildSchema(test *abi.Test) error {
	if test.Pack == nil {
		return fmt.Errorf("test %q: %w", test.Key, errNoPack)
	}

	mod, err := version.ParseModule(test.Pack.Name + "@v0")
	if err != nil {
		return err
	}

	ver, err := schemapb.ParseVersion("v" + test.Pack.Version)
	if err != nil {
		return err
	}

	builder := schemapb.NewSchema(schemapb.ID("pack", schemapb.SchemaName(mod.Owner+"."+mod.Name+"."+test.Key), ver)).
		Descr("Launch form of " + test.Address()).
		Strict()
	for _, input := range test.Inputs {
		builder.Fields(input.Field)
	}

	for _, rule := range test.Rules {
		builder.Rules(schemapb.Rule(rule.Expr, "rule "+rule.Key).ID(schemapb.RuleID(rule.Key)))
	}

	schema, err := builder.Build()
	if err != nil {
		return fmt.Errorf("test %q: form: %w", test.Key, err)
	}

	test.Schema = schema

	return nil
}

// Validate checks input values against the form and bakes them.
func Validate(test *abi.Test, values map[string]any) (*schemapb.Baked, *schemapb.ValidationResult, error) {
	if test.Schema == nil {
		return nil, nil, fmt.Errorf("test %q: %w", test.Key, errFormNotBuilt)
	}

	baked, vr, err := test.Schema.Bake(values)
	if err != nil {
		return nil, nil, fmt.Errorf("test %q: %w", test.Key, err)
	}

	return baked, vr, nil
}

// Defaults are the input defaults as plain values ({} when none).
func Defaults(test *abi.Test) (map[string]any, error) {
	out := map[string]any{}

	for _, input := range test.Inputs {
		if !input.HasDef {
			continue
		}

		value, err := builtins.Go(input.Def)
		if err != nil {
			d, isDuration := builtins.AsDuration(input.Def)
			if !isDuration {
				return nil, fmt.Errorf("input %q: default: %w", input.Key, err)
			}

			value = d
		}

		out[input.Key] = value
	}

	return out, nil
}

// HasRequired reports whether the test has an input without a default: one
// the launch must fill in.
func HasRequired(test *abi.Test) bool {
	for _, input := range test.Inputs {
		if !input.HasDef {
			return true
		}
	}

	return false
}

// Record builds the i record from baked values.
func Record(baked *schemapb.Baked) (starlark.StringDict, error) {
	out := starlark.StringDict{}
	if baked.GetValues() == nil {
		return out, nil
	}

	for name, value := range baked.GetValues().GetFields() {
		val, err := FromGo(value.ToGo())
		if err != nil {
			return nil, fmt.Errorf("input %q: %w", name, err)
		}

		out[name] = val
	}

	return out, nil
}

// FromGo converts a plain Go value to Starlark (durations included).
func FromGo(plain any) (starlark.Value, error) {
	switch value := plain.(type) {
	case []any:
		return fromGoList(value)
	case map[string]any:
		return fromGoDict(value)
	}

	if scalar, ok := scalarFromGo(plain); ok {
		return scalar, nil
	}

	return nil, fmt.Errorf("%w: %T", errNotStarlark, plain)
}

// scalarFromGo converts a scalar; ok is false for every other type.
func scalarFromGo(plain any) (starlark.Value, bool) {
	switch value := plain.(type) {
	case nil:
		return starlark.None, true
	case bool:
		return starlark.Bool(value), true
	case int:
		return starlark.MakeInt(value), true
	case int32:
		return starlark.MakeInt64(int64(value)), true
	case int64:
		return starlark.MakeInt64(value), true
	case uint64:
		return starlark.MakeUint64(value), true
	case float32:
		return starlark.Float(value), true
	case float64:
		return starlark.Float(value), true
	case string:
		return starlark.String(value), true
	case time.Duration:
		return builtins.NewDuration(value), true
	}

	return nil, false
}

func fromGoList(items []any) (starlark.Value, error) {
	out := make([]starlark.Value, 0, len(items))
	for _, item := range items {
		val, err := FromGo(item)
		if err != nil {
			return nil, err
		}

		out = append(out, val)
	}

	return starlark.NewList(out), nil
}

func fromGoDict(fields map[string]any) (starlark.Value, error) {
	out := starlark.NewDict(len(fields))
	for name, field := range fields {
		val, err := FromGo(field)
		if err != nil {
			return nil, err
		}

		if err := out.SetKey(starlark.String(name), val); err != nil {
			return nil, fmt.Errorf("field %q: %w", name, err)
		}
	}

	return out, nil
}

// SchemaJSON is the form as protoJSON for the manifest.
func SchemaJSON(test *abi.Test) (json.RawMessage, error) {
	if test.Schema == nil {
		return nil, nil
	}

	raw, err := protojson.Marshal(test.Schema)

	return json.RawMessage(raw), err
}

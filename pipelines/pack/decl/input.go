package decl

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"go.starlark.net/starlark"
	"google.golang.org/protobuf/encoding/protojson"

	schemapb "github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// input.* build the launch form as a schemapb schema: every kind and field
// option of schemapb a form needs (bounds, sets, formats, optional values,
// groups, field rules, normalization, objects, lists, maps and oneofs) is a
// parameter of input.*. Titles and descriptions are the package's texts
// (inputs.<path>, groups.<group>), not part of the schema.

// Errors of the form.
var (
	errWantStr        = errors.New("want str")
	errOptionsOne     = errors.New("options: at least one")
	errOptionsKind    = errors.New("want list or dict")
	errNoPack         = errors.New("no pack")
	errFormNotBuilt   = errors.New("form not built")
	errNotStarlark    = errors.New("cannot express as a Starlark value")
	errWantSource     = errors.New("want a source or a measure")
	errWantWidget     = errors.New("want a widget, an input or a list of them")
	errWantReference  = errors.New("want an input or a platform label")
	errGroupKey       = errors.New("group: want [a-z][a-z0-9_]*")
	errFieldsOne      = errors.New("fields: at least one field")
	errVariantsOne    = errors.New("variants: at least one variant")
	errDuplicateField = errors.New("duplicate field")
	errNestedDefault  = errors.New("the default of a nested list, map or oneof is the parent's default")
	errWantInput      = errors.New("want input")
)

// groupKey is a form section key: texts groups.<key>.
var groupKey = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Parameters of input.* the builders read.
const (
	argDefault = "default"
	argMin     = "min"
	argMax     = "max"
	argGt      = "gt"
	argLt      = "lt"
)

// fieldOf builds one input's schemapb field from its arguments.
type fieldOf func(key string, args map[string]starlark.Value) (schemapb.FieldDef, error)

// compound reports a kind whose default lives on the input, not in the
// schema: the schema has no default for a list, a map or a oneof.
func compound(kind string) bool {
	return kind == "list" || kind == "map" || kind == "oneof"
}

func inputBuiltin(kind string, build fieldOf) body {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		name := key(args)

		input, err := buildInput(kind, name, args, build)
		if err != nil {
			return nil, fmt.Errorf("input.%s %q: %w", kind, name, err)
		}

		input.Pos = pos(thread)

		return obj(abi.TInput, name, args, input, thread), nil
	}
}

func buildInput(kind, name string, args map[string]starlark.Value, build fieldOf) (*abi.Input, error) {
	def, err := build(name, args)
	if err != nil {
		return nil, err
	}

	input := &abi.Input{Key: name, Kind: kind}
	if s, ok := optStr(args["when"]); ok {
		input.When = s
	}

	field := def.Done()
	if err := fieldOptions(field, name, args); err != nil {
		return nil, err
	}

	switch {
	case !builtins.IsNone(args[argDefault]):
		input.HasDef, input.Def = true, args[argDefault]
	case kind == "object":
		// An object without a default is its fields' defaults.
		input.HasDef, input.Def = true, starlark.NewDict(0)
	case !field.GetNullable() && input.When == "":
		// A field without a default must be filled in: required.
		field.Required = true
	}

	input.Field = field

	return input, nil
}

// fieldOptions sets the options every kind shares on the field.
func fieldOptions(field *schemapb.Schema_Field, name string, args map[string]starlark.Value) error {
	field.Title = &name
	field.Nullable = boolean(args, "optional")
	field.Immutable = boolean(args, "immutable")
	field.Deprecated = boolean(args, "deprecated")
	field.Secret = field.GetSecret() || boolean(args, "secret")

	if s, ok := optStr(args["group"]); ok {
		if !groupKey.MatchString(s) {
			return fmt.Errorf("%q: %w", s, errGroupKey)
		}

		field.Group = &s
	}

	for _, opt := range []struct {
		name string
		to   **string
	}{{"unit", &field.Unit}, {"when", &field.When}, {"normalize", &field.Normalize}} {
		if s, ok := optStr(args[opt.name]); ok {
			*opt.to = &s
		}
	}

	rules, err := list[*abi.Rule](args["rules"], abi.TRule)
	if err != nil {
		return fmt.Errorf("rules: %w", err)
	}

	for _, rule := range rules {
		field.Rules = append(field.Rules, schemapb.Rule(rule.Expr, "rule "+rule.Key).ID(schemapb.RuleID(rule.Key)).Done())
	}

	examples, err := schemaValues(args["examples"])
	if err != nil {
		return fmt.Errorf("examples: %w", err)
	}

	field.Examples = examples

	return nil
}

// schemaValues converts a Starlark list to schema values (none for None).
func schemaValues(value starlark.Value) ([]*schemapb.Value, error) {
	items, ok := builtins.AsList(value)
	if !ok {
		return nil, nil
	}

	out := make([]*schemapb.Value, 0, items.Len())
	for i := range items.Len() {
		v, err := schemaValue(items.Index(i))
		if err != nil {
			return nil, err
		}

		out = append(out, v)
	}

	return out, nil
}

func schemaValue(value starlark.Value) (*schemapb.Value, error) {
	plain, err := builtins.Go(value)
	if err != nil {
		return nil, err
	}

	return schemapb.FromGo(plain)
}

func optInt(value starlark.Value) (int, bool) {
	if builtins.IsNone(value) {
		return 0, false
	}

	return builtins.Int(value)
}

func optNum(value starlark.Value) (float64, bool) {
	if builtins.IsNone(value) {
		return 0, false
	}

	return builtins.Number(value)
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

// ints reads a list of integers (none for None).
func ints(value starlark.Value) []int64 {
	items, ok := builtins.AsList(value)
	if !ok {
		return nil
	}

	out := make([]int64, 0, items.Len())
	for i := range items.Len() {
		if n, isInt := builtins.Int(items.Index(i)); isInt {
			out = append(out, int64(n))
		}
	}

	return out
}

// strs reads a list of strings (none for None).
func strs(value starlark.Value) []string {
	items, ok := builtins.AsList(value)
	if !ok {
		return nil
	}

	out := make([]string, 0, items.Len())
	for i := range items.Len() {
		if s, isStr := starlark.AsString(items.Index(i)); isStr {
			out = append(out, s)
		}
	}

	return out
}

func intInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Int64(schemapb.FieldName(name))
	for _, bound := range []struct {
		arg string
		set func(int64) *schemapb.NumB[int64]
	}{
		{argMin, builder.Gte},
		{argMax, builder.Lte},
		{argGt, builder.Gt},
		{argLt, builder.Lt},
		{argDefault, builder.Default},
		{"multiple_of", builder.MultipleOf},
	} {
		if value, ok := optInt(args[bound.arg]); ok {
			bound.set(int64(value))
		}
	}

	if values := ints(args["one_of"]); len(values) > 0 {
		builder.In(values...)
	}

	if values := ints(args["not_in"]); len(values) > 0 {
		builder.NotIn(values...)
	}

	return builder, nil
}

func floatInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Double(schemapb.FieldName(name))
	for _, bound := range []struct {
		arg string
		set func(float64) *schemapb.FloatB[float64]
	}{
		{argMin, builder.Gte},
		{argMax, builder.Lte},
		{argGt, builder.Gt},
		{argLt, builder.Lt},
		{argDefault, builder.Default},
	} {
		if value, ok := optNum(args[bound.arg]); ok {
			bound.set(value)
		}
	}

	return builder, nil
}

func boolInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Bool(schemapb.FieldName(name))
	if b, ok := boolOf(args[argDefault]); ok {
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

	if s, ok := optStr(args["format"]); ok {
		builder.Format(schemapb.Format(s))
	}

	if values := strs(args["one_of"]); len(values) > 0 {
		builder.In(values...)
	}

	if values := strs(args["not_in"]); len(values) > 0 {
		builder.NotIn(values...)
	}

	if s, ok := optStr(args[argDefault]); ok {
		builder.Default(s)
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

	switch s, ok := optStr(args[argDefault]); {
	case ok:
		builder.Default(schemapb.StrV(s))
	case !boolean(args, "optional"):
		builder.Default(builder.Done().GetChoice().GetOptions()[0].GetValue())
	}

	return builder, nil
}

func jsonInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.JSON(schemapb.FieldName(name))

	if value := args[argDefault]; !builtins.IsNone(value) {
		defaultValue, err := schemaValue(value)
		if err != nil {
			return nil, fmt.Errorf("JSON default: %w", err)
		}

		builder.Default(defaultValue)
	}

	return builder, nil
}

func durationInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Duration(schemapb.FieldName(name))
	for _, bound := range []struct {
		arg string
		set func(time.Duration) *schemapb.DurationB
	}{
		{argMin, builder.Gte},
		{argMax, builder.Lte},
		{argGt, builder.Gt},
		{argLt, builder.Lt},
		{argDefault, builder.Default},
	} {
		if d, ok := optDur(args[bound.arg]); ok {
			bound.set(d)
		}
	}

	return builder, nil
}

func sizeInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	builder := schemapb.Choice(schemapb.FieldName(name)).StrOpts(abi.Sizes()...)
	if s, ok := optStr(args[argDefault]); ok {
		builder.Default(schemapb.StrV(s))
	} else {
		builder.Default(schemapb.StrV("m"))
	}

	return builder, nil
}

// nested reads the inputs nested in a compound input: their fields, with
// unique keys; a nested list, map or oneof takes no default of its own.
func nested(value starlark.Value) ([]schemapb.FieldDef, error) {
	inputs, err := list[*abi.Input](value, abi.TInput)
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	out := make([]schemapb.FieldDef, 0, len(inputs))

	for _, input := range inputs {
		if seen[input.Key] {
			return nil, fmt.Errorf("%q: %w", input.Key, errDuplicateField)
		}

		if input.HasDef && compound(input.Kind) {
			return nil, fmt.Errorf("%q: %w", input.Key, errNestedDefault)
		}

		seen[input.Key] = true
		out = append(out, input.Field)
	}

	return out, nil
}

// nestedOne reads a single nested input.
func nestedOne(value starlark.Value) (*abi.Input, error) {
	fields, err := nested(starlark.NewList([]starlark.Value{value}))
	if err != nil {
		return nil, err
	}

	if len(fields) != 1 {
		return nil, errWantInput
	}

	in, err := builtins.PayloadAs[*abi.Input](value)
	if err != nil {
		return nil, fmt.Errorf("got %s: %w", value.Type(), errWantInput)
	}

	return in, nil
}

func objectInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	fields, err := nested(args["fields"])
	if err != nil {
		return nil, fmt.Errorf("fields: %w", err)
	}

	if len(fields) == 0 {
		return nil, errFieldsOne
	}

	builder := schemapb.Object(schemapb.FieldName(name), fields...)
	if b, ok := boolOf(args["strict"]); !ok || b {
		builder.Strict()
	}

	def := &schemapb.StructValue{}

	if value := args[argDefault]; !builtins.IsNone(value) {
		given, err := schemaValue(value)
		if err != nil {
			return nil, fmt.Errorf("default: %w", err)
		}

		def = given.GetStructValue()
	}

	builder.Done().GetObject().Default = def

	return builder, nil
}

func listInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	item, err := nestedOne(args["item"])
	if err != nil {
		return nil, fmt.Errorf("item: %w", err)
	}

	builder := schemapb.List(schemapb.FieldName(name), item.Field)
	if value, ok := optInt(args["min_items"]); ok && value >= 0 {
		builder.MinItems(uint64(value))
	}

	if value, ok := optInt(args["max_items"]); ok && value >= 0 {
		builder.MaxItems(uint64(value))
	}

	if boolean(args, "unique") {
		builder.Unique()
	}

	if s, ok := optStr(args["count"]); ok {
		builder.Count(s)
	}

	return builder, nil
}

func mapInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	value, err := nestedOne(args["value"])
	if err != nil {
		return nil, fmt.Errorf("value: %w", err)
	}

	builder := schemapb.MapOf(schemapb.FieldName(name), value.Field)

	if n, ok := optInt(args["min_entries"]); ok && n >= 0 {
		builder.MinEntries(uint64(n))
	}

	if n, ok := optInt(args["max_entries"]); ok && n >= 0 {
		builder.MaxEntries(uint64(n))
	}

	return builder, nil
}

func oneofInput(name string, args map[string]starlark.Value) (schemapb.FieldDef, error) {
	discriminator, _ := starlark.AsString(args["discriminator"])
	builder := schemapb.OneOf(schemapb.FieldName(name), schemapb.FieldName(discriminator))

	var variants []starlark.Tuple

	switch dict := args["variants"].(type) {
	case *starlark.Dict:
		variants = dict.Items()
	default:
		return nil, errVariantsOne
	}

	if len(variants) == 0 {
		return nil, errVariantsOne
	}

	for _, item := range variants {
		key, _ := starlark.AsString(item[0])

		fields, err := nested(item[1])
		if err != nil {
			return nil, fmt.Errorf("variant %q: %w", key, err)
		}

		builder.Variant(schemapb.VariantKey(key), fields...)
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
		if input.Field.GetRequired() {
			return true
		}
	}

	return false
}

// Record builds the i record from baked values: a field per input, None
// for an input or a nested field that stayed unset.
func Record(test *abi.Test, baked *schemapb.Baked) (starlark.StringDict, error) {
	values := map[string]any{}
	for name, value := range baked.GetValues().GetFields() {
		values[name] = value.ToGo()
	}

	fields := make([]*schemapb.Schema_Field, 0, len(test.Inputs))
	for _, input := range test.Inputs {
		fields = append(fields, input.Field)
	}

	fillUnset(fields, values)

	out := starlark.StringDict{}

	for name, value := range values {
		val, err := FromGo(value)
		if err != nil {
			return nil, fmt.Errorf("input %q: %w", name, err)
		}

		out[name] = val
	}

	return out, nil
}

// fillUnset sets every field of fields absent from values to nil, and does
// the same inside the objects, list items, map values and oneof variants
// the values hold.
func fillUnset(fields []*schemapb.Schema_Field, values map[string]any) {
	for _, field := range fields {
		value, set := values[field.GetName()]
		if !set {
			values[field.GetName()] = nil

			continue
		}

		fillValue(field, value)
	}
}

func fillValue(field *schemapb.Schema_Field, value any) {
	switch typed := value.(type) {
	case map[string]any:
		switch {
		case field.GetObject() != nil:
			fillUnset(field.GetObject().GetSchema().GetFields(), typed)
		case field.GetOneOf() != nil:
			variant := fmt.Sprint(typed[field.GetOneOf().GetDiscriminator()])
			fillUnset(field.GetOneOf().GetVariants()[variant].GetFields(), typed)
		case field.GetMap() != nil:
			for _, entry := range typed {
				fillEntry(field.GetMap(), entry)
			}
		}
	case []any:
		if items := field.GetList().GetItems(); len(items) > 0 {
			for _, item := range typed {
				fillValue(items[0], item)
			}
		}
	}
}

func fillEntry(m *schemapb.Schema_Field_Map, entry any) {
	fillValue(m.GetValueField(), entry)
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

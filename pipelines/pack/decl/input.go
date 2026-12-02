package decl

import (
	"encoding/json"
	"fmt"
	"time"

	schemapb "github.com/gopherex/schemapb/go/schemapb"
	"go.starlark.net/starlark"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// input.* build the same schemapb schema the product uses today: a field
// per input (Title, Desc, Group), Choice for enums, When for conditional
// fields, Default from the default, and the test's rules as form-wide
// CEL rules. Forms, validation and CEL stay as they are.

// fieldOf builds one input's schemapb field from its arguments.
type fieldOf func(key string, a map[string]starlark.Value) (schemapb.FieldDef, error)

func inputBuiltin(kind string, field fieldOf) func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
	return func(thread *starlark.Thread, a map[string]starlark.Value) (starlark.Value, error) {
		k := key(a)
		def, err := field(k, a)
		if err != nil {
			return nil, fmt.Errorf("input.%s %q: %w", kind, k, err)
		}
		in := &abi.Input{Key: k, Kind: kind, Pos: pos(thread)}
		if s, ok := starlark.AsString(a["when"]); ok && !builtins.IsNone(a["when"]) {
			in.When = s
		}
		if !builtins.IsNone(a["default"]) {
			in.HasDef = true
			in.Def = a["default"]
		} else if in.When == "" {
			// A field without a default must be filled in: required.
			def = required(def)
		}
		in.Field = common(def, k, in.When).Done()
		return obj(abi.TInput, k, a, in, thread), nil
	}
}

// common sets Title, Desc, Group and When on the field builders inputs use.
func common(def schemapb.FieldDef, k, when string) schemapb.FieldDef {
	desc, group, title := "Input "+k+".", schemapb.GroupName("Inputs"), k
	switch f := def.(type) {
	case *schemapb.NumB[int64]:
		return f.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.NumB[float64]:
		return f.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.BoolB:
		return f.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.StrB:
		return f.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.ChoiceB:
		return f.Title(title).Desc(desc).Group(group).When(when)
	case *schemapb.DurationB:
		return f.Title(title).Desc(desc).Group(group).When(when)
	}
	return def
}

// required marks a field required through the builder kinds inputs use.
func required(def schemapb.FieldDef) schemapb.FieldDef {
	switch f := def.(type) {
	case *schemapb.NumB[int64]:
		return f.Required()
	case *schemapb.NumB[float64]:
		return f.Required()
	case *schemapb.BoolB:
		return f.Required()
	case *schemapb.StrB:
		return f.Required()
	case *schemapb.ChoiceB:
		return f.Required()
	case *schemapb.DurationB:
		return f.Required()
	}
	return def
}

func optInt(v starlark.Value) (int, bool) {
	if builtins.IsNone(v) {
		return 0, false
	}
	return builtins.Int(v)
}

func optStr(v starlark.Value) (string, bool) {
	if builtins.IsNone(v) {
		return "", false
	}
	return starlark.AsString(v)
}

func optDur(v starlark.Value) (time.Duration, bool) {
	if builtins.IsNone(v) {
		return 0, false
	}
	return builtins.AsDuration(v)
}

func intInput(k string, a map[string]starlark.Value) (schemapb.FieldDef, error) {
	f := schemapb.Int64(schemapb.FieldName(k))
	if v, ok := optInt(a["min"]); ok {
		f.Gte(int64(v))
	}
	if v, ok := optInt(a["max"]); ok {
		f.Lte(int64(v))
	}
	if v, ok := optInt(a["default"]); ok {
		f.Default(int64(v))
	}
	if s, ok := optStr(a["unit"]); ok {
		f.Unit(s)
	}
	return f, nil
}

func floatInput(k string, a map[string]starlark.Value) (schemapb.FieldDef, error) {
	f := schemapb.Double(schemapb.FieldName(k))
	if v, ok := builtins.Number(a["min"]); ok && !builtins.IsNone(a["min"]) {
		f.Gte(v)
	}
	if v, ok := builtins.Number(a["max"]); ok && !builtins.IsNone(a["max"]) {
		f.Lte(v)
	}
	if v, ok := builtins.Number(a["default"]); ok && !builtins.IsNone(a["default"]) {
		f.Default(v)
	}
	return f, nil
}

func boolInput(k string, a map[string]starlark.Value) (schemapb.FieldDef, error) {
	f := schemapb.Bool(schemapb.FieldName(k))
	if b, ok := boolOf(a["default"]); ok {
		f.Default(b)
	}
	return f, nil
}

func stringInput(k string, a map[string]starlark.Value) (schemapb.FieldDef, error) {
	f := schemapb.Str(schemapb.FieldName(k))
	if v, ok := optInt(a["min_len"]); ok {
		if v >= 0 {
			f.MinLen(uint64(v))
		}
	}
	if v, ok := optInt(a["max_len"]); ok {
		if v >= 0 {
			f.MaxLen(uint64(v))
		}
	}
	if s, ok := optStr(a["pattern"]); ok {
		f.Pattern(s)
	}
	if s, ok := optStr(a["default"]); ok {
		f.Default(s)
	}
	if b, ok := boolOf(a["secret"]); ok && b {
		f.Secret()
	}
	return f, nil
}

func choiceInput(k string, a map[string]starlark.Value) (schemapb.FieldDef, error) {
	f := schemapb.Choice(schemapb.FieldName(k))
	switch opts := a["options"].(type) {
	case *starlark.List:
		var vals []string
		for i := range opts.Len() {
			s, ok := starlark.AsString(opts.Index(i))
			if !ok {
				return nil, fmt.Errorf("options: got %s, want str", opts.Index(i).Type())
			}
			vals = append(vals, s)
		}
		if len(vals) == 0 {
			return nil, fmt.Errorf("options: at least one")
		}
		f.StrOpts(vals...)
	case *starlark.Dict:
		if opts.Len() == 0 {
			return nil, fmt.Errorf("options: at least one")
		}
		for _, kv := range opts.Items() {
			v, ok := starlark.AsString(kv[0])
			if !ok {
				return nil, fmt.Errorf("options: key: got %s, want str", kv[0].Type())
			}
			label, _ := starlark.AsString(kv[1])
			f.Opt(schemapb.StrV(v), label)
		}
	default:
		return nil, fmt.Errorf("options: got %s, want list or dict", a["options"].Type())
	}
	if s, ok := optStr(a["default"]); ok {
		f.Default(schemapb.StrV(s))
	} else {
		f.Default(f.Done().GetChoice().GetOptions()[0].GetValue())
	}
	return f, nil
}

func durationInput(k string, a map[string]starlark.Value) (schemapb.FieldDef, error) {
	f := schemapb.Duration(schemapb.FieldName(k))
	if d, ok := optDur(a["min"]); ok {
		f.Gte(d)
	}
	if d, ok := optDur(a["max"]); ok {
		f.Lte(d)
	}
	if d, ok := optDur(a["default"]); ok {
		f.Default(d)
	}
	return f, nil
}

func sizeInput(k string, a map[string]starlark.Value) (schemapb.FieldDef, error) {
	f := schemapb.Choice(schemapb.FieldName(k)).StrOpts(abi.Sizes...)
	if s, ok := optStr(a["default"]); ok {
		f.Default(schemapb.StrV(s))
	} else {
		f.Default(schemapb.StrV("m"))
	}
	return f, nil
}

// BuildSchema compiles the launch form of the test into t.Schema.
func BuildSchema(t *abi.Test) error {
	if t.Pack == nil {
		return fmt.Errorf("test %q: no pack", t.Key)
	}
	mod, err := version.ParseModule(t.Pack.Name + "@v0")
	if err != nil {
		return err
	}
	ver, err := schemapb.ParseVersion("v" + t.Pack.Version)
	if err != nil {
		return err
	}
	b := schemapb.NewSchema(schemapb.ID("pack", schemapb.SchemaName(mod.Owner+"."+mod.Name+"."+t.Key), ver)).
		Descr("Launch form of " + t.Address()).
		Strict()
	for _, in := range t.Inputs {
		b.Fields(in.Field)
	}
	for _, r := range t.Rules {
		b.Rules(schemapb.Rule(r.Expr, "rule "+r.Key).ID(schemapb.RuleID(r.Key)))
	}
	s, err := b.Build()
	if err != nil {
		return fmt.Errorf("test %q: form: %w", t.Key, err)
	}
	t.Schema = s
	return nil
}

// Validate checks input values against the form and bakes them.
func Validate(t *abi.Test, values map[string]any) (*schemapb.Baked, *schemapb.ValidationResult, error) {
	if t.Schema == nil {
		return nil, nil, fmt.Errorf("test %q: form not built", t.Key)
	}
	baked, vr, err := t.Schema.Bake(values)
	if err != nil {
		return nil, nil, fmt.Errorf("test %q: %w", t.Key, err)
	}
	return baked, vr, nil
}

// Defaults are the input defaults as plain values ({} when none).
func Defaults(t *abi.Test) (map[string]any, error) {
	out := map[string]any{}
	for _, in := range t.Inputs {
		if !in.HasDef {
			continue
		}
		v, err := builtins.Go(in.Def)
		if err != nil {
			if d, ok := builtins.AsDuration(in.Def); ok {
				v = d
			} else {
				return nil, fmt.Errorf("input %q: default: %w", in.Key, err)
			}
		}
		out[in.Key] = v
	}
	return out, nil
}

// Record builds the i record from baked values.
func Record(baked *schemapb.Baked) (starlark.StringDict, error) {
	out := starlark.StringDict{}
	if baked.GetValues() == nil {
		return out, nil
	}
	for k, v := range baked.GetValues().GetFields() {
		val, err := FromGo(v.ToGo())
		if err != nil {
			return nil, fmt.Errorf("input %q: %w", k, err)
		}
		out[k] = val
	}
	return out, nil
}

// FromGo converts a plain Go value to Starlark (durations included).
func FromGo(x any) (starlark.Value, error) {
	switch v := x.(type) {
	case nil:
		return starlark.None, nil
	case bool:
		return starlark.Bool(v), nil
	case int:
		return starlark.MakeInt(v), nil
	case int32:
		return starlark.MakeInt64(int64(v)), nil
	case int64:
		return starlark.MakeInt64(v), nil
	case uint64:
		return starlark.MakeUint64(v), nil
	case float32:
		return starlark.Float(v), nil
	case float64:
		return starlark.Float(v), nil
	case string:
		return starlark.String(v), nil
	case time.Duration:
		return builtins.NewDuration(v), nil
	case []any:
		out := make([]starlark.Value, 0, len(v))
		for _, e := range v {
			ev, err := FromGo(e)
			if err != nil {
				return nil, err
			}
			out = append(out, ev)
		}
		return starlark.NewList(out), nil
	case map[string]any:
		out := starlark.NewDict(len(v))
		for k, e := range v {
			ev, err := FromGo(e)
			if err != nil {
				return nil, err
			}
			if err := out.SetKey(starlark.String(k), ev); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("cannot express %T as a Starlark value", x)
}

// SchemaJSON is the form as protoJSON for the manifest.
func SchemaJSON(t *abi.Test) (json.RawMessage, error) {
	if t.Schema == nil {
		return nil, nil
	}
	raw, err := protojson.Marshal(t.Schema)
	return json.RawMessage(raw), err
}

package decl

import (
	"testing"

	"github.com/stretchr/testify/require"
	starlarkjson "go.starlark.net/lib/json"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// formSrc declares every input kind and every field option of the form.
const formSrc = `pack(name="acme/form",version="0.1.0",abi=1,exports=["x.star"])
iso = input.choice("tx_isolation", ["read_committed", "serializable"], optional = True, group = "transactions")
retries = input.int("retry_attempts", min = 1, max = 100, default = 3, group = "transactions", unit = "attempts",
                    rules = [rule("this != 13", "unlucky")])
ratio = input.float("ratio", gt = 0, lt = 1, default = 0.5)
name = input.string("name", one_of = ["a", "b"], default = "a", examples = ["a"])
segment = input.object("segment", fields = [
    input.int("vus", min = 1, default = 8),
    input.choice("executor", ["constant_vus", "iterations"], default = "constant_vus"),
    input.int("iterations", min = 1, optional = True, when = "true"),
], rules = [rule("this.vus > 0", "segment_vus")])
segments = input.list("segments", item = segment, min_items = 1, max_items = 8, default = [{"vus": 16}], group = "load")
mode = input.oneof("mode", discriminator = "kind", default = {"kind": "power"}, variants = {
    "power": [input.int("streams", min = 1, default = 1)],
    "throughput": [],
})
labels = input.map("labels", value = input.string("label", max_len = 8, rules = [rule("size(this) > 0", "label_set")]),
                   default = {})
def stand(i, env):
    return []
def run(ctx, i, st):
    pass
x = test("x", inputs = [iso, retries, ratio, name, segments, mode, labels], stand = stand, run = run)
`

func formTest(t *testing.T) *abi.Test {
	t.Helper()
	globals := exec(t, formSrc)
	test, ok := TestOf(globals["x"])
	require.True(t, ok)
	test.Pack, _ = PackOf(globals["@pack"])
	require.NoError(t, BuildSchema(test))
	return test
}

func TestFormFieldOptions(t *testing.T) {
	t.Parallel()
	test := formTest(t)
	iso := test.Input("tx_isolation").Field
	require.True(t, iso.GetNullable())
	require.False(t, iso.GetRequired())
	require.Equal(t, "transactions", iso.GetGroup())
	require.Empty(t, iso.GetDescription())
	retries := test.Input("retry_attempts").Field
	require.Equal(t, "attempts", retries.GetUnit())
	require.Equal(t, "unlucky", retries.GetRules()[0].GetId())
	require.Equal(t, []string{"transactions"}, test.Input("tx_isolation").Groups())
	segments := test.Input("segments")
	require.Equal(t, "load", segments.Field.GetGroup())
	require.Equal(t, []string{"segments", "segments.executor", "segments.iterations", "segments.vus"}, segments.Paths())
	require.Equal(t, []string{"mode", "mode.power", "mode.streams", "mode.throughput"}, test.Input("mode").Paths())
	require.Equal(t, []string{"labels"}, test.Input("labels").Paths())
	require.Equal(t, []string{"segment_vus"}, segments.RuleKeys(), "a list item's own rules need texts")
	require.Equal(t, []string{"label_set"}, test.Input("labels").RuleKeys(), "a map value's own rules need texts")
}

func TestFormRecord(t *testing.T) {
	t.Parallel()
	test := formTest(t)
	record, err := InputsFrom(test, nil)
	require.NoError(t, err)
	require.Equal(t, starlark.None, attr(t, record, "tx_isolation"))
	require.Equal(t, "3", attr(t, record, "retry_attempts").String())
	require.JSONEq(t, `[{"vus": 16, "executor": "constant_vus", "iterations": null}]`, jsonOf(t, attr(t, record, "segments")))
	require.JSONEq(t, `{"kind": "power", "streams": 1}`, jsonOf(t, attr(t, record, "mode")))
	set, err := InputsFrom(test, map[string]any{"tx_isolation": "serializable", "mode": map[string]any{"kind": "throughput"}})
	require.NoError(t, err)
	require.Equal(t, `"serializable"`, attr(t, set, "tx_isolation").String())
	require.JSONEq(t, `{"kind": "throughput"}`, jsonOf(t, attr(t, set, "mode")))
}

func TestFormRefusals(t *testing.T) {
	t.Parallel()
	test := formTest(t)
	cases := []struct {
		name   string
		values map[string]any
		path   string
	}{
		{"field rule", map[string]any{"retry_attempts": 13}, "retry_attempts"},
		{"exclusive bound", map[string]any{"ratio": 1.0}, "ratio"},
		{"one of", map[string]any{"name": "c"}, "name"},
		{"nested bound", map[string]any{"segments": []any{map[string]any{"vus": 0}}}, "segments[0].vus"},
		{"min items", map[string]any{"segments": []any{}}, "segments"},
		{"variant field", map[string]any{"mode": map[string]any{"kind": "power", "streams": 0}}, "mode.streams"},
		{"map value", map[string]any{"labels": map[string]any{"k": "too-long-label"}}, "labels.k"},
		{"strict object", map[string]any{"segments": []any{map[string]any{"nope": 1}}}, "segments[0].nope"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := InputsFrom(test, tc.values)
			var invalid *InputValidationError
			require.ErrorAs(t, err, &invalid)
			var paths []string
			for _, e := range invalid.Report.GetErrors() {
				paths = append(paths, e.GetPath())
			}
			require.Contains(t, paths, tc.path)
		})
	}
}

func TestFormDeclarationErrors(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, src, want string }{
		{"nested list default", `input.object("o", fields = [input.list("l", item = input.int("n"), default = [])])`, "default of a nested"},
		{"list item type", `input.list("l", item = 5)`, "want input"},
		{"object fields", `input.object("o", fields = [])`, "at least one field"},
		{"oneof variants", `input.oneof("o", discriminator = "k", variants = {})`, "at least one variant"},
		{"group key", `input.int("n", default = 1, group = "Bad Group")`, "group"},
		{"duplicate field", `input.object("o", fields = [input.int("a"), input.int("a")])`, "duplicate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := starlark.ExecFileOptions(testDialect(), &starlark.Thread{Name: "e"}, "e.star", tc.src, predeclared(t))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func jsonOf(t *testing.T, v starlark.Value) string {
	t.Helper()
	encoded, err := starlark.Call(&starlark.Thread{}, starlarkjson.Module.Members["encode"], starlark.Tuple{v}, nil)
	require.NoError(t, err)
	raw, ok := starlark.AsString(encoded)
	require.True(t, ok)
	return raw
}

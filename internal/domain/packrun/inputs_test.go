package packrun

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// A test's schema as the release stores it: plain inputs, a secret and a
// list of secrets.
const schema = `{"fields":[{"name":"warehouses"},{"name":"dsn","secret":true},{"name":"tiers"},{"name":"extensions"},` +
	`{"name":"tokens","list":{"items":[{"name":"token","secret":true}]}}]}`

func launch(t *testing.T, given map[string]any, defaults map[string]any) map[string]any {
	t.Helper()

	test := &abi.TestManifest{Schema: json.RawMessage(schema)}
	for key, value := range defaults {
		test.Inputs = append(test.Inputs, abi.InputM{Key: key, Default: value})
	}

	visible, err := VisibleInputs(test, given)
	require.NoError(t, err)

	return visible
}

// Visible inputs carry every declared input but the secrets, with the
// launch's value or the declared default.
func TestVisibleInputs(t *testing.T) {
	t.Parallel()

	// A secret stays in, a launch value wins over its default, an undeclared
	// key is no input, and a value that is neither a scalar nor a list of
	// them is not shown.
	require.Equal(t, map[string]any{"warehouses": float64(7)},
		launch(t, map[string]any{"warehouses": float64(7), "dsn": "do not show", "nobody": "x"},
			map[string]any{"warehouses": float64(1), "dsn": "", "tiers": []any{}}))

	// Without a value of its own an input shows its declared default.
	require.Equal(t, map[string]any{"warehouses": "one", "tiers": float64(3)},
		launch(t, map[string]any{}, map[string]any{"warehouses": "one", "tiers": float64(3)}))

	// A list of scalars shows as its items joined; a list holding anything
	// else shows not at all.
	require.Equal(t, map[string]any{"extensions": "vector, pg_cron"},
		launch(t,
			map[string]any{"extensions": []any{"vector", "pg_cron"}, "tiers": []any{map[string]any{"name": "default"}}},
			map[string]any{"extensions": []any{}, "tiers": []any{}}))

	// A list of secrets is a secret: its items are never joined into text
	// that reaches a run spec, a comparison or a public report.
	require.Empty(t, launch(t,
		map[string]any{"tokens": []any{"sekrit-1", "sekrit-2"}}, map[string]any{"tokens": []any{}}))

	require.Empty(t, launch(t, nil, nil), "nothing declared, nothing visible")

	var none *abi.TestManifest
	visible, err := VisibleInputs(none, map[string]any{"warehouses": 1})
	require.NoError(t, err)
	require.Empty(t, visible, "no schema: nothing to show")
}

func TestInputTexts(t *testing.T) {
	t.Parallel()

	require.Equal(t,
		map[string]string{
			"a": "1", "b": "true", "c": "x", "d": "2", "e": "1.5", "g": "2.50",
			"i": "3", "j": "4", "k": "5", "l": "2.5",
		},
		InputTexts(map[string]any{
			"a": float64(1), "b": true, "c": "x", "d": int64(2), "e": 1.5, "f": []any{},
			"g": json.Number("2.50"), // a request's number keeps its digits
			"h": json.Number("nope"),
			// Numbers the domain holds itself, as the gallery's examples do.
			"i": 3, "j": int32(4), "k": uint8(5), "l": float32(2.5),
		}),
		"each scalar as text; the rest is left out")
}

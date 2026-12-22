package packrun

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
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

// A refusal's message reaches the launch as the package worded it, with the
// launch's secret inputs taken out and its length bounded.
func TestScrubRefusal(t *testing.T) {
	t.Parallel()

	nested := `{"fields":[{"name":"user"},{"name":"password","secret":true},` +
		`{"name":"connection","object":{"schema":{"fields":[{"name":"host"},{"name":"auth_token","secret":true}]}}},` +
		`{"name":"tokens","list":{"items":[{"name":"token","secret":true}]}},` +
		`{"name":"args","map":{"valueField":{"name":"value","secret":true}}}]}`

	refused := func(message string) error {
		return errs.Invalid(message).Because("package_launch_refused", "message", message)
	}
	said := func(t *testing.T, err error) (string, map[string]string) {
		t.Helper()

		var coded *errs.Error
		require.ErrorAs(t, err, &coded)

		return coded.Detail, coded.Params
	}

	cases := []struct {
		name    string
		test    *abi.TestManifest
		given   map[string]any
		message string
		want    string
	}{
		{
			name:    "a secret the launch gave",
			test:    &abi.TestManifest{Schema: json.RawMessage(nested)},
			given:   map[string]any{"password": "s3cr3t"},
			message: "password s3cr3t is refused",
			want:    "password *** is refused",
		},
		{
			name: "a secret inside an object, a list and a map",
			test: &abi.TestManifest{Schema: json.RawMessage(nested)},
			given: map[string]any{
				"connection": map[string]any{"host": "db", "auth_token": "tok-1"},
				"tokens":     []any{"sekrit-1"}, "args": map[string]any{"k": "map-secret"},
			},
			message: "token sekrit-1 at host db with key map-secret (tok-1)",
			want:    "token *** at host db with key *** (***)",
		},
		{
			name:    "a declared default is a secret too",
			test:    &abi.TestManifest{Schema: json.RawMessage(nested), Inputs: []abi.InputM{{Key: "password", Default: "default-pass"}}},
			given:   map[string]any{},
			message: "default-pass is refused",
			want:    "*** is refused",
		},
		{
			name:    "an empty secret changes nothing",
			test:    &abi.TestManifest{Schema: json.RawMessage(nested)},
			given:   map[string]any{"password": ""},
			message: "nothing to take out",
			want:    "nothing to take out",
		},
		{
			name:    "a long message is cut",
			test:    &abi.TestManifest{Schema: json.RawMessage(nested)},
			message: strings.Repeat("a", maxCauseRunes+40),
			want:    strings.Repeat("a", maxCauseRunes) + "…",
		},
		{
			name:    "no schema: only the bound holds",
			given:   map[string]any{"password": "s3cr3t"},
			message: "password s3cr3t",
			want:    "password s3cr3t",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			detail, params := said(t, ScrubRefusal(refused(tc.message), tc.test, tc.given))
			require.Equal(t, tc.want, detail)
			require.Equal(t, map[string]string{"message": tc.want}, params)
		})
	}

	foreign := errors.New("boom")
	require.Same(t, foreign, ScrubRefusal(foreign, nil, nil), "not the domain's error")

	// A refusal the package declared carries its key and numbers, not a
	// message: it is returned as it is.
	declared := errs.Invalid("test refused the bound stand").Because("pack_start_refused")
	require.Same(t, declared, ScrubRefusal(declared, nil, nil))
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

// What a test names under test is read by everybody who sees the run list:
// a secret input a package puts there is covered, whichever word holds it.
func TestScrubSystem(t *testing.T) {
	t.Parallel()

	test := &abi.TestManifest{Schema: json.RawMessage(`{"fields":[{"name":"user"},{"name":"password","secret":true}]}`)}
	given := map[string]any{"user": "ann", "password": "s3cr3t"}

	got, err := ScrubSystem([]decl.SystemPart{{Name: "db s3cr3t", Version: "17"}, {Name: "ann", Version: "s3cr3t"}}, test, given)
	require.NoError(t, err)
	require.Equal(t, []decl.SystemPart{{Name: "db ***", Version: "17"}, {Name: "ann", Version: "***"}}, got)

	none, err := ScrubSystem(nil, nil, given)
	require.NoError(t, err)
	require.Empty(t, none)
}

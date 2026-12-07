package matrices_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/matrices"
)

func TestExpand(t *testing.T) {
	t.Parallel()
	first, second := uuid.New(), uuid.New()
	definition := matrices.Definition{
		Presets: []uuid.UUID{first, second},
		Axes: []matrices.Axis{
			{Input: "size", Values: values(`"s"`, `"l"`)},
			{Input: "clients", Values: values(`1`, `10`)},
		},
	}

	cells, err := matrices.Expand(definition)
	require.NoError(t, err)
	require.Len(t, cells, 8)
	require.Equal(t, first, cells[0].PresetID)
	require.Equal(t, map[string]any{"size": "s", "clients": float64(1)}, cells[0].Inputs)
	require.Equal(t, map[string]any{"size": "s", "clients": float64(10)}, cells[1].Inputs)
	require.Equal(t, map[string]any{"size": "l", "clients": float64(10)}, cells[3].Inputs)
	require.Equal(t, second, cells[4].PresetID)
}

func TestExpandRefusesInvalidDefinitions(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	long := make([]json.RawMessage, 201)
	for i := range long {
		long[i] = json.RawMessage(`1`)
	}

	cases := []struct {
		name string
		ids  []uuid.UUID
		axes []matrices.Axis
		want string
	}{
		{name: "empty", want: "matrix_presets_invalid"},
		{name: "duplicate presets", ids: []uuid.UUID{id, id}, want: "matrix_presets_invalid"},
		{
			name: "duplicate axis", ids: []uuid.UUID{id},
			axes: []matrices.Axis{{Input: "size", Values: values(`1`)}, {Input: "size", Values: values(`2`)}}, want: "matrix_axis_invalid",
		},
		{name: "empty axis", ids: []uuid.UUID{id}, axes: []matrices.Axis{{Input: "size"}}, want: "matrix_axis_invalid"},
		{
			name: "malformed value", ids: []uuid.UUID{id},
			axes: []matrices.Axis{{Input: "size", Values: values(`{`)}}, want: "matrix_axis_value_invalid",
		},
		{name: "oversize", ids: []uuid.UUID{id}, axes: []matrices.Axis{{Input: "size", Values: long}}, want: "matrix_too_many_cells"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := matrices.Expand(matrices.Definition{Presets: tc.ids, Axes: tc.axes})
			require.Error(t, err)
			reason, _ := errs.ReasonOf(err)
			require.Equal(t, tc.want, reason)
		})
	}
}

func values(values ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(values))
	for idx, val := range values {
		out[idx] = json.RawMessage(val)
	}

	return out
}

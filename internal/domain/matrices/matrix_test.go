package matrices_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/matrices"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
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

// The machine axis gives every role the presets order each machine in
// turn, crossed with the input axes like any axis.
func TestExpandMachineAxis(t *testing.T) {
	t.Parallel()
	preset := uuid.New()
	cells, err := matrices.Expand(matrices.Definition{
		Presets: []uuid.UUID{preset},
		Axes: []matrices.Axis{
			{Machine: true, Values: values(`{"vcpu": 8, "ram_gb": 32}`, `{"vcpu": 16, "ram_gb": 64, "platform": "highfreq-v3"}`)},
			{Input: "clients", Values: values(`1`, `10`)},
		},
	})
	require.NoError(t, err)
	require.Len(t, cells, 4)
	require.Equal(t, &spec.MachineBinding{VCPU: 8, RAMGB: 32}, cells[0].Machine)
	require.Equal(t, map[string]any{"clients": float64(10)}, cells[1].Inputs)
	require.Equal(t, &spec.MachineBinding{VCPU: 16, RAMGB: 64, Platform: "highfreq-v3"}, cells[3].Machine)

	plain, err := matrices.Expand(matrices.Definition{Presets: []uuid.UUID{preset}, Axes: []matrices.Axis{{Input: "clients", Values: values(`1`)}}})
	require.NoError(t, err)
	require.Nil(t, plain[0].Machine, "no machine axis: the preset's machines")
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
		{
			name: "an input and the machine", ids: []uuid.UUID{id},
			axes: []matrices.Axis{{Input: "size", Machine: true, Values: values(`{"vcpu": 8, "ram_gb": 32}`)}}, want: "matrix_axis_invalid",
		},
		{
			name: "two machine axes", ids: []uuid.UUID{id},
			axes: []matrices.Axis{
				{Machine: true, Values: values(`{"vcpu": 8, "ram_gb": 32}`)}, {Machine: true, Values: values(`{"vcpu": 4, "ram_gb": 16}`)},
			}, want: "matrix_axis_invalid",
		},
		{
			name: "a machine without vcpu", ids: []uuid.UUID{id},
			axes: []matrices.Axis{{Machine: true, Values: values(`{"ram_gb": 32}`)}}, want: "matrix_axis_value_invalid",
		},
		{
			name: "a machine with disks", ids: []uuid.UUID{id},
			axes: []matrices.Axis{{Machine: true, Values: values(`{"vcpu": 8, "ram_gb": 32, "disks": {"data": 100}}`)}}, want: "matrix_axis_value_invalid",
		},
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

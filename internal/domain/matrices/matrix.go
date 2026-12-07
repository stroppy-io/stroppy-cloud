// Package matrices expands preset inputs into a deterministic set of pack test runs.
package matrices

import (
	"encoding/json"
	"maps"
	"regexp"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

const (
	maxCells = 200
	maxAxes  = 32
)

var inputPattern = regexp.MustCompile(abi.KeyPattern)

// Definition crosses the presets with the same set of input axes.
type Definition struct {
	Presets []uuid.UUID `json:"presets"`
	Axes    []Axis      `json:"axes"`
}

// Axis replaces one input of a preset with each listed value in order.
type Axis struct {
	Input  string            `json:"input"`
	Values []json.RawMessage `json:"values"`
}

// Cell is one set of overrides to apply to a preset.
type Cell struct {
	Index    int32          `json:"index"`
	PresetID uuid.UUID      `json:"preset_id"`
	Inputs   map[string]any `json:"inputs"`
}

// Expand returns the Cartesian product, in preset order with the first axis outermost.
func Expand(definition Definition) ([]Cell, error) {
	if len(definition.Presets) == 0 || !uniqueIDs(definition.Presets) {
		return nil, errs.Invalid("presets must be nonempty and distinct").Because("matrix_presets_invalid")
	}

	if len(definition.Axes) > maxAxes || tooManyCells(definition) {
		return nil, errs.Invalid("matrix exceeds the axis or cell limit").Because("matrix_too_many_cells")
	}

	combinations, err := expandAxes(definition.Axes)
	if err != nil {
		return nil, err
	}

	cells := make([]Cell, 0, len(definition.Presets)*len(combinations))

	var idx int32

	for _, id := range definition.Presets {
		for _, inputs := range combinations {
			cells = append(cells, Cell{Index: idx, PresetID: id, Inputs: maps.Clone(inputs)})
			idx++
		}
	}

	return cells, nil
}

func uniqueIDs(ids []uuid.UUID) bool {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, dupe := seen[id]; dupe || id == uuid.Nil {
			return false
		}

		seen[id] = struct{}{}
	}

	return true
}

func tooManyCells(d Definition) bool {
	count := len(d.Presets)
	for _, axis := range d.Axes {
		if len(axis.Values) > maxCells/count {
			return true
		}

		count *= max(1, len(axis.Values))
	}

	return count > maxCells
}

func expandAxes(axes []Axis) ([]map[string]any, error) {
	combinations := []map[string]any{{}}
	seen := make(map[string]struct{}, len(axes))

	for _, axis := range axes {
		if _, dupe := seen[axis.Input]; dupe || !inputPattern.MatchString(axis.Input) || len(axis.Values) == 0 {
			return nil, errs.Invalid("axis needs a unique input key and values").Because("matrix_axis_invalid",
				"input", axis.Input)
		}

		seen[axis.Input] = struct{}{}

		values, err := decodeValues(axis)
		if err != nil {
			return nil, err
		}

		next := make([]map[string]any, 0, len(values)*len(combinations))
		for _, prior := range combinations {
			for _, value := range values {
				inputs := maps.Clone(prior)
				inputs[axis.Input] = value
				next = append(next, inputs)
			}
		}

		combinations = next
	}

	return combinations, nil
}

func decodeValues(axis Axis) ([]any, error) {
	values := make([]any, len(axis.Values))
	for i, raw := range axis.Values {
		if err := json.Unmarshal(raw, &values[i]); err != nil {
			return nil, errs.Wrap(errs.CodeInvalid, "matrix axis value", err).Because("matrix_axis_value_invalid",
				"input", axis.Input)
		}
	}

	return values, nil
}

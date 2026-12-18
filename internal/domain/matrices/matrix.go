// Package matrices expands preset inputs into a deterministic set of pack test runs.
package matrices

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"regexp"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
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

// Axis replaces one input of a preset with each listed value in order, or
// — Machine — the machine of every role the preset orders.
type Axis struct {
	Input   string            `json:"input,omitempty"`
	Machine bool              `json:"machine,omitempty"`
	Values  []json.RawMessage `json:"values"`
}

// Cell is one set of overrides to apply to a preset: its inputs and, with
// a machine axis, the machine of every role the preset orders.
type Cell struct {
	Index    int32                `json:"index"`
	PresetID uuid.UUID            `json:"preset_id"`
	Inputs   map[string]any       `json:"inputs"`
	Machine  *spec.MachineBinding `json:"machine,omitempty"`
}

// combination is one cell's overrides before the presets cross them.
type combination struct {
	inputs  map[string]any
	machine *spec.MachineBinding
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
		for _, combo := range combinations {
			cells = append(cells, Cell{Index: idx, PresetID: id, Inputs: maps.Clone(combo.inputs), Machine: combo.machine})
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

// machineAxis is the key a machine axis takes among the axes' keys: no
// input may be called so (an input key starts with a letter).
const machineAxis = "#machine"

func expandAxes(axes []Axis) ([]combination, error) {
	combinations := []combination{{inputs: map[string]any{}}}
	seen := make(map[string]struct{}, len(axes))

	for _, axis := range axes {
		key := axis.Input
		if axis.Machine {
			key = machineAxis
		}

		_, dupe := seen[key]
		valid := axis.Machine && axis.Input == "" || !axis.Machine && inputPattern.MatchString(axis.Input)

		if dupe || !valid || len(axis.Values) == 0 {
			return nil, errs.Invalid("axis needs a unique input key or the machine, and values").Because("matrix_axis_invalid",
				"input", axis.Input)
		}

		seen[key] = struct{}{}

		next, err := crossAxis(combinations, axis)
		if err != nil {
			return nil, err
		}

		combinations = next
	}

	return combinations, nil
}

// crossAxis crosses the combinations so far with every value of the axis.
func crossAxis(combinations []combination, axis Axis) ([]combination, error) {
	if axis.Machine {
		machines, err := decodeMachines(axis)
		if err != nil {
			return nil, err
		}

		next := make([]combination, 0, len(machines)*len(combinations))
		for _, prior := range combinations {
			for i := range machines {
				next = append(next, combination{inputs: maps.Clone(prior.inputs), machine: &machines[i]})
			}
		}

		return next, nil
	}

	values, err := decodeValues(axis)
	if err != nil {
		return nil, err
	}

	next := make([]combination, 0, len(values)*len(combinations))
	for _, prior := range combinations {
		for _, value := range values {
			inputs := maps.Clone(prior.inputs)
			inputs[axis.Input] = value
			next = append(next, combination{inputs: inputs, machine: prior.machine})
		}
	}

	return next, nil
}

// decodeMachines reads a machine axis: each value a machine with vCPU and
// RAM and no disks (the disks stay the preset's).
func decodeMachines(axis Axis) ([]spec.MachineBinding, error) {
	machines := make([]spec.MachineBinding, len(axis.Values))
	for i, raw := range axis.Values {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()

		err := decoder.Decode(&machines[i])
		if err == nil && (machines[i].VCPU <= 0 || machines[i].RAMGB <= 0 || len(machines[i].Disks) > 0) {
			err = errMachineValue
		}

		if err != nil {
			return nil, errs.Wrap(errs.CodeInvalid, "matrix machine value", err).Because("matrix_axis_value_invalid",
				"input", machineAxis)
		}
	}

	return machines, nil
}

// errMachineValue is a machine value without vCPU or RAM, or with disks.
var errMachineValue = errors.New("a machine takes vcpu and ram_gb, and no disks")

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

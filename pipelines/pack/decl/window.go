package decl

import (
	"errors"
	"fmt"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// Errors of an action's window.
var (
	errWindowFirst = errors.New("step: the first window opens with the action: want a step, not at(...)")
	errWindowItem  = errors.New("step: want a step or at(signal, step)")
	errWindowEmpty = errors.New("step: at least one step")
)

// Phase is one window of an action: the step, the signal that opens it
// (nil for the first, which opens with the action) and its planned
// duration over the step's (None: the step's).
type Phase struct {
	Step     *builtins.Object
	When     starlark.Value
	Expected starlark.Value
}

// Key is the phase's step key.
func (p Phase) Key() string { return p.Step.Key() }

// PhasesOf reads an action's step = argument: none for None, one phase for
// a step, the listed phases for [step, at(...), ...]. expected is the
// action's own: the first window's planned duration.
func PhasesOf(value, expected starlark.Value) ([]Phase, error) {
	if builtins.IsNone(value) {
		return nil, nil
	}

	if expected == nil {
		expected = starlark.None
	}

	if step, isStep := builtins.AsObject(value, abi.TStep); isStep {
		return []Phase{{Step: step, Expected: expected}}, nil
	}

	items, isList := builtins.AsList(value)
	if !isList || items.Len() == 0 {
		return nil, errWindowEmpty
	}

	out := make([]Phase, 0, items.Len())

	for i := range items.Len() {
		phase, err := phaseOf(items.Index(i))
		if err != nil {
			return nil, err
		}

		if (i == 0) != (phase.When == nil) {
			if i == 0 {
				return nil, errWindowFirst
			}

			return nil, fmt.Errorf("item %d: %w", i, errWindowItem)
		}

		out = append(out, phase)
	}

	out[0].Expected = expected

	return out, nil
}

func phaseOf(value starlark.Value) (Phase, error) {
	if step, isStep := builtins.AsObject(value, abi.TStep); isStep {
		return Phase{Step: step, Expected: starlark.None}, nil
	}

	signal, isAt := builtins.AsObject(value, abi.TAt)
	if !isAt {
		return Phase{}, errWindowItem
	}

	step, isStep := builtins.AsObject(signal.Field("step"), abi.TStep)
	if !isStep {
		return Phase{}, errWindowItem
	}

	return Phase{Step: step, When: signal.Field("when"), Expected: signal.Field("expected")}, nil
}

func atBuiltin(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
	step, isStep := builtins.AsObject(args["step"], abi.TStep)
	if !isStep {
		return nil, errWindowItem
	}

	declared, err := of[*abi.Step](step)
	if err != nil {
		return nil, err
	}

	return obj(abi.TAt, "", args, &abi.At{When: args["when"], Step: declared}, thread), nil
}

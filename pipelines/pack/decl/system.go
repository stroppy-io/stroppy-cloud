package decl

import (
	"errors"
	"fmt"
	"maps"
	"unicode/utf8"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

var (
	errSystemShape = errors.New("system: want {name: version}")
	errSystemEmpty = errors.New("system: a part has no name")
	errSystemLong  = errors.New("system: a part is too long for the run list")
)

// maxSystemRunes bounds a name and a version: they are words of a list.
const maxSystemRunes = 64

// SystemPart is one part of what a test has under test, as a launch has it.
type SystemPart struct {
	Name string `json:"name"`
	// Version is its version, or another word that tells it ("3 nodes").
	Version string `json:"version"`
}

// setSystem keeps what a test says is under test: a plain name, or its parts.
func setSystem(test *abi.Test, value starlark.Value) {
	if name, plain := optStr(value); plain {
		test.System = name
	} else if !builtins.IsNone(value) {
		test.SystemParts = value
	}
}

// SystemOf is what the test has under test for these inputs, the main part
// first; none when the test names no parts.
func SystemOf(thread *starlark.Thread, test *abi.Test, inputs starlark.Value) ([]SystemPart, error) {
	value := test.SystemParts
	if value == nil {
		return nil, nil
	}

	if function, isFunction := value.(starlark.Callable); isFunction {
		answer, err := starlark.Call(thread, function, starlark.Tuple{withoutSecrets(test, inputs)}, nil)
		if err != nil {
			return nil, fmt.Errorf("system: %w", err)
		}

		value = answer
	}

	parts, isDict := value.(*starlark.Dict)
	if !isDict {
		return nil, fmt.Errorf("%w, got %s", errSystemShape, value.Type())
	}

	out := make([]SystemPart, 0, parts.Len())

	for _, item := range parts.Items() {
		name, named := starlark.AsString(item[0])
		if !named {
			return nil, fmt.Errorf("%w, got a name of %s", errSystemShape, item[0].Type())
		}

		if name == "" {
			return nil, errSystemEmpty
		}

		version, err := systemVersion(item[1])
		if err != nil {
			return nil, err
		}

		if utf8.RuneCountInString(name) > maxSystemRunes || utf8.RuneCountInString(version) > maxSystemRunes {
			return nil, fmt.Errorf("%w: %d characters at most", errSystemLong, maxSystemRunes)
		}

		out = append(out, SystemPart{Name: name, Version: version})
	}

	return out, nil
}

// withoutSecrets is the inputs record without the inputs that hold a secret:
// the answer is read by everyone who sees the run list, so the function never
// meets one.
func withoutSecrets(test *abi.Test, inputs starlark.Value) starlark.Value {
	record, isRecord := builtins.AsObject(inputs, abi.TInputs)
	if !isRecord {
		return starlark.None
	}

	open := maps.Clone(record.Fields())

	for _, input := range test.Inputs {
		if input.HoldsSecret() {
			delete(open, input.Key)
		}
	}

	return builtins.NewObject(abi.TInputs, "", open, nil, nil, abi.Position{})
}

// systemVersion is a version as text: a word or a number, never a whole
// structure of the inputs.
func systemVersion(value starlark.Value) (string, error) {
	switch value.(type) {
	case starlark.String, starlark.Int, starlark.Float:
		return Text(value), nil
	default:
		return "", fmt.Errorf("%w, got a version of %s", errSystemShape, value.Type())
	}
}

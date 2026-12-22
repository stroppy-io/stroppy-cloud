package decl

import (
	"errors"
	"fmt"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

var (
	errSystemShape = errors.New("system: want {name: version}")
	errSystemEmpty = errors.New("system: a part has no name")
)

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
		answer, err := starlark.Call(thread, function, starlark.Tuple{inputs}, nil)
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

		out = append(out, SystemPart{Name: name, Version: Text(item[1])})
	}

	return out, nil
}

package packrun

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// VisibleInputs are a launch's inputs as they may be shown or compared:
// every input of the test that is not a secret, with the value the launch
// gave or its declared default. A secret never leaves this function, and
// an input the test does not declare is not an input.
func VisibleInputs(test *abi.TestManifest, given map[string]any) (map[string]any, error) {
	out := map[string]any{}
	if test == nil || len(test.Schema) == 0 {
		return out, nil
	}

	var schema schemapb.Schema
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(test.Schema, &schema); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "decode pinned input schema", err)
	}

	defaults := make(map[string]any, len(test.Inputs))
	for _, input := range test.Inputs {
		defaults[input.Key] = input.Default
	}

	for _, field := range schema.GetFields() {
		key := field.GetName()

		def, declared := defaults[key]
		if field.GetSecret() || secretItems(field) || !declared {
			continue
		}

		value, ok := given[key]
		if !ok {
			value = def
		}

		if _, displayable := ScalarText(value); displayable {
			out[key] = value
		} else if text, listed := listText(value); listed {
			out[key] = text
		}
	}

	return out, nil
}

// secretItems reports a list whose items are secrets: shown joined, they
// would leave as one string of them.
func secretItems(field *schemapb.Schema_Field) bool {
	for _, item := range field.GetList().GetItems() {
		if item.GetSecret() {
			return true
		}
	}

	return false
}

// listText is a non-empty list of scalars as text, its items joined by
// commas: the chosen extensions of a launch, a node's locality tiers. False
// for an empty list, a list holding anything else, or anything but a list.
func listText(value any) (string, bool) {
	var items []any

	switch list := value.(type) {
	case []any:
		items = list
	default:
		return "", false
	}

	if len(items) == 0 {
		return "", false // nothing chosen
	}

	texts := make([]string, len(items))
	for index, item := range items {
		text, scalar := ScalarText(item)
		if !scalar {
			return "", false
		}

		texts[index] = text
	}

	return strings.Join(texts, ", "), true
}

// ScalarText is a scalar input value as text; false for anything else.
func ScalarText(value any) (string, bool) {
	switch scalar := value.(type) {
	case string:
		return scalar, true
	case bool:
		return strconv.FormatBool(scalar), true
	case json.Number:
		// A request's number reaches the domain undecoded: it is text already.
		if _, err := scalar.Float64(); err == nil {
			return scalar.String(), true
		}

		return "", false
	}

	// A number the domain holds itself, in whichever of Go's kinds.
	number := reflect.ValueOf(value)

	switch number.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(number.Int(), 10), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(number.Uint(), 10), true
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(number.Float(), 'g', -1, 64), true
	default:
		return "", false
	}
}

// InputTexts are visible inputs as text, one string per input.
func InputTexts(values map[string]any) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		if text, ok := ScalarText(value); ok {
			out[key] = text
		}
	}

	return out
}

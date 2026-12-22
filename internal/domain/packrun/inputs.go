package packrun

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

// VisibleInputs are a launch's inputs as they may be shown or compared:
// every input of the test that is not a secret, with the value the launch
// gave or its declared default. A secret never leaves this function, and
// an input the test does not declare is not an input.
func VisibleInputs(test *abi.TestManifest, given map[string]any) (map[string]any, error) {
	out := map[string]any{}

	schema, defaults, err := formOf(test)
	if err != nil {
		return out, err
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

// formOf is the launch form of a test as its release stores it, with the
// declared default of every input: a form without fields when the test
// declares none.
func formOf(test *abi.TestManifest) (*schemapb.Schema, map[string]any, error) {
	schema, defaults := &schemapb.Schema{}, map[string]any{}
	if test == nil {
		return schema, defaults, nil
	}

	for _, input := range test.Inputs {
		defaults[input.Key] = input.Default
	}

	if len(test.Schema) == 0 {
		return schema, defaults, nil
	}

	var declared schemapb.Schema
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(test.Schema, &declared); err != nil {
		return nil, nil, errs.Wrap(errs.CodeInternal, "decode pinned input schema", err)
	}

	return &declared, defaults, nil
}

// maxCauseRunes bounds the message a refusal tells a launch.
const maxCauseRunes = 512

// ScrubRefusal takes the launch's secret input values out of the message of
// a refusal and bounds the message: a package may word its refusal with
// what it was given, and the message reaches the console, logs and audit.
// The error is fixed in place, so that no copy keeps the secret. An error
// without a message, or not the domain's, is returned as it is.
func ScrubRefusal(err error, test *abi.TestManifest, given map[string]any) error {
	var coded *errs.Error
	if !errors.As(err, &coded) {
		return err
	}

	message, said := coded.Params["message"]
	if !said || message == "" {
		return err
	}

	secrets, serr := secretTexts(test, given)
	if serr != nil {
		return serr
	}

	message = withoutSecrets(message, secrets)

	if cause := []rune(message); len(cause) > maxCauseRunes {
		message = string(cause[:maxCauseRunes]) + "…"
	}

	coded.Detail = message
	coded.Params["message"] = message

	return coded
}

// ScrubSystem takes the launch's secret input values out of what the test
// names under test: the package words it, and every reader of the run list
// sees it.
func ScrubSystem(parts []decl.SystemPart, test *abi.TestManifest, given map[string]any) ([]decl.SystemPart, error) {
	if len(parts) == 0 {
		return nil, nil
	}

	secrets, err := secretTexts(test, given)
	if err != nil {
		return nil, err
	}

	out := make([]decl.SystemPart, 0, len(parts))
	for _, part := range parts {
		out = append(out, decl.SystemPart{
			Name:    withoutSecrets(part.Name, secrets),
			Version: withoutSecrets(part.Version, secrets),
		})
	}

	return out, nil
}

// withoutSecrets is the text with every secret covered, the longest first:
// one secret inside another is covered whole.
func withoutSecrets(text string, secrets []string) string {
	ordered := slices.SortedFunc(slices.Values(secrets), func(a, b string) int { return len(b) - len(a) })
	for _, secret := range ordered {
		text = strings.ReplaceAll(text, secret, "***")
	}

	return text
}

// secretTexts are the strings of a launch's secret inputs — the values the
// launch gave or their declared defaults — wherever the form marks them:
// a field, an item of a list, a member of an object, a value of a map.
func secretTexts(test *abi.TestManifest, given map[string]any) ([]string, error) {
	schema, defaults, err := formOf(test)
	if err != nil {
		return nil, err
	}

	var out []string

	for _, field := range schema.GetFields() {
		value, ok := given[field.GetName()]
		if !ok {
			value = defaults[field.GetName()]
		}

		secretLeaves(field, value, &out)
	}

	return out, nil
}

func secretLeaves(field *schemapb.Schema_Field, value any, out *[]string) {
	member := func(fields []*schemapb.Schema_Field, record map[string]any) {
		for _, sub := range fields {
			if part, present := record[sub.GetName()]; present {
				secretLeaves(sub, part, out)
			}
		}
	}

	switch {
	case field.GetSecret():
		stringsOf(value, out)
	case field.GetObject() != nil:
		if record, ok := value.(map[string]any); ok {
			member(field.GetObject().GetSchema().GetFields(), record)
		}
	case field.GetList() != nil && len(field.GetList().GetItems()) > 0:
		if items, ok := value.([]any); ok {
			for _, item := range items {
				secretLeaves(field.GetList().GetItems()[0], item, out)
			}
		}
	case field.GetMap() != nil && field.GetMap().GetValueField() != nil:
		if record, ok := value.(map[string]any); ok {
			for _, part := range record {
				secretLeaves(field.GetMap().GetValueField(), part, out)
			}
		}
	}
}

// stringsOf is every string under a secret value: itself, the items of a
// list, the values of an object. An empty string is nothing to take out.
func stringsOf(value any, out *[]string) {
	switch typed := value.(type) {
	case string:
		if typed != "" {
			*out = append(*out, typed)
		}
	case []any:
		for _, item := range typed {
			stringsOf(item, out)
		}
	case map[string]any:
		for _, part := range typed {
			stringsOf(part, out)
		}
	}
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

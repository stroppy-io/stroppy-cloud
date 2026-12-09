// Package documents is the portable manifest envelope and JSON field diff.
package documents

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
)

/*
DOCUMENTS: the portable form of a definition — `apiVersion/kind/metadata/
spec` like a manifest, so a CI pipeline can `apply` it and a person can
read it. Import creates or updates by metadata.name.
*/

// APIVersion of the documents.
const APIVersion = "stroppy.io/v1"

// Document is the portable form.
type Document struct {
	APIVersion string          `json:"api_version"`
	Kind       string          `json:"kind"`
	Metadata   Metadata        `json:"metadata"`
	Spec       json.RawMessage `json:"spec"`
}

// Metadata of a document.
type Metadata struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Tags        map[string]string `json:"tags,omitempty"`
}

// Validate refuses a document that is not of the kind, has no name or no spec.
func (d Document) Validate(kind string) error {
	if d.APIVersion != "" && d.APIVersion != APIVersion {
		return errs.Invalid("api_version must be "+APIVersion).Because("document_api_version", "version", APIVersion)
	}

	if d.Kind != kind {
		return errs.Invalid("kind must be "+kind).Because("document_kind", "kind", kind)
	}

	if strings.TrimSpace(d.Metadata.Name) == "" {
		return errs.Invalid("metadata.name is required").Because("metadata_name_is_required")
	}

	if len(d.Spec) == 0 {
		return errs.Invalid("spec is required").Because("spec_is_required")
	}

	return nil
}

// Change is one difference between two documents.
type Change struct {
	Path string
	Op   string // add | remove | replace
	A, B json.RawMessage
}

// Diff compares two JSON values field by field.
func Diff(before, after json.RawMessage) ([]Change, error) {
	var left, right any
	if err := json.Unmarshal(before, &left); err != nil {
		return nil, fmt.Errorf("decode first document: %w", err)
	}

	if err := json.Unmarshal(after, &right); err != nil {
		return nil, fmt.Errorf("decode second document: %w", err)
	}

	changes := []Change{}
	diffInto("", left, right, &changes)
	sort.SliceStable(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })

	return changes, nil
}

func diffInto(path string, before, after any, out *[]Change) {
	left, right := objectOf(before), objectOf(after)
	if left == nil || right == nil {
		oldValue, newValue := raw(before), raw(after)
		if string(oldValue) != string(newValue) {
			*out = append(*out, Change{Path: path, Op: "replace", A: oldValue, B: newValue})
		}

		return
	}

	keys := make(map[string]bool, len(left)+len(right))
	for key := range left {
		keys[key] = true
	}

	for key := range right {
		keys[key] = true
	}

	for key := range keys {
		field := key
		if path != "" {
			field = path + "." + key
		}

		oldValue, had := left[key]
		newValue, has := right[key]

		switch {
		case had && !has:
			*out = append(*out, Change{Path: field, Op: "remove", A: raw(oldValue)})
		case !had && has:
			*out = append(*out, Change{Path: field, Op: "add", B: raw(newValue)})
		default:
			diffInto(field, oldValue, newValue, out)
		}
	}
}

func raw(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}

	return encoded
}

func objectOf(value any) map[string]any {
	switch obj := value.(type) {
	case map[string]any:
		return obj
	default:
		return nil
	}
}

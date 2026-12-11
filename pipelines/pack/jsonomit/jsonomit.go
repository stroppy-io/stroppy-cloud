// Package jsonomit removes members of a JSON document by path, on the
// machine that holds the file. A run reads a report without what none of its
// measures needs (the histogram of every stream), so the text fits what an
// activity may answer; the file itself keeps everything.
package jsonomit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrPattern marks a path that is not one of this package's.
var ErrPattern = errors.New("not a path")

// nameSegment is a member's name in a path; the other segment is `*`.
var nameSegment = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Valid says whether a path is one this package removes by: member names
// separated by dots, `*` for every member of an object and every element of
// an array; the last segment names the member and is a name.
func Valid(path string) bool {
	segments := strings.Split(path, ".")
	for i, segment := range segments {
		if segment == "*" {
			if i == len(segments)-1 {
				return false
			}

			continue
		}

		if !nameSegment.MatchString(segment) {
			return false
		}
	}

	return true
}

// Check refuses the first path that is not one of this package's.
func Check(paths []string) error {
	for _, path := range paths {
		if !Valid(path) {
			return fmt.Errorf("%w: %q", ErrPattern, path)
		}
	}

	return nil
}

// Omit is the document without the members the paths name, compact; a path
// nothing has changes nothing. Numbers and texts stay as they were written.
func Omit(raw []byte, paths []string) ([]byte, error) {
	if len(paths) == 0 {
		return raw, nil
	}

	if err := Check(paths); err != nil {
		return nil, err
	}

	var document any

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("not JSON: %w", err)
	}

	for _, path := range paths {
		remove(document, strings.Split(path, "."))
	}

	var out bytes.Buffer

	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(document); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}

	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// remove takes the member the path names out of the node; `*` walks every
// member of an object and every element of an array.
func remove(node any, path []string) {
	switch typed := node.(type) {
	case map[string]any:
		if path[0] == "*" {
			for _, member := range typed {
				remove(member, path[1:])
			}

			return
		}

		member, found := typed[path[0]]
		if !found {
			return
		}

		if len(path) == 1 {
			delete(typed, path[0])

			return
		}

		remove(member, path[1:])
	case []any:
		if path[0] == "*" {
			for _, element := range typed {
				remove(element, path[1:])
			}
		}
	}
}

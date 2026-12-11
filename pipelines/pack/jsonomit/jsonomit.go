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
	"io"
	"regexp"
	"strings"
)

// ErrPattern marks a path that is not one of this package's.
var ErrPattern = errors.New("not a path")

// errNotAnObjectKey marks a member of an object whose name is not a text:
// the decoder does not produce one, so the document is not JSON.
var errNotAnObjectKey = errors.New("not an object key")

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

// Omit is the document without the members the paths name; a path nothing
// has changes nothing. The document must be one JSON value or the answer is
// an error. What stays is copied as it was written — the order of members,
// the form of numbers, the text inside a kept value — and only the
// separators inside a container a path leads into are written again.
func Omit(raw []byte, paths []string) ([]byte, error) {
	if len(paths) == 0 {
		return raw, nil
	}

	if err := Check(paths); err != nil {
		return nil, err
	}

	rest := make([][]string, 0, len(paths))
	for _, path := range paths {
		rest = append(rest, strings.Split(path, "."))
	}

	var out bytes.Buffer

	source := scanner{decoder: json.NewDecoder(bytes.NewReader(raw))}
	if err := copyWithout(source, rest, raw, &out); err != nil {
		return nil, fmt.Errorf("not JSON: %w", err)
	}

	// One value, and nothing after it.
	if _, err := source.token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("not JSON: %w", err)
	}

	return out.Bytes(), nil
}

// scanner reads a JSON document and names what it could not read.
type scanner struct {
	decoder *json.Decoder
}

// token is the next token of the document.
func (s scanner) token() (json.Token, error) {
	token, err := s.decoder.Token()
	if err != nil {
		return nil, fmt.Errorf("read token: %w", err)
	}

	return token, nil
}

// member is the next member's value as it is written.
func (s scanner) member() (json.RawMessage, error) {
	var member json.RawMessage
	if err := s.decoder.Decode(&member); err != nil {
		return nil, fmt.Errorf("read member: %w", err)
	}

	return member, nil
}

// name is the name of the member the document stands before.
func (s scanner) name() (string, error) {
	token, err := s.token()
	if err != nil {
		return "", err
	}

	switch name := token.(type) {
	case string:
		return name, nil
	default:
		return "", errNotAnObjectKey
	}
}

// more says whether the container being read has another member.
func (s scanner) more() bool {
	return s.decoder.More()
}

// copyWithout copies the value the scanner stands before to out without the
// members the rest of the paths name. A member is read as it is written and
// parsed only where a path leads into it: the document is never turned into
// objects, so a large one costs copies of its size and nothing more.
// raw is the same value as bytes, for a value that has no members.
func copyWithout(source scanner, rest [][]string, raw []byte, out *bytes.Buffer) error {
	token, err := source.token()
	if err != nil {
		return err
	}

	switch delim := token.(type) {
	case json.Delim:
		if delim == '[' {
			return copyArray(source, rest, out)
		}

		return copyObject(source, rest, out)
	default:
		out.Write(raw)

		return nil
	}
}

// copyObject copies the members of an object that no path ends at; a member
// a path leads into is copied by walking it.
func copyObject(source scanner, rest [][]string, out *bytes.Buffer) error {
	out.WriteByte('{')

	more := false
	for source.more() {
		name, err := source.name()
		if err != nil {
			return err
		}

		member, err := source.member()
		if err != nil {
			return err
		}

		if taken(rest, name) {
			continue
		}

		if more {
			out.WriteByte(',')
		}

		more = true

		if err := writeName(out, name); err != nil {
			return err
		}

		if err := copyMember(member, under(rest, name), out); err != nil {
			return err
		}
	}

	if _, err := source.token(); err != nil {
		return err
	}

	out.WriteByte('}')

	return nil
}

// copyArray copies the elements of an array, each walked where a path leads
// into it.
func copyArray(source scanner, rest [][]string, out *bytes.Buffer) error {
	out.WriteByte('[')

	for element := 0; source.more(); element++ {
		member, err := source.member()
		if err != nil {
			return err
		}

		if element > 0 {
			out.WriteByte(',')
		}

		if err := copyMember(member, underStar(rest), out); err != nil {
			return err
		}
	}

	if _, err := source.token(); err != nil {
		return err
	}

	out.WriteByte(']')

	return nil
}

// copyMember writes a member as it is, or walks it when a path leads into it.
func copyMember(member json.RawMessage, rest [][]string, out *bytes.Buffer) error {
	if len(rest) == 0 {
		out.Write(member)

		return nil
	}

	nested := scanner{decoder: json.NewDecoder(bytes.NewReader(member))}

	return copyWithout(nested, rest, member, out)
}

// writeName writes a member's name and the colon after it.
func writeName(out *bytes.Buffer, name string) error {
	encoded, err := json.Marshal(name)
	if err != nil {
		return fmt.Errorf("encode member name: %w", err)
	}

	out.Write(encoded)
	out.WriteByte(':')

	return nil
}

// taken says whether a path ends at the member of an object.
func taken(rest [][]string, name string) bool {
	for _, path := range rest {
		if len(path) == 1 && path[0] == name {
			return true
		}
	}

	return false
}

// under is what is left of the paths inside the member of an object.
func under(rest [][]string, name string) [][]string {
	var into [][]string

	for _, path := range rest {
		if len(path) > 1 && (path[0] == name || path[0] == "*") {
			into = append(into, path[1:])
		}
	}

	return into
}

// underStar is what is left of the paths inside an element of an array.
func underStar(rest [][]string) [][]string {
	var into [][]string

	for _, path := range rest {
		if len(path) > 1 && path[0] == "*" {
			into = append(into, path[1:])
		}
	}

	return into
}

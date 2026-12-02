// Package path is the package file path: a parsed type, so a closure can
// never name a file outside its package directory.
package path

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Path is a file's location inside a package: a clean relative slash path.
type Path string

// ErrPath is a malformed package path.
var ErrPath = errors.New("bad package path")

// ParsePath validates and returns a package path. An absolute path, a
// `..` or `.` segment, an empty segment, a trailing slash, a backslash, a
// NUL byte or a length over 512 are refused.
func ParsePath(value string) (Path, error) {
	if value == "" || len(value) > 512 {
		return "", fmt.Errorf("%q: %w", value, ErrPath)
	}

	if strings.ContainsAny(value, "\x00\\") || strings.HasPrefix(value, "/") || strings.HasSuffix(value, "/") {
		return "", fmt.Errorf("%q: %w", value, ErrPath)
	}

	for _, seg := range strings.Split(value, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%q: %w", value, ErrPath)
		}
	}

	return Path(value), nil
}

// String is the path.
func (p Path) String() string { return string(p) }

// UnmarshalText validates a path read from the wire: a request naming a
// file outside its package fails to decode.
func (p *Path) UnmarshalText(b []byte) error {
	parsed, err := ParsePath(string(b))
	if err != nil {
		return err
	}

	*p = parsed

	return nil
}

// Under is the path inside dir, verified to stay there: the writer's own
// check behind the parsed type.
func (p Path) Under(dir string) (string, error) {
	full := filepath.Join(dir, filepath.FromSlash(string(p)))

	rel, err := filepath.Rel(dir, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q: %w", p, ErrPath)
	}

	return full, nil
}

package lsp

import (
	"errors"
	"fmt"
	"strings"

	packpath "github.com/stroppy-io/stroppy-cloud/pipelines/pack/path"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// errNotAnAddress says a name is not a dependency address.
var errNotAnAddress = errors.New("not a dependency address")

// Address is a dependency's file in the closure: the module it belongs to
// and the file inside it. Every file name the server works with is either a
// package file (a plain relative path, the client's document) or such an
// address; the two are told apart by parsing, never by slicing.
type Address struct {
	Module version.Module
	File   string
}

// ParseAddress parses `owner/name@vN/path/file.star`. Anything else — a
// plain package path, a malformed address — is refused.
func ParseAddress(value string) (Address, error) {
	major := strings.IndexByte(value, '@')
	if major <= 0 || major == len(value)-1 {
		return Address{}, fmt.Errorf("%w: %q", errNotAnAddress, value)
	}

	// The file starts after the first slash following the major's mark.
	relative := value[major:]

	slash := strings.IndexByte(relative, '/')
	if slash < 0 || slash == len(relative)-1 {
		return Address{}, fmt.Errorf("%w: %q", errNotAnAddress, value)
	}

	mod, err := version.ParseModule(value[:major+slash])
	if err != nil {
		return Address{}, fmt.Errorf("%w: %q: %w", errNotAnAddress, value, err)
	}

	file, err := packpath.ParsePath(value[major+slash+1:])
	if err != nil {
		return Address{}, fmt.Errorf("%w: %q: %w", errNotAnAddress, value, err)
	}

	return Address{Module: mod, File: file.String()}, nil
}

// String is the address as the closure names the file.
func (a Address) String() string { return a.Module.String() + "/" + a.File }

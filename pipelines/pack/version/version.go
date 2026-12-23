// Package version is the package system'value addressing: owner/name@vN
// modules, semver versions with rc pre-releases, and their ordering.
package version

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

// Errors of parsing.
var (
	errWantModule  = errors.New("want owner/name@vN")
	errMajorLine   = errors.New("major must be vN")
	errWantAddress = errors.New("want owner/name@vN or owner/name@vN/path.star")
	errWantRelease = errors.New("want owner/name@X.Y.Z")
	errBadPath     = errors.New("bad path")
	errWantVersion = errors.New("want X.Y.Z or X.Y.Z-rc.N")
)

// Module is an address without a path: owner/name@vN.
type Module struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
	Major int    `json:"major"`
}

var (
	nameRe    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,61}$`)
	versionRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-rc\.(\d+))?$`)
)

// ParseModule parses owner/name@vN.
func ParseModule(value string) (Module, error) {
	base, major, found := strings.Cut(value, "@")
	if !found {
		return Module{}, fmt.Errorf("module %q: %w", value, errWantModule)
	}

	owner, name, found := strings.Cut(base, "/")
	if !found || !nameRe.MatchString(owner) || !nameRe.MatchString(name) {
		return Module{}, fmt.Errorf("module %q: %w", value, errWantModule)
	}

	if !strings.HasPrefix(major, "v") {
		return Module{}, fmt.Errorf("module %q: %w", value, errMajorLine)
	}

	n, err := strconv.Atoi(major[1:])
	if err != nil || n < 0 {
		return Module{}, fmt.Errorf("module %q: %w", value, errMajorLine)
	}

	return Module{Owner: owner, Name: name, Major: n}, nil
}

// String renders owner/name@vN.
func (mod Module) String() string { return fmt.Sprintf("%s/%s@v%d", mod.Owner, mod.Name, mod.Major) }

// Path is owner/name (the package'value scope and name).
func (mod Module) Path() string { return mod.Owner + "/" + mod.Name }

// Face is the file a load of the package by its name alone opens: the
// package's own name (pg-noop: pg_noop.star).
func (mod Module) Face() string { return strings.ReplaceAll(mod.Name, "-", "_") + ".star" }

// ParseAddress parses owner/name@vN/path.star into its module and path; an
// address without a path is the package's face.
func ParseAddress(value string) (Module, string, error) {
	atIdx := strings.Index(value, "@")
	if atIdx < 0 {
		return Module{}, "", fmt.Errorf("address %q: %w", value, errWantAddress)
	}

	slash := strings.Index(value[atIdx:], "/")
	if slash < 0 {
		mod, err := ParseModule(value)
		if err != nil {
			return Module{}, "", err
		}

		return mod, mod.Face(), nil
	}

	slash += atIdx

	mod, err := ParseModule(value[:slash])
	if err != nil {
		return Module{}, "", err
	}

	path := value[slash+1:]
	if path == "" || strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
		return Module{}, "", fmt.Errorf("address %q: %w", value, errBadPath)
	}

	return mod, path, nil
}

// ParseRelease parses owner/name@X.Y.Z, a published version of a module.
func ParseRelease(value string) (Module, Version, error) {
	path, tail, found := strings.Cut(value, "@")
	if !found {
		return Module{}, Version{}, fmt.Errorf("release %q: %w", value, errWantRelease)
	}

	ver, err := Parse(tail)
	if err != nil {
		return Module{}, Version{}, fmt.Errorf("release %q: %w", value, err)
	}

	mod, err := ParseModule(fmt.Sprintf("%s@v%d", path, ver.Major))
	if err != nil {
		return Module{}, Version{}, fmt.Errorf("release %q: %w", value, errWantRelease)
	}

	return mod, ver, nil
}

// Version is X.Y.Z or X.Y.Z-rc.N.
type Version struct {
	Major, Minor, Patch int
	// RC is the pre-release number; HasRC tells whether it is one.
	RC    int
	HasRC bool
}

// Parse parses a version.
func Parse(value string) (Version, error) {
	mod := versionRe.FindStringSubmatch(value)
	if mod == nil {
		return Version{}, fmt.Errorf("version %q: %w", value, errWantVersion)
	}

	ver := Version{}
	for i, dst := range []*int{&ver.Major, &ver.Minor, &ver.Patch} {
		if n, err := strconv.Atoi(mod[i+1]); err == nil {
			*dst = n
		}
	}

	if mod[4] != "" {
		if n, err := strconv.Atoi(mod[4]); err == nil {
			ver.RC = n
		}

		ver.HasRC = true
	}

	return ver, nil
}

// String renders the version.
func (ver Version) String() string {
	if ver.HasRC {
		return fmt.Sprintf("%d.%d.%d-rc.%d", ver.Major, ver.Minor, ver.Patch, ver.RC)
	}

	return fmt.Sprintf("%d.%d.%d", ver.Major, ver.Minor, ver.Patch)
}

// Release drops the pre-release: the release an rc leads to.
func (ver Version) Release() Version {
	return Version{Major: ver.Major, Minor: ver.Minor, Patch: ver.Patch}
}

// NextRC is the first rc of the release after ver.
func (ver Version) NextRC() Version {
	return Version{Major: ver.Major, Minor: ver.Minor, Patch: ver.Patch + 1, RC: 1, HasRC: true}
}

// MarshalText is the version on the wire.
func (ver Version) MarshalText() ([]byte, error) { return []byte(ver.String()), nil }

// UnmarshalText reads a version from the wire.
func (ver *Version) UnmarshalText(b []byte) error {
	p, err := Parse(string(b))
	if err != nil {
		return err
	}

	*ver = p

	return nil
}

// IsRelease reports whether it is a release (not an rc).
func (ver Version) IsRelease() bool { return !ver.HasRC }

// Compare orders versions: a release is higher than its own rc; rc.N grows
// with N (golang.org/x/mod/semver semantics).
func (ver Version) Compare(o Version) int {
	return semver.Compare("v"+ver.String(), "v"+o.String())
}

// Less reports whether ver is below o.
func (ver Version) Less(o Version) bool { return ver.Compare(o) < 0 }

// Valid reports whether a string is a version.
func Valid(value string) bool { return versionRe.MatchString(value) }

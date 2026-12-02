// Package version is the package system's addressing: owner/name@vN
// modules, semver versions with rc pre-releases, and their ordering.
package version

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

// Module is an address without a path: owner/name@vN.
type Module struct {
	Owner string
	Name  string
	Major int
}

var (
	nameRe    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,61}$`)
	versionRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-rc\.(\d+))?$`)
)

// ParseModule parses owner/name@vN.
func ParseModule(s string) (Module, error) {
	base, major, ok := strings.Cut(s, "@")
	if !ok {
		return Module{}, fmt.Errorf("module %q: want owner/name@vN", s)
	}
	owner, name, ok := strings.Cut(base, "/")
	if !ok || !nameRe.MatchString(owner) || !nameRe.MatchString(name) {
		return Module{}, fmt.Errorf("module %q: want owner/name@vN", s)
	}
	if !strings.HasPrefix(major, "v") {
		return Module{}, fmt.Errorf("module %q: major must be vN", s)
	}
	n, err := strconv.Atoi(major[1:])
	if err != nil || n < 0 {
		return Module{}, fmt.Errorf("module %q: major must be vN", s)
	}
	return Module{Owner: owner, Name: name, Major: n}, nil
}

// String renders owner/name@vN.
func (m Module) String() string { return fmt.Sprintf("%s/%s@v%d", m.Owner, m.Name, m.Major) }

// Path is owner/name (the package's scope and name).
func (m Module) Path() string { return m.Owner + "/" + m.Name }

// ParseAddress parses owner/name@vN/path.star into its module and path.
func ParseAddress(s string) (Module, string, error) {
	at := strings.Index(s, "@")
	if at < 0 {
		return Module{}, "", fmt.Errorf("address %q: want owner/name@vN/path.star", s)
	}
	slash := strings.Index(s[at:], "/")
	if slash < 0 {
		return Module{}, "", fmt.Errorf("address %q: want owner/name@vN/path.star", s)
	}
	slash += at
	m, err := ParseModule(s[:slash])
	if err != nil {
		return Module{}, "", err
	}
	path := s[slash+1:]
	if path == "" || strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
		return Module{}, "", fmt.Errorf("address %q: bad path", s)
	}
	return m, path, nil
}

// Version is X.Y.Z or X.Y.Z-rc.N.
type Version struct {
	Major, Minor, Patch int
	// RC is the pre-release number; HasRC tells whether it is one.
	RC    int
	HasRC bool
}

// Parse parses a version.
func Parse(s string) (Version, error) {
	m := versionRe.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("version %q: want X.Y.Z or X.Y.Z-rc.N", s)
	}
	v := Version{}
	for i, dst := range []*int{&v.Major, &v.Minor, &v.Patch} {
		if n, err := strconv.Atoi(m[i+1]); err == nil {
			*dst = n
		}
	}
	if m[4] != "" {
		if n, err := strconv.Atoi(m[4]); err == nil {
			v.RC = n
		}
		v.HasRC = true
	}
	return v, nil
}

// String renders the version.
func (v Version) String() string {
	if v.HasRC {
		return fmt.Sprintf("%d.%d.%d-rc.%d", v.Major, v.Minor, v.Patch, v.RC)
	}
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Release drops the pre-release: the release an rc leads to.
func (v Version) Release() Version { return Version{Major: v.Major, Minor: v.Minor, Patch: v.Patch} }

// NextRC is the first rc of the release after v.
func (v Version) NextRC() Version {
	return Version{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1, RC: 1, HasRC: true}
}

// MarshalText is the version on the wire.
func (v Version) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

// UnmarshalText reads a version from the wire.
func (v *Version) UnmarshalText(b []byte) error {
	p, err := Parse(string(b))
	if err != nil {
		return err
	}
	*v = p
	return nil
}

// IsRelease reports whether it is a release (not an rc).
func (v Version) IsRelease() bool { return !v.HasRC }

// Compare orders versions: a release is higher than its own rc; rc.N grows
// with N (golang.org/x/mod/semver semantics).
func (v Version) Compare(o Version) int { return semver.Compare("v"+v.String(), "v"+o.String()) }

// Less reports whether v is below o.
func (v Version) Less(o Version) bool { return v.Compare(o) < 0 }

// Valid reports whether a string is a version.
func Valid(s string) bool { return versionRe.MatchString(s) }

package packages

import (
	"strings"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// ParseTest reads the address a launch, a preset or a schedule names a test
// by: owner/name@vN is the newest stable release of the line, and
// owner/name@X.Y.Z that release. The version is empty for a line.
func ParseTest(address string) (version.Module, string, error) {
	if mod, err := version.ParseModule(address); err == nil && mod.String() == address {
		return mod, "", nil
	}

	mod, ver, err := version.ParseRelease(address)
	if err != nil || mod.Path()+"@"+ver.String() != address {
		return version.Module{}, "", errs.Invalid("want owner/name@vN or owner/name@X.Y.Z[-rc.N]").Because("test_address")
	}

	return mod, ver.String(), nil
}

// TestName is the test's name in its address, without the version.
func TestName(address string) string {
	name, _, _ := strings.Cut(address, "@")

	return name
}

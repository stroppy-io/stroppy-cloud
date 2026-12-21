package spec

import (
	"strings"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/topo"
)

// Cloud names of a run's resources: stroppy-<tenant>-<run8>-<what>. The
// pipeline names them, the server reads a leaked machine's run back.
const (
	cloudNamePrefix = "stroppy-"
	tenantNameRunes = 20
	runNameRunes    = 8
)

// IsPlatformMachine says a cloud machine's name is the platform's.
func IsPlatformMachine(name string) bool { return strings.HasPrefix(name, cloudNamePrefix) }

// CloudNamePrefix is the prefix of every cloud resource a run makes.
func CloudNamePrefix(tenant, runID string) string {
	short := runID
	if len(short) > runNameRunes {
		short = short[:runNameRunes]
	}

	return cloudNamePrefix + topo.Slug(tenant, tenantNameRunes) + "-" + topo.Slug(short, runNameRunes)
}

// RunOfCloudName is the short run id (its first eight characters) of a
// tenant's platform machine, from the machine's cloud name.
func RunOfCloudName(tenant, name string) (string, bool) {
	rest, ok := strings.CutPrefix(name, cloudNamePrefix+topo.Slug(tenant, tenantNameRunes)+"-")
	if !ok || len(rest) <= runNameRunes || rest[runNameRunes] != '-' {
		return "", false
	}

	return rest[:runNameRunes], true
}

package packrun

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/graphene-ci/pipeline/pkg/id"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
)

// activityName is a wire name constant of the activities package.
var activityName = regexp.MustCompile(`\bName[A-Z][A-Za-z0-9]*\s*=\s*"([a-z0-9.:\-]+)"`)

// libraryActivities are the Docker library's activities the run schedules,
// by wire name: the library keeps its names to itself.
var libraryActivities = []string{"docker.install", "docker.container.run", "docker.container.remove", "docker.job"}

// The worker registers what the registration pass discovered. An activity
// the run schedules that the pass did not see fails on Graphene as
// "undiscovered" the moment the run reaches it — and the simulation, which
// answers the activities itself, cannot notice. Every wire name the
// activities package declares is therefore read from its source and looked
// up in what the pass discovered, the Docker library's names with them.
func TestRecordingDeclaresEveryActivity(t *testing.T) {
	t.Parallel()

	definition, err := pipeline.Prepare(id.PipelineId(PipelineID), Run)
	require.NoError(t, err)

	declared := definition.Activities()
	require.Contains(t, declared, events.ActivityName)

	for _, name := range libraryActivities {
		require.Contains(t, declared, name, "the registration pass must discover %s", name)
	}

	sources, err := filepath.Glob(filepath.Join("..", "activities", "*.go"))
	require.NoError(t, err)

	names, found := map[string]bool{}, false
	for _, source := range sources {
		if filepath.Base(source) == "register.go" {
			continue
		}

		text, err := os.ReadFile(source)
		require.NoError(t, err)

		for _, name := range activityName.FindAllStringSubmatch(string(text), -1) {
			names[name[1]] = true
		}
	}

	for name := range names {
		found = true
		require.Contains(t, declared, name, "the registration pass must discover %s", name)
	}

	require.True(t, found, "no wire name was read from the activities package")
}

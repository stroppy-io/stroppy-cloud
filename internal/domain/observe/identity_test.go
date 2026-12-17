package observe

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestPackageLogIdentities(t *testing.T) {
	t.Parallel()

	r := run.Run{
		GrapheneRunID: "sample",
		Snapshot:      run.Snapshot{Pack: &run.PackSnapshot{}},
		State: run.State{
			Machines: map[string]run.MachineState{
				"runner-1": {Role: "worker_custom", AgentID: "attached-agent"},
				"store-1":  {Role: "storage", AgentID: "sample-store-1"},
			},
			Containers: map[string]run.ContainerState{
				"sample-store-1-store": {Machine: "store-1", ID: "docker/sample-store-1-store"},
			},
		},
	}

	id := identitiesOf(r)
	require.Equal(t, []string{"attached-agent"}, id.agents([]string{"worker_custom"}, []string{"runner-1"}))
	require.Equal(t, []string{"-"}, id.agents([]string{"storage"}, []string{"runner-1"}))
	require.Equal(t, []string{"docker/sample-store-1-store"}, id.entities([]string{"store-1-store"}))
	require.Equal(t, []string{"-"}, id.entities([]string{"other-container"}))

	log := LogLine{Fields: map[string]string{spec.AttrEntity: "docker/sample-store-1-store"}}
	id.enrich(&log)
	require.Equal(t, "store-1-store", log.Container)
	require.Equal(t, "store-1", log.Machine)
	require.Equal(t, "storage", log.Role)
}

// A job a package starts (ctx.container) has no record of its own: its lines
// carry the run as entity and the job's Docker name, so the job is named and
// filtered as a container of the run like a service.
func TestPackageJobIsAContainer(t *testing.T) {
	t.Parallel()

	r := run.Run{
		GrapheneRunID: "sample",
		Snapshot:      run.Snapshot{Pack: &run.PackSnapshot{}},
		State: run.State{
			Machines: map[string]run.MachineState{"runner-1": {Role: "runner", AgentID: "sample-runner-1"}},
			Containers: map[string]run.ContainerState{
				"sample-runner-1-s3": {Machine: "runner-1", ID: "docker/sample-runner-1-s3"},
			},
		},
	}
	id := identitiesOf(r)

	log := LogLine{Fields: map[string]string{
		spec.AttrEntity: "run/sample", spec.AttrAgent: "sample-runner-1", spec.AttrJob: "sample-runner-1-ctx-2",
	}}
	id.enrich(&log)
	require.Equal(t, "runner-1-ctx-2", log.Container)
	require.Equal(t, "runner-1", log.Machine)
	require.Equal(t, "runner", log.Role)

	foreign := LogLine{Fields: map[string]string{spec.AttrEntity: "run/sample", spec.AttrJob: "other-runner-1-ctx-2"}}
	id.enrich(&foreign)
	require.Empty(t, foreign.Container)

	require.Equal(t, []string{"sample-runner-1-ctx-2"}, id.jobs([]string{"runner-1-s3", "runner-1-ctx-2"}))
	require.Nil(t, id.jobs([]string{"runner-1-s3"}))
	require.Nil(t, id.jobs(nil))

	facets := id.facets([]run.Facet{
		{Field: spec.AttrEntity, Values: []run.FacetValue{{Value: "docker/sample-runner-1-s3", Count: 3}, {Value: "run/sample", Count: 900}}},
		{Field: spec.AttrJob, Values: []run.FacetValue{{Value: "sample-runner-1-ctx-2", Count: 840}, {Value: "other-ctx-1", Count: 5}}},
	})
	require.Equal(t, []run.Facet{{Field: "container", Values: []run.FacetValue{
		{Value: "runner-1-ctx-2", Count: 840}, {Value: "runner-1-s3", Count: 3},
	}}}, facets)
}

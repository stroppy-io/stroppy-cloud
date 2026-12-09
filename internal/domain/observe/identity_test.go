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

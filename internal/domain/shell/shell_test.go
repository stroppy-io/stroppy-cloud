package shell

import (
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

type shellPty struct {
	namespace, agent string
	opens            int
}

func (p *shellPty) Open(_ context.Context, namespace, agent string, _, _ uint32) (Stream, error) {
	p.namespace, p.agent = namespace, agent
	p.opens++

	return closedStream{}, nil
}

func (*shellPty) Input(context.Context, string, string, Input) error { return nil }

type closedStream struct{}

func (closedStream) Recv() (Chunk, error) { return Chunk{}, io.EOF }
func (closedStream) Close() error         { return nil }

func TestOpenUsesObservedAgentForPackageRuns(t *testing.T) {
	t.Parallel()

	transport := &shellPty{}
	service := NewService(transport)
	r := run.Run{
		Status:            run.StatusRunning,
		GrapheneNamespace: "tenant",
		Snapshot:          run.Snapshot{Pack: &run.PackSnapshot{}},
		State: run.State{Machines: map[string]run.MachineState{
			"worker-1": {Role: "worker", AgentID: "actual-agent"},
			"worker-2": {Role: "worker"},
		}},
	}

	_, err := service.Open(t.Context(), r, "worker-1", 0, 0)
	require.NoError(t, err)
	require.Equal(t, "tenant", transport.namespace)
	require.Equal(t, "actual-agent", transport.agent)

	_, err = service.Open(t.Context(), r, "worker-2", 0, 0)
	require.Equal(t, errs.CodeNotFound, errs.CodeOf(err))
	_, err = service.Open(t.Context(), r, "unlisted", 0, 0)
	require.Equal(t, errs.CodeNotFound, errs.CodeOf(err))

	r.Status = run.StatusCompleted
	_, err = service.Open(t.Context(), r, "worker-1", 0, 0)
	require.Equal(t, errs.CodeConflict, errs.CodeOf(err))
	require.Equal(t, 1, transport.opens)
}

func TestOpenUsesLegacyAgentNameForLegacyRuns(t *testing.T) {
	t.Parallel()

	transport := &shellPty{}
	raw, err := json.Marshal(spec.Run{RunID: "run-name", Machines: []spec.Machine{{Name: "db-1"}}})
	require.NoError(t, err)

	_, err = NewService(transport).Open(t.Context(), run.Run{RunSpec: raw}, "db-1", 0, 0)
	require.NoError(t, err)
	require.Equal(t, spec.AgentName("run-name", "db-1"), transport.agent)
}

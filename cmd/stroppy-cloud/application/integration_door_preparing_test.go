//go:build integration

package application

import (
	"encoding/json"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/graphene"
	"github.com/stroppy-io/stroppy-cloud/pipelines/workflows"
)

// A run exists for the server before its simulation does, and simulating a
// pack run takes time: it loads the package. In that window the projector
// may ask the door about the run. It knows no such workflow then: a
// "completed" there closed the run by its status alone, without a start,
// a step or a result. A duplicate submission is still the same request.
func TestDoorKnowsNoRunBeingPrepared(t *testing.T) {
	f := newFakeGraphene()
	params := json.RawMessage(`{"run_id":"run-1"}`)
	submit := func() (*connect.Response[managementv1.StartRunResponse], error) {
		req := connect.NewRequest(&managementv1.StartRunRequest{
			RunId: "run-1", Pipeline: workflows.PackRunPipelineID, Params: params,
		})
		req.Header().Set(graphene.NamespaceHeader, "ns")

		return f.StartRun(t.Context(), req)
	}

	// The window, as the queue's submission leaves it: the run is in the
	// door's book, its simulation is not installed yet.
	f.mu.Lock()
	r := &doorRun{
		id: "run-1", namespace: "ns", pipeline: workflows.PackRunPipelineID, params: params, hold: -1, preparing: true,
	}
	f.runs[r.id] = r
	f.mu.Unlock()

	_, known := f.lookup("ns", "run-1")
	require.False(t, known, "no workflow until the simulation is installed")

	again, err := submit()
	require.NoError(t, err)
	require.Equal(t, "exists", again.Msg.GetDecision(), "the submission in flight is the same request")

	f.install(r, &simRecord{}, time.Now())
	_, known = f.lookup("ns", "run-1")
	require.True(t, known, "installed: the workflow exists")
}

// A start the door refuses leaves no workflow behind: the run is asked
// about, it is not there; submitted again, it is refused again.
func TestDoorKeepsNoRefusedRun(t *testing.T) {
	f := newFakeGraphene()
	req := connect.NewRequest(&managementv1.StartRunRequest{
		RunId: "run-1", Pipeline: workflows.PackRunPipelineID, Params: json.RawMessage(`{`),
	})
	req.Header().Set(graphene.NamespaceHeader, "ns")

	_, err := f.StartRun(t.Context(), req)
	require.Error(t, err)

	_, known := f.lookup("ns", "run-1")
	require.False(t, known)

	_, err = f.StartRun(t.Context(), req)
	require.Error(t, err, "refused again, not a phantom")
}

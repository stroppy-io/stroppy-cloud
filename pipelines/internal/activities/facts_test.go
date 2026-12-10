package activities

import (
	"context"
	"errors"
	"testing"

	agentflow "github.com/graphene-ci/pipeline/pkg/flow/agent"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A machine's identity is on its agent's record: the processor with its
// topology, the memory, the kernel, and whether it is a VM.
func TestIdentityOf(t *testing.T) {
	t.Parallel()

	inventory := agentflow.State{Facts: &agentflow.MachineFacts{
		Hostname: "db-1", Cpus: 8, MemoryBytes: 34359738368, KernelRelease: "6.8.0-45-generic",
		SystemVendor: "Yandex Cloud", Virtualized: true,
		CPU: &agentflow.CPU{ModelName: "Intel Xeon Platinum 8272", VendorId: "GenuineIntel", Sockets: 1, CoresPerSocket: 8, ThreadsPerCore: 1, NumaNodes: 1},
	}}

	identity, err := IdentityOf(context.Background(), FactsRequest{Agent: "1f0e8c3a-db-1"}, func(_ context.Context, agent string) (agentflow.State, error) {
		require.Equal(t, "1f0e8c3a-db-1", agent, "the agent the run named")

		return inventory, nil
	})
	require.NoError(t, err)
	require.Equal(t, spec.MachineFacts{
		Model: "Intel Xeon Platinum 8272", Vendor: "GenuineIntel", Sockets: 1, CoresPerSocket: 8, ThreadsPerCore: 1, NUMANodes: 1,
		VCPU: 8, RAMGB: 32, Kernel: "6.8.0-45-generic", SystemVendor: "Yandex Cloud", Virtualized: true,
	}, identity)

	// An agent that reported no inventory, or a record that could not be
	// read, is an error of the facts that names the agent.
	_, err = IdentityOf(context.Background(), FactsRequest{Agent: "db-2"}, func(context.Context, string) (agentflow.State, error) {
		return agentflow.State{}, nil
	})
	require.ErrorIs(t, err, ErrFacts)
	require.ErrorContains(t, err, "db-2")

	_, err = IdentityOf(context.Background(), FactsRequest{Agent: "db-3"}, func(context.Context, string) (agentflow.State, error) {
		return agentflow.State{}, errors.New("record gone")
	})
	require.ErrorIs(t, err, ErrFacts)
	require.ErrorContains(t, err, "record gone")
}

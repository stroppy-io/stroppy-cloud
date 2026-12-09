package graphene

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"github.com/graphene-ci/graphene/pkg/proto/management/v1/managementv1connect"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

type standResources struct {
	managementv1connect.ResourcesAPIClient
	state string
	// namespaces are the namespace headers the calls carried.
	namespaces *[]string
}

func (r standResources) Tree(ctx context.Context, _ *connect.Request[managementv1.TreeRequest]) (
	*connect.Response[managementv1.TreeResponse], error,
) {
	*r.namespaces = append(*r.namespaces, NamespaceFrom(ctx))

	return connect.NewResponse(&managementv1.TreeResponse{Roots: []*managementv1.TreeNode{{
		Resource: &managementv1.Resource{Ref: "agent/lab-1", Kind: "agent", Labels: map[string]string{spec.DataDirLabel: "/srv/data"}},
	}}}), nil
}

func (r standResources) Get(context.Context, *connect.Request[managementv1.GetRequest]) (
	*connect.Response[managementv1.GetResponse], error,
) {
	return connect.NewResponse(&managementv1.GetResponse{Resource: &managementv1.Resource{State: []byte(r.state)}}), nil
}

func TestStandMachineReadsObservedFacts(t *testing.T) {
	t.Parallel()

	var namespaces []string
	c := &Client{Resources: standResources{namespaces: &namespaces, state: `{
		"agentConnected":true,"addresses":["192.0.2.1:42"],
		"facts":{"cpus":2,"memoryBytes":4294967296,"cpu":{"modelName":"test-cpu"}}
	}`}}
	machines, err := c.Machines(t.Context(), "t-acme", "lab")
	require.NoError(t, err)
	require.Len(t, machines, 1)
	require.True(t, machines[0].Agent)
	require.Equal(t, "192.0.2.1", machines[0].IP)
	require.Equal(t, &spec.MachineFacts{VCPU: 2, RAMGB: 4, Model: "test-cpu"}, machines[0].Facts)
	require.Equal(t, "/srv/data", machines[0].DataDir, "the enrollment's data directory comes from the agent's label")
	require.Equal(t, []string{"t-acme"}, namespaces, "the stand is read in the tenant's namespace")
}

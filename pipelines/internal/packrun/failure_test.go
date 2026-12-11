package packrun

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestPlatformFailureNamesTheQuotaTheCloudRefused(t *testing.T) {
	t.Parallel()

	refused := errors.New("db-1: vm: Instance/stroppy-stroppy-io-6330738e-db-1: failed: create failed: rpc error: code = " +
		"ResourceExhausted desc = RESOURCE_EXHAUSTED: Quota limit vpc.externalAddresses.count exceeded")

	for _, key := range []string{spec.FailMachine, spec.FailProvision} {
		got := platform(key, refused, "", map[string]string{wordMachine: "db-1"})
		require.Equal(t, spec.FailQuota, got.Failure.Key, key)
		require.Equal(t, spec.FailurePlatform, got.Failure.Type, key)
		require.Equal(t, map[string]string{wordMachine: "db-1", wordQuota: "vpc.externalAddresses.count"}, got.Failure.Params, key)
		require.ErrorContains(t, got, "Quota limit vpc.externalAddresses.count exceeded", key)
	}

	// No parameters of its own: the quota is still there.
	got := platform(spec.FailMachine, refused, "", nil)
	require.Equal(t, map[string]string{wordQuota: "vpc.externalAddresses.count"}, got.Failure.Params)

	// A machine that failed for another reason keeps its key.
	got = platform(spec.FailMachine, errors.New("agent lost"), "", nil)
	require.Equal(t, spec.FailMachine, got.Failure.Key)
	require.Empty(t, got.Failure.Params)

	// A failure outside provisioning keeps its key, whatever the cloud said.
	got = platform(spec.FailDeploy, refused, "", nil)
	require.Equal(t, spec.FailDeploy, got.Failure.Key)
	require.Empty(t, got.Failure.Params)
}

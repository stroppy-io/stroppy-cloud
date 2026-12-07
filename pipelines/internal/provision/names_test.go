package provision

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The names of one run share its prefix; a bucket's name carries its key
// slugged, so a bucket of a stand reads in the console as the run's.
func TestNames(t *testing.T) {
	t.Parallel()

	names := NewNames("acme", "8f1c3f2a-0000-4000-8000-000000000001")
	require.Equal(t, "stroppy-acme-8f1c3f2a", names.Prefix())
	require.Equal(t, "stroppy-acme-8f1c3f2a-db-1", names.Machine("db-1"))
	require.Equal(t, "stroppy-acme-8f1c3f2a-db-1-data", names.Disk("db-1", "data"))
	require.Equal(t, "stroppy-acme-8f1c3f2a-b-artifacts", names.Bucket("artifacts"))
	require.Equal(t, "stroppy-acme-8f1c3f2a-b-my-bucket", names.Bucket("my_bucket"))
	require.Len(t, names.Bucket("a-very-long-resource-key-that-exceeds-the-limit"), len("stroppy-acme-8f1c3f2a-b-")+20)
}

func TestBucketEndpointOfNothing(t *testing.T) {
	t.Parallel()

	require.Empty(t, BucketEndpoint(nil))
}

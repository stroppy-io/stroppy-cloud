package activities

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// An agent's facts blob is the machine's identity: the processor with its
// topology, the memory, the kernel, and whether it is a VM.
func TestReadMachineFacts(t *testing.T) {
	t.Parallel()

	blob := `{"hostname":"db-1","cpus":8,"memoryBytes":34359738368,"kernelRelease":"6.8.0-45-generic",
		"systemVendor":"Yandex.Cloud","virtualized":true,
		"cpu":{"modelName":"Intel Xeon Platinum 8272","vendorId":"GenuineIntel","sockets":1,"coresPerSocket":8,"threadsPerCore":1,"numaNodes":1}}`

	var asked string
	open := func(_ context.Context, location string) (io.ReadCloser, error) {
		asked = location

		return io.NopCloser(strings.NewReader(blob)), nil
	}

	facts, err := ReadMachineFacts(context.Background(), open, FactsRequest{Location: "sha256:abc"})
	require.NoError(t, err)
	require.Equal(t, "sha256:abc", asked, "the digest the agent state carries is the blob's location")
	require.Equal(t, spec.MachineFacts{
		Model: "Intel Xeon Platinum 8272", Vendor: "GenuineIntel", Sockets: 1, CoresPerSocket: 8, ThreadsPerCore: 1, NUMANodes: 1,
		VCPU: 8, RAMGB: 32, Kernel: "6.8.0-45-generic", SystemVendor: "Yandex.Cloud", Virtualized: true,
	}, facts)

	// A bare machine has no processor identity: the rest is still read.
	bare, err := ReadMachineFacts(context.Background(), func(context.Context, string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(`{"cpus":2,"memoryBytes":1073741824}`)), nil
	}, FactsRequest{})
	require.NoError(t, err)
	require.Equal(t, spec.MachineFacts{VCPU: 2, RAMGB: 1}, bare)

	// A blob the store cannot open, or one that is not facts, is an error
	// that names the read.
	_, err = ReadMachineFacts(context.Background(), func(context.Context, string) (io.ReadCloser, error) {
		return nil, errors.New("no such blob")
	}, FactsRequest{Location: "sha256:missing"})
	require.ErrorContains(t, err, "machine facts")

	_, err = ReadMachineFacts(context.Background(), func(context.Context, string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("not json")), nil
	}, FactsRequest{})
	require.ErrorContains(t, err, "machine facts")
}

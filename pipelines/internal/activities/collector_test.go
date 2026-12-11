package activities

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Collector answers from the executor's environment: the two addresses of
// its local OTLP intake, and nothing when the executor has no door.
func TestCollectorReadsTheExecutorsIntake(t *testing.T) {
	t.Setenv("GRAPHENE_OTLP_ENDPOINT", "127.0.0.1:43127")
	t.Setenv("GRAPHENE_OTLP_ENDPOINT_BRIDGE", "172.17.0.1:43127")

	got, err := Collector(t.Context(), CollectorRequest{})
	require.NoError(t, err)
	require.Equal(t, CollectorResult{Loopback: "127.0.0.1:43127", Bridge: "172.17.0.1:43127"}, got)

	// The bridge listener is the one an executor without docker0 lacks.
	t.Setenv("GRAPHENE_OTLP_ENDPOINT_BRIDGE", "")

	got, err = Collector(t.Context(), CollectorRequest{})
	require.NoError(t, err)
	require.Equal(t, CollectorResult{Loopback: "127.0.0.1:43127"}, got)

	t.Setenv("GRAPHENE_OTLP_ENDPOINT", "")

	got, err = Collector(t.Context(), CollectorRequest{})
	require.NoError(t, err)
	require.Equal(t, CollectorResult{}, got)
}

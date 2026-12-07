package activities

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/graphene-ci/pipeline/pkg/machine"
	"github.com/stretchr/testify/require"
)

func TestManagedYDBConfigKeepsCredentialOnAgent(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())
	const endpoint = "grpcs://example.test:2135/region/db"
	const token = "synthetic-token"
	result, err := writeManagedYDBConfig(t.Context(), "job-a", endpoint, token)
	require.NoError(t, err)
	info, err := os.Stat(result)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	data, err := os.ReadFile(result)
	require.NoError(t, err)
	var envelope map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &envelope))
	var drivers map[string]map[string]string
	require.NoError(t, json.Unmarshal(envelope["drivers"], &drivers))
	require.Equal(t, endpoint, drivers["default"]["url"])
	require.Equal(t, token, drivers["default"]["authToken"])

	require.NotContains(t, result, token)
	removed, err := RemoveManagedYDBConfig(t.Context(), "job-a")
	require.NoError(t, err)
	require.True(t, removed)
	require.NoFileExists(t, result)
}

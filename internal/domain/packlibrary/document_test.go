package packlibrary

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// A preset's document leaves out every input that is a secret or has one
// inside.
func TestSecretInputs(t *testing.T) {
	t.Parallel()

	secrets, err := secretInputs(&abi.TestManifest{Schema: json.RawMessage(`{"fields":[
		{"name":"warehouses"},
		{"name":"dsn","secret":true},
		{"name":"env","map":{"valueField":{"name":"value","secret":true}}},
		{"name":"labels","map":{"valueField":{"name":"value"}}},
		{"name":"tokens","list":{"items":[{"name":"token","secret":true}]}}]}`)})
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"dsn": true, "env": true, "tokens": true}, secrets)
}

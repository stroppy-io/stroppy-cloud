package lsp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeclaredRoot(t *testing.T) {
	t.Parallel()

	for key, want := range map[string]string{
		"inputs.segments.vus": "inputs.segments",
		"hints.segments.vus":  "inputs.segments",
		"needs.qphh":          "measures.qphh",
		"measures.qphh":       "measures.qphh",
	} {
		require.Equal(t, want, declaredRoot(key))
	}
}

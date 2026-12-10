package errs

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A launch is shown the integers and the booleans of a refusal's parameters
// and nothing else: no secret or prose passes in them.
func TestDisplayParams(t *testing.T) {
	t.Parallel()

	require.Equal(t,
		map[string]string{"need_gb": "30", "have_gb": "20", "on": "true", "off": "false", "n": "-1"},
		DisplayParams(map[string]string{
			"need_gb": "30", "have_gb": "20", "on": "true", "off": "false", "n": "-1",
			"token": "sekrit", "role": "db", "scale": "1.5",
		}))
	require.Empty(t, DisplayParams(map[string]string{"token": "sekrit"}))
	require.Empty(t, DisplayParams(nil))
}

package metrics_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/metrics"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The adapter asks Victoria with the query scoped to the run's labels, and
// keeps what carries them.
func TestVictoriaValue(t *testing.T) {
	t.Parallel()

	var asked string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Get("query")
		fmt.Fprint(w, `{"status":"success","data":{"result":[{"metric":{"stroppy_run_id":"a"},"value":[1,"0.25"]}]}}`)
	}))
	defer server.Close()

	value, found := metrics.NewVictoria().Value(
		t.Context(), server.URL, "max(share)", map[string]string{spec.LabelRunID: "a"},
	)

	require.True(t, found)
	require.InDelta(t, 0.25, value, 1e-9)
	require.Contains(t, asked, `stroppy_run_id="a"`)
}

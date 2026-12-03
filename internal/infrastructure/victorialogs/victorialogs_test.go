package victorialogs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/logsql"
)

// A stand-in VictoriaLogs answering with one status and body.
func fakeVictoria(t *testing.T, status int, body string) string {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return srv.URL
}

func TestClient(t *testing.T) {
	t.Parallel()

	const query = `error | stats count()`

	t.Run("a valid query passes", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, New(logsql.Target{URL: fakeVictoria(t, http.StatusOK, "")}).ValidateLogsQL(context.Background(), query))
	})

	t.Run("VictoriaLogs' message is the refusal", func(t *testing.T) {
		t.Parallel()

		client := New(logsql.Target{URL: fakeVictoria(t, http.StatusBadRequest, "cannot parse query")})

		var invalid check.LogsQLInvalidError
		require.ErrorAs(t, client.ValidateLogsQL(context.Background(), query), &invalid)
		require.Equal(t, "cannot parse query", invalid.Message)
	})

	t.Run("no target is the unset error, never a pass", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, New(logsql.Target{}).ValidateLogsQL(context.Background(), query), check.ErrLogsQLUnset)
	})

	t.Run("a closed instance is unreachable", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		client := New(logsql.Target{URL: url})

		var unreachable check.LogsQLUnreachableError
		require.ErrorAs(t, client.ValidateLogsQL(context.Background(), query), &unreachable)
	})
}

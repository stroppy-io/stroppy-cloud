package logsql

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
)

// seenForm is what the stand-in VictoriaLogs was asked.
type seenForm struct {
	path, query, limit string
}

// fakeVictoria is a stand-in VictoriaLogs answering with one status and
// body; it records the request it saw.
func fakeVictoria(t *testing.T, status int, body string) (*httptest.Server, *seenForm) {
	t.Helper()

	seen := &seenForm{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.path = r.URL.Path
		_ = r.ParseForm()
		seen.query = r.Form.Get("query")
		seen.limit = r.Form.Get("limit")

		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return srv, seen
}

func TestValidator(t *testing.T) {
	t.Parallel()

	const query = "error | stats count()"

	t.Run("a valid query is asked for nothing and answers nothing", func(t *testing.T) {
		t.Parallel()
		srv, seen := fakeVictoria(t, http.StatusOK, `{"_stream":"x"}`+"\n")

		require.NoError(t, New(Target{URL: srv.URL}, nil).ValidateLogsQL(context.Background(), query))
		require.Equal(t, "/select/logsql/query", seen.path)
		require.Equal(t, query, seen.query)
		require.Equal(t, "0", seen.limit)
	})

	t.Run("a syntax error is the instance's message", func(t *testing.T) {
		t.Parallel()
		srv, _ := fakeVictoria(t, http.StatusBadRequest, "cannot parse query: unexpected token \"stats\"")

		err := New(Target{URL: srv.URL}, nil).ValidateLogsQL(context.Background(), query)

		var invalid check.LogsQLInvalidError
		require.ErrorAs(t, err, &invalid)
		require.Equal(t, `cannot parse query: unexpected token "stats"`, invalid.Message)
	})

	t.Run("an unexpected status is unreachable", func(t *testing.T) {
		t.Parallel()
		srv, seen := fakeVictoria(t, http.StatusServiceUnavailable, "starting")

		err := New(Target{URL: srv.URL + "/"}, nil).ValidateLogsQL(context.Background(), query)

		var unreachable check.LogsQLUnreachableError
		require.ErrorAs(t, err, &unreachable)
		require.ErrorIs(t, unreachable.Cause, ErrUnexpectedStatus)
		require.Contains(t, unreachable.Cause.Error(), "503")
		require.Equal(t, "/select/logsql/query", seen.path)
	})

	t.Run("a closed door is unreachable", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()

		err := New(Target{URL: url}, nil).ValidateLogsQL(context.Background(), query)

		var unreachable check.LogsQLUnreachableError
		require.ErrorAs(t, err, &unreachable)
	})

	t.Run("the target's timeout cuts a hanging instance", func(t *testing.T) {
		t.Parallel()
		released := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			<-released
		}))
		t.Cleanup(func() {
			close(released)
			srv.Close()
		})

		err := New(Target{URL: srv.URL, Timeout: 100 * time.Millisecond}, nil).ValidateLogsQL(context.Background(), query)

		var unreachable check.LogsQLUnreachableError
		require.ErrorAs(t, err, &unreachable)
		require.ErrorIs(t, unreachable.Cause, context.DeadlineExceeded)
	})

	t.Run("no target and the unset validator are unset", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, New(Target{}, nil).ValidateLogsQL(context.Background(), query), check.ErrLogsQLUnset)
		require.ErrorIs(t, check.NoLogsQL{}.ValidateLogsQL(context.Background(), query), check.ErrLogsQLUnset)
		require.True(t, IsUnset(check.ErrLogsQLUnset))
		require.False(t, IsUnset(nil))
	})
}

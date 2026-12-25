package http

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A long JSON answer (a run's metric names take megabytes) goes compressed to
// a client that asks for it; a file stays as it is.
func TestCompressesJSON(t *testing.T) {
	t.Parallel()

	body := strings.Repeat(`{"name":"vm_rows"}`, 1000)

	for _, tc := range []struct {
		name, contentType, accept, want string
	}{
		{"a client that takes gzip", "application/json; charset=utf-8", "gzip, br", "gzip"},
		{"a client that takes nothing", "application/json; charset=utf-8", "", ""},
		{"a saved file", "application/octet-stream", "gzip", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			router, err := New(Deps{API: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				_, _ = io.WriteString(w, body)
			})})
			require.NoError(t, err)

			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/t/acme/runs", nil)
			request.Header.Set("Accept-Encoding", tc.accept)

			answer := httptest.NewRecorder()
			router.ServeHTTP(answer, request)
			require.Equal(t, tc.want, answer.Header().Get("Content-Encoding"))

			var got io.Reader = answer.Body
			if tc.want == "gzip" {
				require.Less(t, answer.Body.Len(), len(body)/10)

				got, err = gzip.NewReader(answer.Body)
				require.NoError(t, err)
			}

			text, err := io.ReadAll(got)
			require.NoError(t, err)
			require.Equal(t, body, string(text))
		})
	}
}

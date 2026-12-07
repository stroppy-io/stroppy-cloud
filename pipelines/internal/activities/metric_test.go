package activities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// victoria serves one canned instant answer.
func victoria(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A wrong request is not the canned answer's: it fails as a refusal.
		if r.URL.Path != "/api/v1/query" || !strings.HasPrefix(r.URL.Query().Get("query"), `up{job="x"`) {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	return server
}

const instantAnswer = `{"status":"success","data":{"resultType":"vector","result":[
  {"metric":{"__name__":"up","job":"x","stroppy_run_id":"r1"},"value":[1700000000,"1"]},
  {"metric":{"__name__":"up","job":"x","stroppy_run_id":"r2"},"value":[1700000000,"0"]},
  {"metric":{"__name__":"up","job":"x"},"value":[]}
]}}`

func TestMetricQuery(t *testing.T) {
	t.Parallel()

	server := victoria(t, http.StatusOK, instantAnswer)

	got, err := MetricQuery(context.Background(), MetricQueryRequest{
		URL: server.URL + "/", Query: `up{job="x"}`, Labels: map[string]string{"stroppy_run_id": "r1"},
	})
	require.NoError(t, err)
	require.Equal(t, []Sample{{Metric: map[string]string{"__name__": "up", "job": "x", "stroppy_run_id": "r1"}, Value: 1}}, got.Samples)

	everything, err := MetricQuery(context.Background(), MetricQueryRequest{URL: server.URL, Query: `up{job="x"}`})
	require.NoError(t, err)
	require.Len(t, everything.Samples, 2)
	require.InDelta(t, 0, everything.Samples[1].Value, 0)
}

func TestMetricQueryRefusals(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		status int
		body   string
		want   string
	}{
		"victoria error": {http.StatusOK, `{"status":"error","errorType":"bad_data","error":"parse error"}`, "parse error"},
		"http error":     {http.StatusInternalServerError, `oops`, "500"},
		"not json":       {http.StatusOK, `<html>`, "200"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			server := victoria(t, c.status, c.body)

			_, err := MetricQuery(context.Background(), MetricQueryRequest{URL: server.URL, Query: `up{job="x"}`})
			require.ErrorContains(t, err, c.want)
		})
	}

	_, err := MetricQuery(context.Background(), MetricQueryRequest{URL: "http://127.0.0.1:1", Query: "up"})
	require.ErrorContains(t, err, "victoria")
}

func TestReturnedMetricScope(t *testing.T) {
	t.Parallel()
	metric := map[string]string{"job": "x", "run": "r1"}
	require.False(t, scopeMismatch(metric, map[string]string{"run": "r1"}))
	require.False(t, scopeMismatch(metric, nil))
	require.True(t, scopeMismatch(metric, map[string]string{"run": "r2"}))
	require.False(t, scopeMismatch(metric, map[string]string{"absent": "r1"}))
}

func TestMetricQueryScopesBeforeAggregation(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		if params.Get("query") != `sum(m{stroppy_run_id="r1"})` || params.Get("time") != "2023-11-14T22:13:20.125Z" {
			w.WriteHeader(http.StatusBadRequest)

			return
		}

		_, _ = w.Write([]byte(`{"status":"success","data":{"result":[{"metric":{},"value":[1700000000.125,"42"]}]}}`))
	}))
	t.Cleanup(server.Close)

	got, err := MetricQuery(t.Context(), MetricQueryRequest{
		URL: server.URL, Query: "sum(m)", At: time.Unix(1_700_000_000, 125000000),
		Labels: map[string]string{"stroppy_run_id": "r1"},
	})
	require.NoError(t, err)
	require.Len(t, got.Samples, 1)
	require.InDelta(t, 42, got.Samples[0].Value, 0)
}

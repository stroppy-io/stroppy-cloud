package telemetryarchive_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/graphene"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/telemetryarchive"
)

var errIndex = errors.New("no database")

// archived is a store that answers every path with one body and keeps what
// it was asked.
func archived(t *testing.T, status int, body string) (*telemetryarchive.Reader, *url.Values) {
	t.Helper()

	asked := &url.Values{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}

		*asked = r.Form
		w.WriteHeader(status)

		if _, err := w.Write([]byte(body)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)

	return telemetryarchive.NewReader(telemetryarchive.Endpoints{
		MetricsURL: server.URL, LogsURL: server.URL, TracesURL: server.URL,
	}, time.Minute), asked
}

func scopeOfRun() observe.Scope { return observe.Scope{Namespace: "t-acme", Run: "r-1"} }

func TestReaderPagesLogs(t *testing.T) {
	t.Parallel()

	reader, asked := archived(t, http.StatusOK,
		`{"_time":"2026-12-25T10:00:00.000000001Z","_msg":"one","severity_text":"error","stream":"stderr"}`+"\n"+
			`{"_time":"2026-12-25T10:00:00.000000002Z","_msg":"two"}`+"\n")

	page, err := reader.Logs(t.Context(), scopeOfRun(), &managementv1.LogsRequest{
		Ref: "run/other", Query: "error OR warn", Order: "asc", Limit: 1, SinceUnixNano: 1,
	})
	require.NoError(t, err)
	require.Len(t, page.Records, 1)
	require.Equal(t, "one", page.Records[0].GetBody())
	require.Equal(t, "ERROR", page.Records[0].GetSeverity())
	require.Equal(t, "stderr", page.Records[0].GetAttributes()["stream"])
	require.True(t, page.End.GetTruncated())
	require.Contains(t, asked.Get("query"), `"graphene.run":="r-1"`, "the scope names the run, not the request")
	require.NotContains(t, asked.Get("query"), "other")
	require.Contains(t, asked.Get("query"), "(error OR warn)")

	_, err = reader.Logs(t.Context(), scopeOfRun(), &managementv1.LogsRequest{PageToken: page.End.GetNextPageToken(), Limit: 1})
	require.NoError(t, err)
	require.Contains(t, asked.Get("query"), "offset 1")
}

func TestReaderCountsFacets(t *testing.T) {
	t.Parallel()

	reader, asked := archived(t, http.StatusOK, `{"values":[{"value":"stdout","hits":7}]}`)

	res, err := reader.LogFacets(t.Context(), scopeOfRun(), &managementv1.LogFacetsRequest{
		Selection: &managementv1.LogsRequest{SinceUnixNano: 1}, Fields: []string{"stream"}, Limit: 5,
	})
	require.NoError(t, err)
	require.Equal(t, "stream", res.GetFacets()[0].GetField())
	require.EqualValues(t, 7, res.GetFacets()[0].GetValues()[0].GetHits())
	require.Equal(t, "5", asked.Get("limit"))
}

func TestReaderScopesMetrics(t *testing.T) {
	t.Parallel()

	reader, asked := archived(t, http.StatusOK, `{"status":"success"}`)
	start := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	raw, err := reader.Metrics(t.Context(), scopeOfRun(), &managementv1.MetricsRequest{
		Query: "sum(up)", StartUnixNano: start.UnixNano(), EndUnixNano: start.Add(time.Hour).UnixNano(), StepSeconds: 30,
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"status":"success"}`, string(raw))
	require.Equal(t, "sum(up)", asked.Get("query"))
	require.Equal(t, "30s", asked.Get("step"))
	require.Contains(t, (*asked)["extra_filters[]"], `{"graphene.namespace"="t-acme","graphene.run"="r-1"}`)
}

func TestReaderListsSeries(t *testing.T) {
	t.Parallel()

	reader, asked := archived(t, http.StatusOK, `{"status":"success","data":[`+
		`{"__name__":"pg_up","graphene.agent":"db-1","server":"a"},{"__name__":"pg_up","graphene.agent":"db-1","server":"b"}]}`)
	start := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	list, err := reader.MetricSeries(t.Context(), scopeOfRun(), &managementv1.MetricSeriesRequest{
		StartUnixNano: start.UnixNano(), EndUnixNano: start.Add(time.Hour).UnixNano(),
		By: []string{"__name__", "graphene.agent"}, Labels: map[string]string{"graphene.agent": "db-1"},
	})
	require.NoError(t, err)
	require.Len(t, list.GetGroups(), 1)
	require.Equal(t, []string{"pg_up", "db-1"}, list.GetGroups()[0].GetValues())
	require.EqualValues(t, 2, list.GetGroups()[0].GetSeries())
	require.Contains(t, (*asked)["match[]"], `{"graphene.namespace"="t-acme","graphene.run"="r-1","graphene.agent"="db-1"}`)
}

// scanning is a metrics store that refuses its first reads the way a cold
// index does, and counts all of them.
func scanning(t *testing.T, refusals int32, status int) (*telemetryarchive.Reader, *atomic.Int32) {
	t.Helper()

	reads := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if reads.Add(1) <= refusals {
			w.WriteHeader(status)

			return
		}

		if _, err := w.Write([]byte(`{"status":"success","data":[]}`)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)

	return telemetryarchive.NewReader(telemetryarchive.Endpoints{MetricsURL: server.URL}, time.Minute), reads
}

func TestReaderAsksAColdIndexAgain(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name            string
		refusals, reads int32
		status          int
		code            errs.Code
	}{
		{"a warm index", 0, 1, http.StatusOK, ""},
		{"both spellings of the scope are cold", 2, 3, http.StatusUnprocessableEntity, ""},
		{"a query it never takes", 9, 3, http.StatusUnprocessableEntity, errs.CodeInvalid},
		{"a malformed query", 9, 1, http.StatusBadRequest, errs.CodeInvalid},
		{"a broken store", 9, 1, http.StatusBadGateway, errs.CodeUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			for kind, read := range map[string]func(*telemetryarchive.Reader) error{
				"series": func(reader *telemetryarchive.Reader) error {
					_, err := reader.MetricSeries(t.Context(), scopeOfRun(), &managementv1.MetricSeriesRequest{By: []string{"__name__"}})

					return err
				},
				"range": func(reader *telemetryarchive.Reader) error {
					_, err := reader.Metrics(t.Context(), scopeOfRun(), &managementv1.MetricsRequest{Query: "up"})

					return err
				},
			} {
				reader, reads := scanning(t, tc.refusals, tc.status)
				err := read(reader)
				require.Equal(t, tc.reads, reads.Load(), kind)

				if tc.code == "" {
					require.NoError(t, err, kind)
				} else {
					require.Equal(t, tc.code, errs.CodeOf(err), "%s: %v", kind, err)
				}
			}
		})
	}
}

func TestReaderSearchesTraces(t *testing.T) {
	t.Parallel()

	reader, asked := archived(t, http.StatusOK, `{"data":[]}`)

	raw, err := reader.Traces(t.Context(), scopeOfRun(), &managementv1.TraceRequest{Query: "service=pipeline&start=5", Limit: 3})
	require.NoError(t, err)
	require.JSONEq(t, `{"data":[]}`, string(raw))
	require.Equal(t, "pipeline", asked.Get("service"))
	require.Equal(t, "5", asked.Get("start"))
	require.JSONEq(t, `{"graphene.entity":"run/r-1"}`, asked.Get("tags"), "the last of the two ways a run is named")
}

func TestReaderRefusals(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		scope  observe.Scope
		req    *managementv1.LogsRequest
		code   errs.Code
	}{
		{"no run", http.StatusOK, observe.Scope{Namespace: "t-acme"}, &managementv1.LogsRequest{}, errs.CodeInvalid},
		{"a closed fence", http.StatusOK, scopeOfRun(), &managementv1.LogsRequest{Query: "*) OR (x"}, errs.CodeInvalid},
		{"a foreign token", http.StatusOK, scopeOfRun(), &managementv1.LogsRequest{PageToken: "?"}, errs.CodeInvalid},
		{"too many lines", http.StatusOK, scopeOfRun(), &managementv1.LogsRequest{Limit: 1 << 20}, errs.CodeInvalid},
		{"a bad query", http.StatusBadRequest, scopeOfRun(), &managementv1.LogsRequest{Query: "x"}, errs.CodeInvalid},
		{"a broken store", http.StatusBadGateway, scopeOfRun(), &managementv1.LogsRequest{}, errs.CodeUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			reader, _ := archived(t, tc.status, "")
			_, err := reader.Logs(t.Context(), tc.scope, tc.req)
			require.Equal(t, tc.code, errs.CodeOf(err), "%v", err)
		})
	}
}

// index holds one run.
type index struct {
	run string
	err error
}

func (i index) Holds(_ context.Context, namespace, run string) (bool, error) {
	return namespace == "t-acme" && run == i.run, i.err
}

// named answers with its name.
type named string

func (n named) Logs(context.Context, observe.Scope, *managementv1.LogsRequest) (graphene.LogRecords, error) {
	return graphene.LogRecords{Records: []*managementv1.LogRecord{{Body: string(n)}}}, nil
}

func (n named) LogFacets(context.Context, observe.Scope, *managementv1.LogFacetsRequest,
) (*managementv1.LogFacetsResponse, error) {
	return &managementv1.LogFacetsResponse{Facets: []*managementv1.LogFacetsResponse_Facet{{Field: string(n)}}}, nil
}

func (n named) Metrics(context.Context, observe.Scope, *managementv1.MetricsRequest) (json.RawMessage, error) {
	return json.RawMessage(n), nil
}

func (n named) MetricSeries(context.Context, observe.Scope, *managementv1.MetricSeriesRequest,
) (*managementv1.MetricSeriesResponse, error) {
	return &managementv1.MetricSeriesResponse{By: []string{string(n)}}, nil
}

func (n named) Traces(context.Context, observe.Scope, *managementv1.TraceRequest) (json.RawMessage, error) {
	return json.RawMessage(n), nil
}

// answers are the five answers of a source.
func answers(t *testing.T, from graphene.Telemetry, scope observe.Scope) []string {
	t.Helper()

	logs, err := from.Logs(t.Context(), scope, nil)
	require.NoError(t, err)
	facets, err := from.LogFacets(t.Context(), scope, nil)
	require.NoError(t, err)
	metrics, err := from.Metrics(t.Context(), scope, nil)
	require.NoError(t, err)
	series, err := from.MetricSeries(t.Context(), scope, nil)
	require.NoError(t, err)
	traces, err := from.Traces(t.Context(), scope, nil)
	require.NoError(t, err)

	return []string{logs.Records[0].GetBody(), facets.GetFacets()[0].GetField(), string(metrics), series.GetBy()[0], string(traces)}
}

func TestRouterReadsArchivedRunsFromTheArchive(t *testing.T) {
	t.Parallel()

	router := telemetryarchive.NewRouter(index{run: "r-1"}, named("shared"), named("kept"))

	require.Equal(t, []string{"kept", "kept", "kept", "kept", "kept"}, answers(t, router, scopeOfRun()))
	require.Equal(t, []string{"shared", "shared", "shared", "shared", "shared"},
		answers(t, router, observe.Scope{Namespace: "t-acme", Run: "r-2"}))
}

func TestRouterWithoutAnArchive(t *testing.T) {
	t.Parallel()

	router := telemetryarchive.NewRouter(telemetryarchive.NoRuns{}, named("shared"), named("kept"))
	require.Equal(t, []string{"shared", "shared", "shared", "shared", "shared"}, answers(t, router, scopeOfRun()))
}

func TestRouterWithoutItsIndexReadsNothing(t *testing.T) {
	t.Parallel()

	router := telemetryarchive.NewRouter(index{err: errIndex}, named("shared"), named("kept"))

	_, err := router.Logs(t.Context(), scopeOfRun(), nil)
	require.ErrorIs(t, err, errIndex)
	_, err = router.LogFacets(t.Context(), scopeOfRun(), nil)
	require.ErrorIs(t, err, errIndex)
	_, err = router.Metrics(t.Context(), scopeOfRun(), nil)
	require.ErrorIs(t, err, errIndex)
	_, err = router.MetricSeries(t.Context(), scopeOfRun(), nil)
	require.ErrorIs(t, err, errIndex)
	_, err = router.Traces(t.Context(), scopeOfRun(), nil)
	require.ErrorIs(t, err, errIndex)
}

package telemetryarchive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"github.com/graphene-ci/graphene/pkg/telemetry"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/graphene"
)

const (
	pathJaeger = "/select/jaeger"

	orderDesc = "desc"

	// spellings is how many ways a store writes the scope's labels: with dots
	// and with underscores.
	spellings = 2
)

// Reader answers for archived runs exactly as Graphene's door does for the
// others: with Graphene's own drivers, over the archive's stores.
type Reader struct {
	logs    *telemetry.LogsQL
	metrics *telemetry.PromQL
	traces  *telemetry.Jaeger
	timeout time.Duration
}

var _ graphene.Telemetry = (*Reader)(nil)

// NewReader builds the reader of one set of stores; timeout bounds one read.
func NewReader(stores Endpoints, timeout time.Duration) *Reader {
	client := newClient()

	return &Reader{
		logs:    &telemetry.LogsQL{Base: stores.LogsURL, Client: client},
		metrics: &telemetry.PromQL{Base: stores.MetricsURL, Client: client, ExtraFilters: true},
		traces:  &telemetry.Jaeger{Base: stores.TracesURL + pathJaeger, Client: client},
		timeout: timeout,
	}
}

// bounded is the selector of the scope's run and the deadline of a read.
func (r *Reader) bounded(ctx context.Context, scope observe.Scope,
) (context.Context, context.CancelFunc, telemetry.Selector, error) {
	if err := graphene.Scoped(scope); err != nil {
		return nil, nil, telemetry.Selector{}, fmt.Errorf("archive: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)

	return ctx, cancel, telemetry.SelectorFor(scope.Namespace, "run/"+scope.Run), nil
}

// Logs reads one page of records.
func (r *Reader) Logs(ctx context.Context, scope observe.Scope, req *managementv1.LogsRequest,
) (graphene.LogRecords, error) {
	ctx, cancel, run, err := r.bounded(ctx, scope)
	if err != nil {
		return graphene.LogRecords{}, err
	}
	defer cancel()

	query, err := logQueryOf(req)
	if err != nil {
		return graphene.LogRecords{}, refusal(err)
	}

	page, err := r.logs.Query(ctx, run, query)
	if err != nil {
		return graphene.LogRecords{}, refusal(err)
	}

	out := graphene.LogRecords{
		Records: make([]*managementv1.LogRecord, 0, len(page.Records)),
		End:     &managementv1.LogPage{Truncated: page.Truncated},
	}

	for i := range page.Records {
		record := &page.Records[i]
		out.Records = append(out.Records, &managementv1.LogRecord{
			TimeUnixNano: record.Time.UnixNano(), Severity: record.Severity, Body: record.Body, Attributes: record.Attributes,
		})
	}

	if page.Truncated {
		out.End.NextPageToken = page.Next.Token()
	}

	return out, nil
}

// LogFacets counts the values of fields.
func (r *Reader) LogFacets(ctx context.Context, scope observe.Scope, req *managementv1.LogFacetsRequest,
) (*managementv1.LogFacetsResponse, error) {
	ctx, cancel, run, err := r.bounded(ctx, scope)
	if err != nil {
		return nil, err
	}
	defer cancel()

	query, err := logQueryOf(req.GetSelection())
	if err != nil {
		return nil, refusal(err)
	}

	facets, err := r.logs.Facets(ctx, run, query, req.GetFields(), int(req.GetLimit()))
	if err != nil {
		return nil, refusal(err)
	}

	out := &managementv1.LogFacetsResponse{}

	for _, facet := range facets {
		values := make([]*managementv1.LogFacetsResponse_Value, 0, len(facet.Values))
		for _, value := range facet.Values {
			values = append(values, &managementv1.LogFacetsResponse_Value{Value: value.Value, Hits: value.Hits})
		}

		out.Facets = append(out.Facets, &managementv1.LogFacetsResponse_Facet{Field: facet.Field, Values: values})
	}

	return out, nil
}

// Metrics reads one range answer.
func (r *Reader) Metrics(ctx context.Context, scope observe.Scope, req *managementv1.MetricsRequest,
) (json.RawMessage, error) {
	ctx, cancel, run, err := r.bounded(ctx, scope)
	if err != nil {
		return nil, err
	}
	defer cancel()

	query := telemetry.MetricsQuery{
		Start: unixTime(req.GetStartUnixNano()), End: unixTime(req.GetEndUnixNano()),
		Step: time.Duration(req.GetStepSeconds()) * time.Second, Expr: req.GetQuery(),
	}.WithWindow(time.Now())

	var answer json.RawMessage

	if err := settled(func() error {
		var err error
		if answer, err = r.metrics.Series(ctx, run, query); err != nil {
			return fmt.Errorf("range: %w", err)
		}

		return nil
	}); err != nil {
		return nil, refusal(err)
	}

	return answer, nil
}

// MetricSeries lists series from the index.
func (r *Reader) MetricSeries(ctx context.Context, scope observe.Scope, req *managementv1.MetricSeriesRequest,
) (*managementv1.MetricSeriesResponse, error) {
	ctx, cancel, run, err := r.bounded(ctx, scope)
	if err != nil {
		return nil, err
	}
	defer cancel()

	query := telemetry.SeriesQuery{
		Start: unixTime(req.GetStartUnixNano()), End: unixTime(req.GetEndUnixNano()),
		By: req.GetBy(), Labels: req.GetLabels(), Limit: int(req.GetLimit()),
	}.WithWindow(time.Now())

	var list telemetry.SeriesList

	if err := settled(func() error {
		var err error
		if list, err = r.metrics.MetricSeries(ctx, run, query); err != nil {
			return fmt.Errorf("series: %w", err)
		}

		return nil
	}); err != nil {
		return nil, refusal(err)
	}

	out := &managementv1.MetricSeriesResponse{
		By: list.By, Truncated: list.Truncated,
		Groups: make([]*managementv1.MetricSeriesResponse_Group, 0, len(list.Groups)),
	}
	for _, group := range list.Groups {
		out.Groups = append(out.Groups, &managementv1.MetricSeriesResponse_Group{Values: group.Values, Series: group.Series})
	}

	return out, nil
}

// Traces reads one search answer.
func (r *Reader) Traces(ctx context.Context, scope observe.Scope, req *managementv1.TraceRequest,
) (json.RawMessage, error) {
	ctx, cancel, run, err := r.bounded(ctx, scope)
	if err != nil {
		return nil, err
	}
	defer cancel()

	answer, err := r.traces.Search(ctx, run, req.GetQuery(), int(req.GetLimit()))
	if err != nil {
		return nil, refusal(err)
	}

	return answer, nil
}

// settled asks the metrics' index until it takes the read. The store starts
// with the label it believes the cheapest, and a cold index can believe that of
// the tenant, whose series are too many to walk: it answers 422 and remembers
// what the label costs. Each spelling of the scope is learned separately.
func settled(read func() error) error {
	for range spellings {
		err := read()

		var refused *telemetry.BackendError
		if !errors.As(err, &refused) || refused.Status != http.StatusUnprocessableEntity {
			return err
		}
	}

	return read()
}

// logQueryOf reads a selection as the door does.
func logQueryOf(req *managementv1.LogsRequest) (telemetry.LogQuery, error) {
	query := telemetry.LogQuery{
		Since: unixTime(req.GetSinceUnixNano()), Until: unixTime(req.GetUntilUnixNano()),
		Limit: int(req.GetLimit()), Desc: req.GetOrder() == orderDesc,
		Filter: req.GetQuery(), Severities: req.GetSeverities(), Text: req.GetText(),
	}

	if token := req.GetPageToken(); token != "" {
		cursor, err := telemetry.ParseLogCursor(token)
		if err != nil {
			return telemetry.LogQuery{}, &telemetry.ClientError{Msg: "page token: " + err.Error()}
		}

		query.Cursor = cursor
	}

	if err := query.Validate(); err != nil {
		return telemetry.LogQuery{}, fmt.Errorf("logs: %w", err)
	}

	return query, nil
}

// unixTime is a bound of a request; none for zero.
func unixTime(nanos int64) time.Time {
	if nanos == 0 {
		return time.Time{}
	}

	return time.Unix(0, nanos)
}

// refusal tells the reader's mistake from the archive's failure.
func refusal(err error) error {
	var (
		client  *telemetry.ClientError
		backend *telemetry.BackendError
	)

	if errors.As(err, &client) || (errors.As(err, &backend) && backend.ClientFault()) {
		return errs.Wrap(errs.CodeInvalid, "telemetry query", err)
	}

	return errs.Wrap(errs.CodeUnavailable, "telemetry archive", err).Because("telemetry_unavailable")
}

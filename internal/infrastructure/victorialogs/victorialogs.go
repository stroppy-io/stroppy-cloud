// Package victorialogs is the server's VictoriaLogs client for LogsQL
// validation: the pipelines module's validator over an HTTP transport the
// telemetry traces, and a span per validation naming its outcome.
package victorialogs

import (
	"context"
	"errors"
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/logsql"
)

// Client validates LogsQL expressions through VictoriaLogs.
type Client struct {
	validator check.LogsQL
	tracer    trace.Tracer
}

// tracerName is the component every span of the client belongs to.
const tracerName = "stroppy-cloud/victorialogs"

// New builds the client over the target: a plain validator under an HTTP
// transport the telemetry traces. No target is a validator that leaves
// every query unchecked (the checks report it, nothing passes silently).
func New(target logsql.Target) *Client {
	transport := otelhttp.NewTransport(http.DefaultTransport)

	return &Client{
		validator: logsql.New(target, &http.Client{Transport: transport}),
		tracer:    otel.Tracer(tracerName),
	}
}

// ValidateLogsQL asks VictoriaLogs about one expression under a span of
// its own: the outcome is an attribute (a bounded set), the expression
// itself never reaches the telemetry.
func (c *Client) ValidateLogsQL(ctx context.Context, query string) error {
	ctx, span := c.tracer.Start(ctx, "stroppy-cloud.victorialogs.validate_logsql")
	defer span.End()

	err := c.validator.ValidateLogsQL(ctx, query)

	var (
		invalid     check.LogsQLInvalidError
		unreachable check.LogsQLUnreachableError
	)

	switch {
	case err == nil:
		span.SetAttributes(attribute.String("logsql.outcome", "valid"))
	case errors.As(err, &invalid):
		span.SetAttributes(attribute.String("logsql.outcome", "invalid"))
	case errors.As(err, &unreachable):
		span.SetAttributes(attribute.String("logsql.outcome", "unreachable"))
		span.RecordError(err)
		span.SetStatus(codes.Error, "VictoriaLogs is unreachable")
	case errors.Is(err, check.ErrLogsQLUnset):
		span.SetAttributes(attribute.String("logsql.outcome", "unset"))
	default:
		span.SetAttributes(attribute.String("logsql.outcome", "unreachable"))
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}

	return err
}

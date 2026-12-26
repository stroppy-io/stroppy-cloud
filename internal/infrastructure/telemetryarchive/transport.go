package telemetryarchive

import (
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const (
	idleConnections = 16
	idleTimeout     = 90 * time.Second
)

// newClient has connections of its own: a copy lasts minutes, and nobody who
// closes the idle connections of the process's shared transport may break it.
func newClient() *http.Client {
	return &http.Client{Transport: otelhttp.NewTransport(&http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConnsPerHost: idleConnections,
		IdleConnTimeout:     idleTimeout,
	})}
}

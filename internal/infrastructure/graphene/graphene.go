// Package graphene is the server's door to the Graphene installation:
// config, client construction and the operations the facade needs, scoped
// per tenant namespace. Transport is decided in client.go.
package graphene

import "time"

// Config is the `infra.graphene` section. The single service account
// (rolebinding namespace "*") authenticates every call; the tenant
// namespace travels per request.
type Config struct {
	// Address is the Graphene door, host:port.
	Address string `json:"address" schemapb:"min_len=1"`
	// Token is the service-account token (secret; env only).
	Token string `json:"token" schemapb:"min_len=1;secret=true"`
	// Insecure switches to plain HTTP (dev installations only).
	Insecure bool `json:"insecure" schemapb:"default=false"`
	// CallTimeout bounds one request-response call (retries included) when
	// the caller set no earlier deadline; streams are not bounded. A user
	// waits for these calls, so a hung Graphene fails them fast.
	CallTimeout time.Duration `json:"call_timeout" schemapb:"default=10s"`
	// CancelTimeout is how long a run may stay canceling with nothing new
	// from Graphene before the server ends it and releases its resources
	// itself: a release can remove the run's pipeline, and with it the
	// worker that would answer the cancel and tear the stand down.
	CancelTimeout time.Duration `json:"cancel_timeout" schemapb:"default=30m;gte=1m"`
}

// NamespaceHeader carries the tenant namespace on every call.
const NamespaceHeader = "x-graphene-namespace"

//go:build integration

package application

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/graphene"
)

// The console stays up while Graphene stalls: readiness follows the
// database only, and the stall shows as a down component of /public/health.
// On 2026-12-17 Temporal lost its history replica for eight minutes, the
// Graphene door stalled, and readiness that waited on it took the only pod
// out of the balancer: every page answered 503, those that need no run too.
func TestReadinessOutlivesAGrapheneStall(t *testing.T) {
	t.Parallel()

	e := e2eServer(t)
	stalled := &Infra{
		Postgres: e.app.infra.Postgres,
		Graphene: graphene.New(&graphene.Config{Address: "127.0.0.1:1", Token: "test", Insecure: true}),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	require.True(t, stalled.Probe().Check(ctx).OK(), "readiness must not wait on Graphene")
	require.False(t, stalled.Probes()["graphene"].Check(ctx).OK(), "health must name the stalled Graphene")
	require.True(t, stalled.Probes()["postgres"].Check(ctx).OK())
}

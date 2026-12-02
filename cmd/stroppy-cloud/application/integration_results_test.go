//go:build integration

package application

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/results"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
)

/*
RESULTS (§12.2): the run_results table over real Postgres — a batch is
idempotent on (run, measure, labels), the platform labels ride on every
row, and the comparable-run queries read what the design names.
*/

// seedRun inserts a minimal run row (the results reference it).
func seedRun(t *testing.T, tenantID uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := testDB.Pool.Exec(context.Background(),
		`INSERT INTO runs (id, tenant_id, name, snapshot, run_spec, graphene_namespace) VALUES ($1, $2, $3, '{}'::jsonb, '{}'::jsonb, 'ns')`,
		id, tenantID, "results-"+id.String()[:8])
	require.NoError(t, err)
	return id
}

func TestIntegrationResults(t *testing.T) {
	e := e2eServer(t)
	owner := e.person("dev@res.test", "Res")
	ten := e.tenant(owner, "Res")
	repo := repositories.NewResultRepo(testDB.TxDB)
	ctx := context.Background()
	platform := results.Platform{Class: "xl", Hardware: "fp-1", Calib: map[string]float64{"cpu_st": 100}, Origin: "provisioned", Provider: "yandex", Region: "ru-central1", Pack: "stroppy/x@0.1.0", Test: "x"}
	batch := []results.Value{
		{Measure: "tps", Value: 1200.5, Unit: "reqps", Better: "higher", Labels: map[string]string{"tx": "new_order"}},
		{Measure: "tpmc", Value: 90000, Unit: "tpmC", Better: "higher", Labels: map[string]string{}},
	}
	runA := seedRun(t, ten.ID)
	require.NoError(t, repo.Record(ctx, runA, platform, batch))
	// The batch again with new numbers: the same rows, overwritten.
	batch[0].Value = 1300
	require.NoError(t, repo.Record(ctx, runA, platform, batch))
	stored, err := repo.OfRun(ctx, runA)
	require.NoError(t, err)
	require.Len(t, stored, 2)
	byMeasure := map[string]results.Stored{}
	for _, st := range stored {
		byMeasure[st.Measure] = st
	}
	require.Equal(t, 1300.0, byMeasure["tps"].Value)
	require.Equal(t, 90000.0, byMeasure["tpmc"].Value)
	require.Equal(t, "fp-1", byMeasure["tps"].Hardware)
	require.Equal(t, "provisioned", byMeasure["tps"].Origin)
	require.Equal(t, "stroppy/x@0.1.0", byMeasure["tps"].Pack)

	// Two more runs of the same test make a comparable set.
	runB, runC := seedRun(t, ten.ID), seedRun(t, ten.ID)
	require.NoError(t, repo.Record(ctx, runB, platform, []results.Value{{Measure: "tps", Value: 900, Unit: "reqps", Better: "higher", Labels: map[string]string{"tx": "new_order"}}}))
	brought := platform
	brought.Origin = "brought"
	require.NoError(t, repo.Record(ctx, runC, brought, []results.Value{{Measure: "tps", Value: 5000, Unit: "reqps", Better: "higher", Labels: map[string]string{"tx": "new_order"}}}))
	q := results.Comparable{Measure: "tps", Test: "x", Pack: "stroppy/x@%", Labels: `{"tx":"new_order"}`}
	median, ok, err := repo.Median(ctx, q)
	require.NoError(t, err)
	require.True(t, ok)
	require.InDelta(t, 1100.0, median, 1) // mean of 900 and 1300
	best, ok, err := repo.Best(ctx, q, "higher")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 1300.0, best.Value) // brought hardware is left out
	latest, ok, err := repo.Latest(ctx, q)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 5000.0, latest.Value)
	none, ok, err := repo.Median(ctx, results.Comparable{Measure: "nope", Test: "x", Pack: "stroppy/x@%", Labels: `{}`})
	require.NoError(t, err)
	require.False(t, ok)
	require.Zero(t, none)
}

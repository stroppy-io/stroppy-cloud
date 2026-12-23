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
idempotent on (run, measure, labels), and the platform labels ride on
every row.
*/

// seedRun inserts a minimal run row (the results reference it).
func seedRun(t *testing.T, tenantID uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := testDB.Pool.Exec(context.Background(),
		`INSERT INTO runs (id, tenant_id, snapshot, run_spec, graphene_namespace) VALUES ($1, $2, '{}'::jsonb, '{}'::jsonb, 'ns')`,
		id, tenantID)
	require.NoError(t, err)
	return id
}

func TestIntegrationResults(t *testing.T) {
	e := e2eServer(t)
	owner := e.person("dev@res.test", "Res")
	ten := e.tenant(owner, "Res")
	repo := repositories.NewResultRepo(testDB.TxDB)
	ctx := context.Background()
	platform := results.Platform{Class: "xl", Hardware: "fp-1", Calib: map[string]float64{"cpu_st": 100}, Origin: "provisioned", Provider: "yandex", Region: "ru-central1", Test: "stroppy/x", Version: "0.1.0"}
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
	require.Equal(t, "stroppy/x", byMeasure["tps"].Test)
	require.Equal(t, "0.1.0", byMeasure["tps"].Version)
}

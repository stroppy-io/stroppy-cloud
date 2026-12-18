//go:build integration

package application

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The cloud refuses the machines of an admitted run for a quota: the run
// goes back to the queue, and once its pause is over its next attempt is
// another execution of the same run.
func TestE2ERunRefusedForQuotaReturnsToTheQueue(t *testing.T) {
	t.Parallel()

	e, base, tok, slug, profileID := failingPackFixture(t)
	const quota = "vpc.externalAddresses.count"
	e.graphene.mu.Lock()
	e.graphene.refusedQuota = quota
	e.graphene.mu.Unlock()

	var receipt struct {
		ID uuid.UUID `json:"id"`
	}

	before := time.Now()
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/x@v0/0.1.0/x", "inputs": map[string]int{"warehouses": 3}, "provider_profile_id": profileID, "bind": fixtureBind(),
	}, tok), http.StatusCreated, &receipt)

	repo := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx)
	var queued run.Run
	var err error
	eventually(t, 30*time.Second, func() bool {
		e.app.services.Projector.Tick(e.ctx)
		queued, err = repo.ByID(e.ctx, receipt.ID)
		return err == nil && queued.Queued() && queued.QuotaRefusals == 1
	})
	require.NoError(t, err, "the refused run did not return to the queue: %+v", queued)

	require.Equal(t, run.PhaseQueued, queued.Phase)
	require.Equal(t, run.WaitQuota, queued.Queue.WaitingFor)
	require.Equal(t, quota, queued.Queue.Quota)
	require.WithinDuration(t, before.Add(run.QuotaRequeuePause), queued.Queue.NotBefore, time.Minute)
	require.Nil(t, queued.StartedAt)
	require.Empty(t, queued.Result, "the refusal became the run's result")

	// The next attempt is another execution, and the failed one left no
	// trace the next would collide with.
	require.NotEmpty(t, queued.GrapheneRunID, "the next attempt has no execution of its own")
	require.NotEqual(t, receipt.ID.String(), queued.GrapheneRunID)
	require.Zero(t, queued.LastEventID, "the failed execution's projection survived")
	var events int
	require.NoError(t, e.app.infra.Postgres.TxDB.QueryRow(e.ctx,
		"SELECT count(*) FROM run_events WHERE run_id = $1", receipt.ID).Scan(&events))
	require.Zero(t, events, "the failed execution's events survived")

	var view runView
	e.want(e.req(http.MethodGet, base+"/runs/"+receipt.ID.String(), nil, tok), http.StatusOK, &view)
	require.Equal(t, "pending", view.Status)
	require.Equal(t, "quota", view.Queue.WaitingFor)

	// The pause is over (time moved by hand): the queue takes the run
	// again, under the id of its next attempt.
	e.graphene.mu.Lock()
	e.graphene.refusedQuota = ""
	e.graphene.mu.Unlock()

	_, err = e.app.infra.Postgres.TxDB.Exec(e.ctx,
		"UPDATE runs SET queue = jsonb_set(queue, '{not_before}', to_jsonb(now() - interval '1 minute')) WHERE id = $1", receipt.ID)
	require.NoError(t, err)

	require.Equal(t, "failed", finishRunWithin(t, e, base, tok, receipt.ID.String(), 30*time.Second).Status)

	final, err := repo.ByID(e.ctx, receipt.ID)
	require.NoError(t, err)
	require.Equal(t, run.StatusFailed, final.Status)
	require.Equal(t, 1, final.QuotaRefusals, "the second attempt counts as a refusal")
	require.Equal(t, queued.GrapheneRunID, final.GrapheneRunID, "the second attempt did not run under its own id")
	require.Positive(t, final.LastEventID)

	var result spec.PackResult
	require.NoError(t, json.Unmarshal(final.Result, &result))
	require.NotNil(t, result.Failure, "the second attempt left no result")
	require.Equal(t, "broken", result.Failure.Key, "the second attempt did not run the test")
}

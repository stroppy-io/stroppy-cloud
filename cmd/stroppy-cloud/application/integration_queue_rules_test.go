//go:build integration

package application

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// queueView is the queue part of the tenant's settings.
type queueView struct {
	Queue struct {
		Paused            bool   `json:"paused"`
		PauseReason       string `json:"pause_reason"`
		SpareMachines     int    `json:"spare_machines"`
		CreatingAtOnce    int    `json:"creating_at_once"`
		StopAfterFailures int    `json:"stop_after_failures"`
		AtOnce            []struct {
			System string `json:"system"`
			Runs   int    `json:"runs"`
		} `json:"at_once"`
	} `json:"queue"`
}

// Runs that fail in a row pause the queue; a launch then waits until
// somebody lets the queue go on, and old failures do not count again.
func TestE2EQueueStopsAfterFailures(t *testing.T) {
	t.Parallel()

	e, base, tok, slug, profileID := failingPackFixture(t)
	patch := func(queue map[string]any) queueView {
		var saved queueView
		e.want(e.req(http.MethodPatch, base+"/settings", map[string]any{"queue": queue}, tok), http.StatusOK, &saved)

		return saved
	}
	launch := func() string {
		var receipt struct {
			ID uuid.UUID `json:"id"`
		}
		e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
			"test": slug + "/x@0.1.0", "inputs": map[string]int{"warehouses": 3}, "provider_profile_id": profileID, "bind": fixtureBind(),
		}, tok), http.StatusCreated, &receipt)

		return receipt.ID.String()
	}
	view := func(id string) runView {
		var r runView
		e.want(e.req(http.MethodGet, base+"/runs/"+id, nil, tok), http.StatusOK, &r)

		return r
	}

	require.Equal(t, 1, patch(map[string]any{"stop_after_failures": 1}).Queue.StopAfterFailures)

	// The instant Graphene of the tests ends a run before the moment it was
	// launched; the count starts earlier still, as it does with a real one.
	_, err := e.app.infra.Postgres.TxDB.Exec(e.ctx, "UPDATE tenant_settings SET queue_counts_from = now() - interval '1 hour'")
	require.NoError(t, err)

	require.Equal(t, "failed", finishRunWithin(t, e, base, tok, launch(), 30*time.Second).Status)

	waiting := launch()
	require.Equal(t, "failures", view(waiting).Queue.WaitingFor)

	var stopped queueView
	e.want(e.req(http.MethodGet, base+"/settings", nil, tok), http.StatusOK, &stopped)
	require.True(t, stopped.Queue.Paused)
	require.Equal(t, "failures", stopped.Queue.PauseReason)

	// The queue goes on by itself once resumed: the failure before the pause
	// is not counted a second time.
	require.False(t, patch(map[string]any{"paused": false}).Queue.Paused)
	require.Equal(t, "failed", finishRunWithin(t, e, base, tok, waiting, 30*time.Second).Status)

	paused := patch(map[string]any{"paused": true, "stop_after_failures": 0})
	require.Equal(t, "user", paused.Queue.PauseReason)
	require.Equal(t, "paused", view(launch()).Queue.WaitingFor)
}

func TestE2EQueueRules(t *testing.T) {
	t.Parallel()

	e := e2eServer(t)
	owner := e.person(slug("owner")+"@example.com", "Owner")
	tn := e.tenant(owner, "Queue")
	tok, base := e.token(owner, tn), "/api/v1/t/"+tn.Slug

	var st queueView
	e.want(e.req(http.MethodGet, base+"/settings", nil, tok), http.StatusOK, &st)
	require.False(t, st.Queue.Paused)
	require.Zero(t, st.Queue.SpareMachines)
	require.Zero(t, st.Queue.CreatingAtOnce)
	require.Empty(t, st.Queue.AtOnce)

	limit := func(system string) map[string]any { return map[string]any{"system": system, "runs": 1} }
	rules := map[string]any{"spare_machines": 5, "creating_at_once": 40, "at_once": []any{limit("YDB")}}
	e.want(e.req(http.MethodPatch, base+"/settings", map[string]any{"queue": rules}, tok), http.StatusOK, &st)
	require.Equal(t, 5, st.Queue.SpareMachines)
	require.Equal(t, 40, st.Queue.CreatingAtOnce)
	require.Len(t, st.Queue.AtOnce, 1)
	require.Equal(t, "YDB", st.Queue.AtOnce[0].System)

	// Other settings leave the rules alone; an empty list takes the limits away.
	e.want(e.req(http.MethodPatch, base+"/settings", map[string]any{"run_retention_days": 30}, tok), http.StatusOK, &st)
	require.Len(t, st.Queue.AtOnce, 1)

	twice := map[string]any{"at_once": []any{limit("YDB"), limit("ydb")}}
	e.problem(e.req(http.MethodPatch, base+"/settings", map[string]any{"queue": twice}, tok), http.StatusUnprocessableEntity, "invalid")

	st = queueView{}
	e.want(e.req(http.MethodPatch, base+"/settings", map[string]any{"queue": map[string]any{"at_once": []any{}}}, tok), http.StatusOK, &st)
	require.Empty(t, st.Queue.AtOnce)
}

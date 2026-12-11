//go:build integration

package application

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/paging"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
)

// A list asked for its largest page is not cut back to the first one. A
// handler asks the store for one row more than the page to learn whether a
// next page exists; on 2026-12-11 the store took that one row past the
// largest page for a broken request and answered with the default page of
// 50 and "no more", so a client asking for 200 runs saw the last 50 only.
func TestRunListAtItsLargestPage(t *testing.T) {
	t.Parallel()

	e := packIntegrationServer(t)
	owner := e.person("owner@largest-page.test", "Owner")
	tn := e.tenant(owner, "Largest page tenant")
	tok := e.token(owner, tn)
	base := "/api/v1/t/" + tn.Slug
	infra := e.app.infra.Postgres
	repo := repositories.NewRunRepo(infra.TxDB, infra.Tx)
	profile := mustUUID(t, e.yandexProfile(tok, tn.Slug))

	at := time.Now().Add(-time.Hour)
	for i := range paging.Largest + 1 {
		entry := run.Run{
			ID: uuid.New(), TenantID: tn.ID, GrapheneNamespace: tn.GrapheneNamespace,
			Name: fmt.Sprintf("run %03d", i), Status: run.StatusPending, Phase: run.PhaseQueued, Trigger: run.TriggerAPI,
			CreatedAt: at,
			Snapshot:  run.Snapshot{ProviderProfile: run.Ref{ID: profile}},
			Summary:   run.Summary{ProviderKind: "yandex"},
		}
		require.NoError(t, repo.Insert(t.Context(), entry, ""))

		finished := at.Add(time.Second)
		require.NoError(t, repo.SetStatus(t.Context(), entry.ID, run.StatusCompleted, run.PhaseDone, "", &at, &finished))
		at = finished
	}

	type page struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
		Meta struct {
			HasMore    bool    `json:"has_more"`
			NextCursor *string `json:"next_cursor"`
		} `json:"meta"`
	}
	var first page
	e.want(e.req(http.MethodGet, base+"/runs?limit=200", nil, tok), http.StatusOK, &first)
	require.Len(t, first.Data, paging.Largest)
	require.True(t, first.Meta.HasMore, "one run is past the largest page")
	require.NotNil(t, first.Meta.NextCursor)
	require.Equal(t, "200", *first.Meta.NextCursor)

	var second page
	e.want(e.req(http.MethodGet, base+"/runs?limit=200&cursor=200", nil, tok), http.StatusOK, &second)
	require.Len(t, second.Data, 1)
	require.False(t, second.Meta.HasMore)
}

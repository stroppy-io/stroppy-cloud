//go:build integration

package application

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/share"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
)

func TestLegacySuiteShareIsNotServed(t *testing.T) {
	t.Parallel()

	e := e2eServer(t)
	actor := e.person(slug("suite-share-owner")+"@example.com", "Owner")
	tenant := e.tenant(actor, "Suite archive")
	id, target := uuid.New(), uuid.New()
	token := "archived-" + id.String()
	repo := repositories.NewShareRepo(e.app.infra.Postgres.TxDB)
	require.NoError(t, repo.Insert(t.Context(), share.Share{
		ID: id, TenantID: tenant.ID, Token: token, Kind: share.Kind("suite_run"),
		TargetID: &target, Scope: share.ScopeOverview, CapturedAt: time.Now(),
	}))

	base := "/api/v1/t/" + tenant.Slug + "/shares"
	tenantToken := e.token(actor, tenant)
	var list struct{ Data []struct{ ID uuid.UUID } }
	e.want(e.req(http.MethodGet, base, nil, tenantToken), http.StatusOK, &list)
	require.Empty(t, list.Data)
	e.problem(e.req(http.MethodGet, base+"/"+id.String(), nil, tenantToken), http.StatusNotFound, "not_found")
	e.problem(e.req(http.MethodGet, "/api/v1/public/share/"+token, nil, ""), http.StatusNotFound, "not_found")
}

// launchWithTPS launches the test; its pipeline measures tps.
func finishRun(t *testing.T, e *e2e, base, tok, id string) runView {
	t.Helper()
	return finishRunWithin(t, e, base, tok, id, 10*time.Second)
}

// finishRunWithin waits for a launched run to be projected to its end for
// up to a duration: a heavy topology (a three-datacenter mirror) under the
// race detector and the whole suite's load needs more than ten seconds.
func finishRunWithin(t *testing.T, e *e2e, base, tok, id string, within time.Duration) runView {
	t.Helper()
	var r runView
	eventually(t, within, func() bool {
		e.app.services.Runs.AdmitQueued(e.ctx)
		e.app.services.Projector.Tick(e.ctx)
		e.want(e.req(http.MethodGet, base+"/runs/"+id, nil, tok), http.StatusOK, &r)
		return r.Status == "completed" || r.Status == "failed" || r.Status == "cancelled"
	})
	return r
}

// A tenant's dashboard counts its runs; a deleted tenant's shares stop.
func TestE2EDashboardAndShares(t *testing.T) {
	e := packIntegrationServer(t)
	owner := e.person("owner@dashboard.test", "Owner")
	tn := e.tenant(owner, "Dashboard tenant")
	tok := e.token(owner, tn)
	base := "/api/v1/t/" + tn.Slug
	infra := e.app.infra.Postgres
	repo := repositories.NewRunRepo(infra.TxDB, infra.Tx)
	profile := mustUUID(t, e.yandexProfile(tok, tn.Slug))
	started := time.Now().Add(-time.Minute)
	store := func(name string) uuid.UUID {
		t.Helper()

		entry := run.Run{
			ID: uuid.New(), TenantID: tn.ID, GrapheneNamespace: tn.GrapheneNamespace,
			Name: name, Status: run.StatusPending, Phase: run.PhaseQueued, Trigger: run.TriggerAPI,
			CreatedAt: started,
			Snapshot:  run.Snapshot{ProviderProfile: run.Ref{ID: profile}},
			Summary:   run.Summary{ProviderKind: "yandex"},
		}
		finished := started.Add(time.Second)
		require.NoError(t, repo.Insert(t.Context(), entry, ""))
		require.NoError(t, repo.SetStatus(t.Context(), entry.ID, run.StatusCompleted, run.PhaseDone, "", &started, &finished))
		started = finished

		return entry.ID
	}
	a := store("base").String()
	store("candidate")
	store("rerun")

	t.Run("dashboard aggregates the tenant", func(t *testing.T) {
		var d struct {
			RunCounts struct {
				Total     int `json:"total"`
				Completed int `json:"completed"`
			} `json:"run_counts"`
			SuccessRate float64          `json:"success_rate"`
			RecentRuns  []map[string]any `json:"recent_runs"`
			Providers   []map[string]any `json:"providers"`
		}
		e.want(e.req(http.MethodGet, base+"/dashboard", nil, tok), http.StatusOK, &d)
		if d.RunCounts.Total != 3 || d.RunCounts.Completed != 3 || d.SuccessRate != 100 || len(d.RecentRuns) != 3 || len(d.Providers) != 1 {
			t.Fatalf("dashboard %+v", d)
		}
	})

	t.Run("a deleted tenant's share links stop", func(t *testing.T) {
		var sh struct {
			Token string `json:"token"`
		}
		e.want(e.req(http.MethodPost, base+"/runs/"+a+":share", map[string]any{}, tok), http.StatusCreated, &sh)
		e.want(e.req(http.MethodGet, "/api/v1/public/share/"+sh.Token, nil, ""), http.StatusOK, nil)
		if r := e.req(http.MethodDelete, "/api/v1/tenants/"+tn.Slug, nil, tok); r.Status != http.StatusNoContent {
			t.Fatalf("delete tenant %d %s", r.Status, r.Body)
		}
		if r := e.req(http.MethodGet, "/api/v1/public/share/"+sh.Token, nil, ""); r.Status == http.StatusOK {
			t.Fatalf("deleted tenant's share still opens: %d", r.Status)
		}
	})
}

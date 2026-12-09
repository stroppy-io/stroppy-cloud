//go:build integration

package application

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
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

func TestE2EShareRating(t *testing.T) {
	e := packIntegrationServer(t)
	owner := e.person("owner@public-rating.test", "Owner")
	tn := e.tenant(owner, "Rated tenant")
	tok := e.token(owner, tn)
	base := "/api/v1/t/" + tn.Slug
	infra := e.app.infra.Postgres
	repo := repositories.NewRunRepo(infra.TxDB, infra.Tx)
	profile := mustUUID(t, e.yandexProfile(tok, tn.Slug))
	started := time.Now().Add(-time.Minute)
	store := func(name string, tps float64, global bool) uuid.UUID {
		t.Helper()

		entry := run.Run{
			ID: uuid.New(), TenantID: tn.ID, GrapheneNamespace: tn.GrapheneNamespace,
			Name: name, Status: run.StatusPending, Phase: run.PhaseQueued, Trigger: run.TriggerAPI,
			RatingTenant: true, RatingGlobal: global, CreatedAt: started,
			Snapshot: run.Snapshot{
				ProviderProfile: run.Ref{ID: profile},
				Database:        library.DatabaseSpec{Kind: "postgres", Version: "17"},
				Workload:        library.WorkloadSpec{Protocol: "pg", Segments: []json.RawMessage{json.RawMessage(`{"workload":{"script":"tpcc/tx","scale_factor":1}}`)}},
				Machines:        []run.MachineSnapshot{{Role: "db", Size: "S", CPU: 4, MemoryGB: 16, InstanceType: "standard-v3", DiskType: "network-ssd"}},
			},
			Summary: run.Summary{DBKind: "postgres", DBVersion: "17", ProviderKind: "yandex", Headline: map[string]float64{"tps": tps, "latency_p95_ms": 2000 - tps}},
		}
		finished := started.Add(time.Second)
		require.NoError(t, repo.Insert(t.Context(), entry, ""))
		require.NoError(t, repo.SetStatus(t.Context(), entry.ID, run.StatusCompleted, run.PhaseDone, "", &started, &finished))
		started = finished

		return entry.ID
	}
	a := store("base", 1000, true).String()
	b := store("candidate", 1100, false).String()

	t.Run("rating: tenant and public, by scenario and hardware", func(t *testing.T) {
		var page struct {
			Metric struct {
				Key string `json:"key"`
			} `json:"metric"`
			Scenarios []string `json:"scenarios"`
			Hardware  []struct {
				Key string `json:"key"`
			} `json:"hardware"`
			Data []struct {
				Rank        int     `json:"rank"`
				Value       float64 `json:"value"`
				Median      float64 `json:"median"`
				Runs        int     `json:"runs"`
				RunAt       string  `json:"run_at"`
				LastRunAt   string  `json:"last_run_at"`
				RunID       string  `json:"run_id"`
				Scenario    string  `json:"scenario"`
				ScaleFactor float64 `json:"scale_factor"`
				Hardware    struct {
					Key string `json:"key"`
				} `json:"hardware"`
				TenantName string `json:"tenant_name"`
				ShareToken string `json:"share_token"`
			} `json:"data"`
		}
		// Both runs are one configuration: one row, its latest run.
		e.want(e.req(http.MethodGet, base+"/rating?metric=tps", nil, tok), http.StatusOK, &page)
		// The fixture's one segment sets scale_factor 1.
		if len(page.Data) != 1 || page.Data[0].RunID != b || page.Data[0].Rank != 1 || page.Data[0].ScaleFactor != 1 || len(page.Scenarios) != 1 || len(page.Hardware) != 1 {
			t.Fatalf("tenant rating %+v", page)
		}
		e.want(e.req(http.MethodGet, base+"/rating?metric=latency_p95_ms", nil, tok), http.StatusOK, &page)
		if page.Data[0].RunID != b {
			t.Fatalf("lower-is-better rating %+v", page)
		}
		e.want(e.req(http.MethodGet, base+"/rating?metric=tps&scenario="+page.Data[0].Scenario+"&hardware="+page.Data[0].Hardware.Key, nil, tok), http.StatusOK, &page)
		if len(page.Data) != 1 {
			t.Fatalf("scenario and hardware filter %+v", page)
		}
		e.want(e.req(http.MethodGet, base+"/rating?metric=tps&scenario=nope", nil, tok), http.StatusOK, &page)
		if len(page.Data) != 0 {
			t.Fatalf("unknown scenario keeps rows %+v", page)
		}
		e.problem(e.req(http.MethodGet, base+"/rating?metric=node_cpu_usage", nil, tok), http.StatusUnprocessableEntity, "invalid")
		// Public: only the opted-in run, named by the tenant's public name, linked to its share.
		e.want(e.req(http.MethodPatch, "/api/v1/tenants/"+tn.Slug, map[string]any{"public_name": "ACME Labs"}, tok), http.StatusOK, nil)
		var sh struct {
			Token string `json:"token"`
		}
		e.want(e.req(http.MethodPost, base+"/runs/"+a+":share", map[string]any{}, tok), http.StatusCreated, &sh)
		// The global rating spans tenants (other tests opt runs in too):
		// ours is there with its public name and share link, the
		// non-opted-in candidate is not and, though newer, does not hide it.
		e.want(e.req(http.MethodGet, "/api/v1/public/rating?metric=tps&period=7d", nil, ""), http.StatusOK, &page)
		found := false
		for _, d := range page.Data {
			if d.RunID == b {
				t.Fatalf("non-opted-in run in public rating %+v", d)
			}
			if d.RunID == a {
				found = d.TenantName == "ACME Labs" && d.ShareToken == sh.Token
			}
		}
		if !found {
			t.Fatalf("public rating %+v", page)
		}
		// A third, weaker run of the configuration joins the two in the
		// tenant rating (1000 and 1100): one row, the best of them, linked
		// to that run, the median beside it.
		store("rerun", 900, false)
		e.want(e.req(http.MethodGet, base+"/rating?metric=tps", nil, tok), http.StatusOK, &page)
		if len(page.Data) != 1 || page.Data[0].RunID != b || page.Data[0].Value != 1100 || page.Data[0].Median != 1000 || page.Data[0].Runs != 3 {
			t.Fatalf("median of the configuration %+v", page)
		}
		// The linked run is the median's; the date is the configuration's
		// latest (the simulated runs finish within one second).
		if page.Data[0].LastRunAt == "" || page.Data[0].LastRunAt < page.Data[0].RunAt {
			t.Fatalf("last run %q is before the median's run %q", page.Data[0].LastRunAt, page.Data[0].RunAt)
		}
	})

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

	t.Run("a deleted tenant leaves the public rating and its links stop", func(t *testing.T) {
		var sh struct {
			Token string `json:"token"`
		}
		e.want(e.req(http.MethodPost, base+"/runs/"+a+":share", map[string]any{}, tok), http.StatusCreated, &sh)
		e.want(e.req(http.MethodGet, "/api/v1/public/share/"+sh.Token, nil, ""), http.StatusOK, nil)
		if r := e.req(http.MethodDelete, "/api/v1/tenants/"+tn.Slug, nil, tok); r.Status != http.StatusNoContent {
			t.Fatalf("delete tenant %d %s", r.Status, r.Body)
		}
		var page struct {
			Data []struct {
				RunID string `json:"run_id"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/public/rating?metric=tps&period=7d", nil, ""), http.StatusOK, &page)
		for _, d := range page.Data {
			if d.RunID == a {
				t.Fatalf("deleted tenant's run still in the public rating")
			}
		}
		if r := e.req(http.MethodGet, "/api/v1/public/share/"+sh.Token, nil, ""); r.Status == http.StatusOK {
			t.Fatalf("deleted tenant's share still opens: %d", r.Status)
		}
	})
}

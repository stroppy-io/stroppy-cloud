//go:build integration

package application

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// launchWithTPS launches the test; its pipeline measures tps.
func launchWithTPS(t *testing.T, e *e2e, base, testID, tok string, tps float64, body map[string]any, dst *runView) {
	t.Helper()
	e.graphene.withTPS(tps)
	defer e.graphene.withTPS(0)
	e.want(e.req(http.MethodPost, base+"/tests/"+testID+":launch", body, tok), http.StatusCreated, dst)
}

// finishRun waits for a launched run to be projected to its end: ten
// seconds, enough for a pipeline on the test stand.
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

func TestE2EShareCompareRating(t *testing.T) {
	e := e2eServer(t)
	base, tok, testID, tn := runFixture(t, e)

	var a, b, c runView
	launchWithTPS(t, e, base, testID, tok, 1000, map[string]any{"name": "base", "rating": map[string]any{"global": true}}, &a)
	launchWithTPS(t, e, base, testID, tok, 1100, map[string]any{"name": "candidate"}, &b)
	a, b = finishRun(t, e, base, tok, a.ID), finishRun(t, e, base, tok, b.ID)
	if a.Status != "completed" || b.Status != "completed" {
		t.Fatalf("runs %s %s", a.Status, b.Status)
	}

	t.Run("compare: verdicts and spec diff", func(t *testing.T) {
		var cmp struct {
			BaselineRunID string `json:"baseline_run_id"`
			Columns       []struct {
				RunID   string `json:"run_id"`
				Verdict struct {
					Better int `json:"better"`
					Worse  int `json:"worse"`
				} `json:"verdict"`
			} `json:"columns"`
			Metrics []struct {
				Key   string `json:"key"`
				Cells []struct {
					RunID   string  `json:"run_id"`
					Verdict string  `json:"verdict"`
					DiffPct float64 `json:"diff_pct"`
				} `json:"cells"`
			} `json:"metrics"`
			SpecDiff map[string]struct {
				Changes []map[string]any `json:"changes"`
			} `json:"spec_diff"`
		}
		e.want(e.req(http.MethodPost, base+"/compare", map[string]any{"run_ids": []string{a.ID, b.ID}}, tok), http.StatusOK, &cmp)
		if cmp.BaselineRunID != a.ID || cmp.Columns[1].Verdict.Better < 2 || cmp.Columns[1].Verdict.Worse != 0 {
			t.Fatalf("compare %+v", cmp)
		}
		var tps, lat string
		for _, m := range cmp.Metrics {
			if m.Key == "tps" {
				tps = m.Cells[1].Verdict
			}
			if m.Key == "latency_p95_ms" {
				lat = m.Cells[1].Verdict
			}
		}
		if tps != "better" || lat != "better" {
			t.Fatalf("verdicts tps=%s latency=%s", tps, lat)
		}
		// Both runs are the same launch: nothing in their specs differs, and
		// the page reads no section for them.
		require.Empty(t, cmp.SpecDiff, "identical launches have no spec differences")
		e.problem(e.req(http.MethodPost, base+"/compare", map[string]any{"run_ids": []string{a.ID}}, tok), http.StatusUnprocessableEntity, "invalid")
	})

	var share struct {
		ID     string `json:"id"`
		Token  string `json:"token"`
		URL    string `json:"url"`
		Active bool   `json:"active"`
		Scope  string `json:"scope"`
		Target struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		} `json:"target"`
	}
	t.Run("share a run, read it anonymously, configs scope masks secrets", func(t *testing.T) {
		e.want(e.req(http.MethodPost, base+"/runs/"+a.ID+":share", map[string]any{"ttl": "24h", "scope": "configs", "title": "pg tpcc report"}, tok), http.StatusCreated, &share)
		if !share.Active || share.Target.Kind != "run" || share.Target.ID != a.ID || !strings.HasSuffix(share.URL, "/s/"+share.Token) {
			t.Fatalf("share %+v", share)
		}
		var snap struct {
			Kind       string `json:"kind"`
			Scope      string `json:"scope"`
			Title      string `json:"title"`
			TenantName string `json:"tenant_name"`
			Run        struct {
				Name     string                                `json:"name"`
				Status   string                                `json:"status"`
				Summary  struct{ Headline map[string]float64 } `json:"summary"`
				Timeline []map[string]any                      `json:"timeline"`
				Machines []map[string]any                      `json:"machines"`
				Configs  map[string]map[string]string          `json:"configs"`
				Database struct {
					Kind string `json:"kind"`
				} `json:"database"`
			} `json:"run"`
		}
		r := e.req(http.MethodGet, "/api/v1/public/share/"+share.Token, nil, "")
		e.want(r, http.StatusOK, &snap)
		if snap.Kind != "run" || snap.Scope != "configs" || snap.Run.Status != "completed" || snap.Run.Summary.Headline["tps"] != 1000 || len(snap.Run.Timeline) < 3 || len(snap.Run.Machines) != 2 {
			t.Fatalf("snapshot %+v", snap)
		}
		conf := snap.Run.Configs["db"]["cfg.postgresql.conf@17"]
		if !strings.Contains(conf, "shared_buffers") {
			t.Fatalf("configs %+v", snap.Run.Configs)
		}
		if body := string(r.Body); strings.Contains(body, "stroppy_postgres") || strings.Contains(body, "run_spec") || strings.Contains(body, "credentials") {
			t.Fatalf("snapshot leaks: %s", body[:300])
		}
		var runView struct {
			Shares []struct {
				ID string `json:"id"`
			} `json:"shares"`
		}
		e.want(e.req(http.MethodGet, base+"/runs/"+a.ID, nil, tok), http.StatusOK, &runView)
		if len(runView.Shares) != 1 || runView.Shares[0].ID != share.ID {
			t.Fatalf("run shares %+v", runView.Shares)
		}
		if r := e.req(http.MethodGet, "/api/v1/public/share/"+share.Token+"/export?format=md", nil, ""); r.Status != http.StatusOK || !strings.Contains(string(r.Body), "# pg tpcc report") {
			t.Fatalf("export %d %s", r.Status, r.Body)
		}
	})

	t.Run("share lifecycle: patch, rebuild, list, revoke", func(t *testing.T) {
		var got struct {
			Scope     string  `json:"scope"`
			ExpiresAt *string `json:"expires_at"`
			ViewCount int     `json:"view_count"`
		}
		e.want(e.req(http.MethodPatch, base+"/shares/"+share.ID, map[string]any{"scope": "overview", "ttl": ""}, tok), http.StatusOK, &got)
		if got.Scope != "overview" || got.ExpiresAt != nil || got.ViewCount != 2 {
			t.Fatalf("patched %+v", got)
		}
		e.want(e.req(http.MethodPost, base+"/shares/"+share.ID+":rebuild", nil, tok), http.StatusOK, nil)
		var list struct {
			Data []map[string]any `json:"data"`
		}
		e.want(e.req(http.MethodGet, base+"/shares?target_kind=run&active=true", nil, tok), http.StatusOK, &list)
		if len(list.Data) != 1 {
			t.Fatalf("list %+v", list)
		}
		e.problem(e.req(http.MethodGet, "/api/v1/public/share/"+share.Token+"/metrics", nil, ""), http.StatusForbidden, "forbidden")
		e.want(e.req(http.MethodDelete, base+"/shares/"+share.ID, nil, tok), http.StatusNoContent, nil)
		e.problem(e.req(http.MethodGet, "/api/v1/public/share/"+share.Token, nil, ""), http.StatusNotFound, "not_found")
		e.problem(e.req(http.MethodDelete, base+"/shares/"+share.ID, nil, tok), http.StatusConflict, "conflict")
	})

	t.Run("comparison share carries both runs", func(t *testing.T) {
		var cs struct {
			Token  string `json:"token"`
			Target struct {
				Kind   string   `json:"kind"`
				RunIds []string `json:"run_ids"`
			} `json:"target"`
		}
		e.want(e.req(http.MethodPost, base+"/compare:share", map[string]any{"run_ids": []string{a.ID, b.ID}, "title": "a vs b"}, tok), http.StatusCreated, &cs)
		if cs.Target.Kind != "comparison" || len(cs.Target.RunIds) != 2 {
			t.Fatalf("comparison share %+v", cs)
		}
		var snap struct {
			Comparison struct {
				Columns []map[string]any `json:"columns"`
			} `json:"comparison"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/public/share/"+cs.Token, nil, ""), http.StatusOK, &snap)
		if len(snap.Comparison.Columns) != 2 {
			t.Fatalf("snapshot %+v", snap)
		}
	})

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
		if len(page.Data) != 1 || page.Data[0].RunID != b.ID || page.Data[0].Rank != 1 || page.Data[0].ScaleFactor != 1 || len(page.Scenarios) != 1 || len(page.Hardware) != 1 {
			t.Fatalf("tenant rating %+v", page)
		}
		e.want(e.req(http.MethodGet, base+"/rating?metric=latency_p95_ms", nil, tok), http.StatusOK, &page)
		if page.Data[0].RunID != b.ID {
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
		e.want(e.req(http.MethodPost, base+"/runs/"+a.ID+":share", map[string]any{}, tok), http.StatusCreated, &sh)
		// The global rating spans tenants (other tests opt runs in too):
		// ours is there with its public name and share link, the
		// non-opted-in candidate is not and, though newer, does not hide it.
		e.want(e.req(http.MethodGet, "/api/v1/public/rating?metric=tps&period=7d", nil, ""), http.StatusOK, &page)
		found := false
		for _, d := range page.Data {
			if d.RunID == b.ID {
				t.Fatalf("non-opted-in run in public rating %+v", d)
			}
			if d.RunID == a.ID {
				found = d.TenantName == "ACME Labs" && d.ShareToken == sh.Token
			}
		}
		if !found {
			t.Fatalf("public rating %+v", page)
		}
		// A third, weaker run of the configuration joins the two in the
		// tenant rating (1000 and 1100): one row, the best of them, linked
		// to that run, the median beside it.
		launchWithTPS(t, e, base, testID, tok, 900, map[string]any{"name": "rerun"}, &c)
		if c = finishRun(t, e, base, tok, c.ID); c.Status != "completed" {
			t.Fatalf("rerun %s", c.Status)
		}
		e.want(e.req(http.MethodGet, base+"/rating?metric=tps", nil, tok), http.StatusOK, &page)
		if len(page.Data) != 1 || page.Data[0].RunID != b.ID || page.Data[0].Value != 1100 || page.Data[0].Median != 1000 || page.Data[0].Runs != 3 {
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
			TopResults  []map[string]any `json:"top_results"`
			Providers   []map[string]any `json:"providers"`
		}
		e.want(e.req(http.MethodGet, base+"/dashboard", nil, tok), http.StatusOK, &d)
		if d.RunCounts.Total != 3 || d.RunCounts.Completed != 3 || d.SuccessRate != 100 || len(d.RecentRuns) != 3 || len(d.TopResults) != 1 || len(d.Providers) != 1 {
			t.Fatalf("dashboard %+v", d)
		}
	})

	t.Run("a deleted tenant leaves the public rating and its links stop", func(t *testing.T) {
		var sh struct {
			Token string `json:"token"`
		}
		e.want(e.req(http.MethodPost, base+"/runs/"+a.ID+":share", map[string]any{}, tok), http.StatusCreated, &sh)
		e.want(e.req(http.MethodGet, "/api/v1/public/share/"+sh.Token, nil, ""), http.StatusOK, nil)
		// The fixture keeps its stands; a tenant with kept stands is not deleted.
		for _, id := range []string{a.ID, b.ID, c.ID} {
			_ = e.req(http.MethodPost, base+"/runs/"+id+":keep-release", nil, tok)
		}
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
			if d.RunID == a.ID {
				t.Fatalf("deleted tenant's run still in the public rating")
			}
		}
		if r := e.req(http.MethodGet, "/api/v1/public/share/"+sh.Token, nil, ""); r.Status == http.StatusOK {
			t.Fatalf("deleted tenant's share still opens: %d", r.Status)
		}
	})
}

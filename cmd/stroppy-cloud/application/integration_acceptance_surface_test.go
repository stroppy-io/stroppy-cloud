//go:build integration

package application

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestE2EIdentityHTTP(t *testing.T) {
	suffix := slug("identity")
	ownerEmail := "root@example.com"
	guestEmail := suffix + "@example.com"
	e := e2eServerWith(t, e2eOptions{DevUsers: []string{"owner=" + ownerEmail, "guest=" + guestEmail}})
	var public struct {
		Databases []struct {
			Kind, Title          string
			Versions, Topologies []string
		}
		Providers []string
	}
	e.want(e.req(http.MethodGet, "/api/v1/public/catalog", nil, ""), http.StatusOK, &public)
	if len(public.Databases) != len(e.app.services.Catalog.Databases) || len(public.Providers) != len(e.app.services.Catalog.Providers) {
		t.Fatal("public catalog omitted entries")
	}
	for i, d := range e.app.services.Catalog.Databases {
		p := public.Databases[i]
		if p.Kind != string(d.Kind) || p.Title != d.Title || len(p.Versions) != len(d.Versions) || len(p.Topologies) != len(d.Topologies) {
			t.Fatalf("public catalog identity mismatch for %s", d.Kind)
		}
		for j, v := range d.Versions {
			if p.Versions[j] != v.Version {
				t.Fatal("public version mismatch")
			}
		}
		for j, v := range d.Topologies {
			if p.Topologies[j] != v.ID {
				t.Fatal("public topology mismatch")
			}
		}
	}
	e.want(e.req(http.MethodGet, "/api/v1/tenants/suggest-name", nil, "owner"), http.StatusOK, nil)
	e.want(e.req(http.MethodGet, "/api/v1/me", nil, "guest"), http.StatusOK, nil)
	for _, action := range []string{"accept", "decline"} {
		var tn struct{ ID, Slug string }
		e.want(e.req(http.MethodPost, "/api/v1/tenants", map[string]any{"name": suffix + action}, "owner"), http.StatusCreated, &tn)
		var invite struct{ ID string }
		e.want(e.req(http.MethodPost, "/api/v1/tenants/"+tn.Slug+"/invites", map[string]any{"email": guestEmail, "role": "viewer"}, "owner"), http.StatusCreated, &invite)
		var invitations struct{ Data []map[string]any }
		e.want(e.req(http.MethodGet, "/api/v1/me/invites", nil, "guest"), http.StatusOK, &invitations)
		if len(invitations.Data) == 0 {
			t.Fatal("invite absent")
		}
		status := http.StatusOK
		if action == "decline" {
			status = http.StatusNoContent
		}
		e.want(e.req(http.MethodPost, "/api/v1/me/invites/"+invite.ID+":"+action, nil, "guest"), status, nil)
		if action == "accept" {
			var token struct{ ID, Secret string }
			e.want(e.req(http.MethodPost, "/api/v1/me/tokens", map[string]any{"name": "personal", "tenant_id": tn.ID}, "guest"), http.StatusCreated, &token)
			if token.Secret == "" {
				t.Fatal("token not returned once")
			}
			e.want(e.req(http.MethodGet, "/api/v1/tenants/"+tn.Slug, nil, token.Secret), http.StatusOK, nil)
			e.problem(e.req(http.MethodDelete, "/api/v1/tenants/"+tn.Slug, nil, token.Secret), http.StatusForbidden, "forbidden")
		}
		e.want(e.req(http.MethodDelete, "/api/v1/admin/tenants/"+tn.Slug, nil, "owner"), http.StatusNoContent, nil)
	}
}

func TestE2ESharedMetrics(t *testing.T) {
	e, base, tok, payload := packageFaultFixture(t)
	const metric = "shared_fixture_value"
	var a, b runView
	for _, sample := range []struct {
		receipt *runView
		value   float64
	}{{&a, 1111}, {&b, 2222}} {
		e.want(e.req(http.MethodPost, base+"/runs", payload, tok), http.StatusCreated, sample.receipt)
		requireRecoveredPackage(t, e, base, tok, sample.receipt.ID)
		observed, ok := e.graphene.runOf(sample.receipt.ID)
		if !ok {
			t.Fatal("package workflow missing from Graphene")
		}
		loggedRun := &doorRun{id: sample.receipt.ID, namespace: observed.namespace, rec: observed.rec}
		signals := telemetry{logsURL: victoriaLogsURL, metricsURL: victoriaMetricsURL, namespace: loggedRun.namespace, r: loggedRun}
		signals.addPackageGauge(metric, func(time.Duration, int) float64 { return sample.value }, "service.name", "stroppy")
		if err := signals.send(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	var sh struct{ ID, Token string }
	e.want(e.req(http.MethodPost, base+"/runs/"+a.ID+":share", map[string]any{"scope": "metrics"}, tok), http.StatusCreated, &sh)
	path := "/api/v1/public/share/" + sh.Token + "/metrics:series?name=" + metric
	assertSeries := func(path, token string, want float64) {
		t.Helper()

		var metrics struct {
			Series []struct {
				Points [][]float64
			}
		}
		e.want(e.req(http.MethodGet, path, nil, token), http.StatusOK, &metrics)
		if len(metrics.Series) != 1 || len(metrics.Series[0].Points) == 0 {
			t.Fatalf("expected a single series: %+v", metrics.Series)
		}
		for _, point := range metrics.Series[0].Points {
			if len(point) != 2 || point[1] != want {
				t.Fatalf("sample %v, want %g from this run", point, want)
			}
		}
	}
	assertSeries(base+"/runs/"+b.ID+"/metrics:series?name="+metric, tok, 2222)
	assertSeries(path, "", 1111)
	e.problem(e.req(http.MethodGet, path+"&start=2099-01-01T00:00:00Z&end=2099-01-02T00:00:00Z", nil, ""), http.StatusUnprocessableEntity, "invalid")
	e.problem(e.req(http.MethodPost, "/api/v1/public/share/"+sh.Token+"/grafana-session", nil, ""), http.StatusServiceUnavailable, "unavailable")
	e.want(e.req(http.MethodPatch, base+"/shares/"+sh.ID, map[string]any{"scope": "overview"}, tok), http.StatusOK, nil)
	e.problem(e.req(http.MethodGet, path, nil, ""), http.StatusForbidden, "forbidden")
	e.want(e.req(http.MethodPatch, base+"/shares/"+sh.ID, map[string]any{"scope": "metrics"}, tok), http.StatusOK, nil)
	e.want(e.req(http.MethodDelete, base+"/shares/"+sh.ID, nil, tok), http.StatusNoContent, nil)
	response := e.req(http.MethodGet, path, nil, "")
	if response.Status != http.StatusNotFound && response.Status != http.StatusGone {
		t.Fatalf("revoked link: %d", response.Status)
	}
	if strings.Contains(string(response.Body), "1111") {
		t.Fatal("revoked link leaked data")
	}
}

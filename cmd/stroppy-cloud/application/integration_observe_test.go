//go:build integration

package application

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/transport/ws"
)

func TestE2EObserve(t *testing.T) {
	e, base, tok, payload := packageFaultFixture(t)
	var receipt runView
	e.want(e.req(http.MethodPost, base+"/runs", payload, tok), http.StatusCreated, &receipt)
	requireRecoveredPackage(t, e, base, tok, receipt.ID)
	path := base + "/runs/" + receipt.ID

	type logPage struct {
		Data []struct {
			Message string `json:"message"`
			Role    string `json:"role"`
			Machine string `json:"machine"`
		} `json:"data"`
		Older string `json:"older"`
	}
	t.Run("typed filters and cursor stay on the package's machines", func(t *testing.T) {
		var first, older logPage
		query := path + "/logs?role=db&stream=agent&q=ready&limit=1"
		e.want(e.req(http.MethodGet, query, nil, tok), http.StatusOK, &first)
		if len(first.Data) != 1 || first.Older == "" || first.Data[0].Role != "db" || first.Data[0].Message != "Simulated agent ready" {
			t.Fatalf("first log page: %+v", first)
		}
		e.want(e.req(http.MethodGet, query+"&direction=older&cursor="+url.QueryEscape(first.Older), nil, tok), http.StatusOK, &older)
		if len(older.Data) != 1 || older.Data[0].Role != "db" || older.Data[0].Machine == first.Data[0].Machine {
			t.Fatalf("cursor repeated a machine or crossed a role: %+v", older)
		}
	})

	t.Run("raw logs, invalid query and facets", func(t *testing.T) {
		var page logPage
		e.want(e.req(http.MethodPost, path+"/logs:raw", map[string]any{"query": `_msg:"Simulated agent ready"`}, tok), http.StatusOK, &page)
		if len(page.Data) != 3 {
			t.Fatalf("matched package agents: %+v", page)
		}
		e.problem(e.req(http.MethodPost, path+"/logs:raw", map[string]any{"query": ""}, tok), http.StatusUnprocessableEntity, "invalid")
		var facets struct {
			Data []struct {
				Field  string `json:"field"`
				Values []struct {
					Value string `json:"value"`
				} `json:"values"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, path+"/logs:facets", nil, tok), http.StatusOK, &facets)
		got := map[string][]string{}
		for _, facet := range facets.Data {
			for _, value := range facet.Values {
				got[facet.Field] = append(got[facet.Field], value.Value)
			}
		}
		if !slices.Contains(got["machine"], "db-1") || !slices.Contains(got["role"], "db") || !slices.Contains(got["level"], "info") {
			t.Fatalf("facets: %+v", got)
		}
	})

	t.Run("scoped MetricsQL over the real store", func(t *testing.T) {
		var raw struct {
			Status string
			Data   struct{ Result []struct{ Values [][2]any } }
		}
		e.want(e.req(http.MethodPost, path+"/metrics:raw", map[string]string{"query": "stroppy_fixture_queue_depth"}, tok), http.StatusOK, &raw)
		if raw.Status != "success" || len(raw.Data.Result) != 1 || len(raw.Data.Result[0].Values) == 0 {
			t.Fatalf("raw package metric: %+v", raw)
		}
		e.problem(e.req(http.MethodPost, path+"/metrics:raw", map[string]string{"query": "rate("}, tok), http.StatusUnprocessableEntity, "invalid")
	})

	t.Run("grafana has no direct backend", func(t *testing.T) {
		e.problem(e.req(http.MethodPost, path+"/grafana-session", nil, tok), http.StatusServiceUnavailable, "unavailable")
	})

	t.Run("ws log tail", func(t *testing.T) {
		c := dialWS(t, e, tok)
		c.send(ws.Frame{Type: "subscribe", SubID: "logs", Topic: "run.logs/" + receipt.ID})
		f := c.next(5*time.Second, "event", "logs")
		if !strings.Contains(string(f.Payload), "Simulated agent ready") || f.Cursor == "" {
			t.Fatalf("log tail %+v", f)
		}
	})
}

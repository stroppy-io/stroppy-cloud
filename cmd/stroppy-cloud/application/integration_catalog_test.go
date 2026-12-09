//go:build integration

package application

import (
	"net/http"
	"strings"
	"testing"
)

func TestE2ECatalog(t *testing.T) {
	e := e2eServer(t)
	owner := e.person(slug("cat")+"@example.com", "Cat")
	tn := e.tenant(owner, "Catalog")
	tok := e.token(owner, tn)

	t.Run("providers carry the size table", func(t *testing.T) {
		var got struct {
			Data []struct {
				Kind  string `json:"kind"`
				Sizes map[string][]struct {
					Size string `json:"size"`
					CPU  int    `json:"cpu"`
				} `json:"sizes"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/catalog/providers", nil, tok), http.StatusOK, &got)
		if len(got.Data) != 2 || len(got.Data[0].Sizes["db"]) != 5 || got.Data[0].Sizes["db"][0].Size != "XS" {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("schemas: list, get, validate, render", func(t *testing.T) {
		var list struct {
			Data []struct {
				ID        string   `json:"id"`
				Templates []string `json:"templates"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/catalog/schemas?namespace=cfg", nil, tok), http.StatusOK, &list)
		if len(list.Data) == 0 {
			t.Fatal("no cfg schemas")
		}
		var schema map[string]any
		e.want(e.req(http.MethodGet, "/api/v1/catalog/schemas/cfg.pgbouncer.ini@1", nil, tok), http.StatusOK, &schema)
		if _, ok := schema["fields"]; !ok {
			t.Fatalf("schema %v", schema)
		}
		e.problem(e.req(http.MethodGet, "/api/v1/catalog/schemas/nope@1", nil, tok), http.StatusNotFound, "not_found")

		var v struct {
			Result struct {
				Errors []struct {
					Path string `json:"path"`
				} `json:"errors"`
			} `json:"result"`
		}
		e.want(e.req(http.MethodPost, "/api/v1/catalog/schemas/db.postgres.params@1:validate", map[string]any{"value": map[string]any{"version": "99"}}, tok), http.StatusOK, &v)
		if len(v.Result.Errors) == 0 || v.Result.Errors[0].Path != "version" {
			t.Fatalf("validate %+v", v)
		}

		r := e.req(http.MethodPost, "/api/v1/catalog/schemas/cfg.pgbouncer.ini@1:render", map[string]any{"value": map[string]any{}}, tok)
		if r.Status != http.StatusOK || !strings.Contains(string(r.Body), "[pgbouncer]") {
			t.Fatalf("render: %d %s", r.Status, r.Body)
		}
	})

	t.Run("catalog needs a caller", func(t *testing.T) {
		e.problem(e.req(http.MethodGet, "/api/v1/catalog/providers", nil, ""), http.StatusUnauthorized, "unauthenticated")
	})
}

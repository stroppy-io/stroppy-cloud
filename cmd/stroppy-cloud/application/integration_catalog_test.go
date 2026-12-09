//go:build integration

package application

import (
	"net/http"
	"testing"
)

func TestE2ECatalog(t *testing.T) {
	e := e2eServer(t)
	owner := e.person(slug("cat")+"@example.com", "Cat")
	tn := e.tenant(owner, "Catalog")
	tok := e.token(owner, tn)

	t.Run("providers carry their forms and locations", func(t *testing.T) {
		var got struct {
			Data []struct {
				Kind              string `json:"kind"`
				SettingsSchema    string `json:"settings_schema"`
				CredentialsSchema string `json:"credentials_schema"`
				Locations         []struct {
					ID string `json:"id"`
				} `json:"locations"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/catalog/providers", nil, tok), http.StatusOK, &got)
		if len(got.Data) != 2 || got.Data[0].Kind != "yandex" || got.Data[0].SettingsSchema != "provider.yandex.settings@1" || len(got.Data[0].Locations) == 0 {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("schemas: list, get, validate", func(t *testing.T) {
		var list struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/catalog/schemas?namespace=provider", nil, tok), http.StatusOK, &list)
		if len(list.Data) == 0 {
			t.Fatal("no provider schemas")
		}
		var schema map[string]any
		e.want(e.req(http.MethodGet, "/api/v1/catalog/schemas/provider.yandex.settings@1", nil, tok), http.StatusOK, &schema)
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
		e.want(e.req(http.MethodPost, "/api/v1/catalog/schemas/tenant.webhook@1:validate", map[string]any{"value": map[string]any{"url": "http://plain.example.com"}}, tok), http.StatusOK, &v)
		if len(v.Result.Errors) == 0 {
			t.Fatalf("validate %+v", v)
		}
	})

	t.Run("catalog needs a caller", func(t *testing.T) {
		e.problem(e.req(http.MethodGet, "/api/v1/catalog/providers", nil, ""), http.StatusUnauthorized, "unauthenticated")
	})
}

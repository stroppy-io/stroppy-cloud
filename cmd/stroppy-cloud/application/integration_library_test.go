//go:build integration

package application

import (
	"net/http"
	"time"
)

// yandexProfile creates a ready provider profile through the API and the
// fake door, returning its id.
func (e *e2e) yandexProfile(tok, slug string) string {
	e.t.Helper()
	body := map[string]any{
		"name": "yc", "kind": "yandex",
		"settings":    map[string]any{"cloud_id": "b1gcloud000000000000", "folder_id": "b1gfolder00000000000", "zone": "ru-central1-a", "network": map[string]any{"kind": "create"}},
		"credentials": map[string]any{"sa_key_json": `{"id":"ajekey00000000000000","service_account_id":"ajesa000000000000000","created_at":"2026-01-01T00:00:00Z","key_algorithm":"RSA_2048","public_key":"-----BEGIN PUBLIC KEY-----\nMIIB\n-----END PUBLIC KEY-----\n","private_key":"-----BEGIN PRIVATE KEY-----\nMIIE\n-----END PRIVATE KEY-----\n"}`},
	}
	var created struct {
		ID string `json:"id"`
	}
	e.want(e.req(http.MethodPost, "/api/v1/t/"+slug+"/providers", body, tok), http.StatusCreated, &created)
	var got struct {
		Status           string     `json:"status"`
		QuotasObservedAt *time.Time `json:"quotas_observed_at"`
	}
	// The quotas are read once more after the profile turns ready. A refresh
	// that comes meanwhile joins that read and answers what it saw.
	eventually(e.t, 10*time.Second, func() bool {
		e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/providers/"+created.ID, nil, tok), http.StatusOK, &got)
		return got.Status == "ready" && got.QuotasObservedAt != nil
	})
	return created.ID
}

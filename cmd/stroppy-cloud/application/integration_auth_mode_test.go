//go:build integration

package application

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// The public config, the /v1 proxy and the accepted tokens agree for every
// way an installation may be configured — Kratos, or development tokens,
// never both (that combination refuses to start, TestDevUsersRefusal): what
// the config says is what the door does. Kratos stands in as a server that
// answers every request.
func TestE2EAuthModeAgreement(t *testing.T) {
	cases := []struct {
		name      string
		opts      e2eOptions
		mode      string
		proxy     bool
		devTokens bool
	}{
		{
			name: "development tokens only: dev mode, no proxy, tokens sign in",
			opts: e2eOptions{DevUsers: []string{"dev-alice=alice@stroppy.local=Alice"}}, mode: "dev", proxy: false, devTokens: true,
		},
		{
			name: "kratos only: the proxy, no development tokens",
			opts: e2eOptions{JWTKeys: true}, mode: "kratos", proxy: true, devTokens: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var hits atomic.Int32
			kratos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"flow","ui":{"nodes":[]}}`)) //nolint:errcheck // test stand-in
			}))
			t.Cleanup(kratos.Close)

			opts := c.opts
			opts.KratosUpstream = kratos.URL
			e := e2eServerWith(t, opts)

			var cfg struct {
				Auth struct {
					Mode   string `json:"mode"`
					Kratos struct {
						PublicURL string `json:"public_url"`
					} `json:"kratos"`
				} `json:"auth"`
			}
			e.want(e.req(http.MethodGet, "/api/v1/public/config", nil, ""), http.StatusOK, &cfg)
			if cfg.Auth.Mode != c.mode {
				t.Fatalf("public config: mode %q, want %q", cfg.Auth.Mode, c.mode)
			}

			if got := cfg.Auth.Kratos.PublicURL != ""; got != c.proxy {
				t.Fatalf("public Kratos address present: %v, want %v (mode %q)", got, c.proxy, c.mode)
			}

			// The proxy is mounted exactly when the config says kratos: a
			// Kratos path reaches the stand-in, or it does not.
			e.req(http.MethodGet, "/v1/self-service/login/browser", nil, "")
			if got := hits.Load() > 0; got != c.proxy {
				t.Fatalf("kratos reached: %v, want %v (mode %q)", got, c.proxy, c.mode)
			}

			// Development tokens sign in exactly when the config says so.
			r := e.req(http.MethodGet, "/api/v1/me", nil, "dev-alice")
			if got := r.Status == http.StatusOK; got != c.devTokens {
				t.Fatalf("dev token: status %d, want signed in %v", r.Status, c.devTokens)
			}
		})
	}
}

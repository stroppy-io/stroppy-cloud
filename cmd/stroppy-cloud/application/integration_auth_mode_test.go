//go:build integration

package application

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// The public config, the /v1 proxy and the accepted tokens agree for every
// way an installation can be configured: what the config says is what the
// door does. Kratos stands in as a server that answers every request.
func TestE2EAuthModeAgreement(t *testing.T) {
	dev := []string{"dev-alice=alice@stroppy.local=Alice"}

	cases := []struct {
		name      string
		opts      e2eOptions
		mode      string
		devUsers  bool
		proxy     bool
		devTokens bool
	}{
		{
			name: "development tokens only: dev mode, no proxy, tokens sign in",
			opts: e2eOptions{DevUsers: dev}, mode: "dev", devUsers: true, proxy: false, devTokens: true,
		},
		{
			name: "kratos only: the proxy, no development tokens",
			opts: e2eOptions{JWTKeys: true}, mode: "kratos", devUsers: false, proxy: true, devTokens: false,
		},
		{
			name: "kratos with development tokens beside it: the proxy stays, tokens sign in too",
			opts: e2eOptions{JWTKeys: true, DevUsers: dev}, mode: "kratos", devUsers: true, proxy: true, devTokens: true,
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
					Mode     string `json:"mode"`
					DevUsers bool   `json:"dev_users"`
				} `json:"auth"`
			}
			e.want(e.req(http.MethodGet, "/api/v1/public/config", nil, ""), http.StatusOK, &cfg)
			if cfg.Auth.Mode != c.mode || cfg.Auth.DevUsers != c.devUsers {
				t.Fatalf("public config: mode %q dev_users %v, want %q %v", cfg.Auth.Mode, cfg.Auth.DevUsers, c.mode, c.devUsers)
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

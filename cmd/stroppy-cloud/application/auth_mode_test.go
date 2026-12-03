package application

import (
	"testing"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/kratos"
)

// The auth mode is one decision for the proxy, the verifier chain and the
// public config: every combination of Kratos settings and development
// tokens resolves the same way wherever it is read.
func TestResolveAuthMode(t *testing.T) {
	t.Parallel()

	const upstream = "http://kratos:4433"
	cases := []struct {
		name       string
		auth       AuthConfig
		dev        DevConfig
		wantMode   string
		wantProxy  string
		wantKratos bool
		wantDev    bool
	}{
		{
			name: "kratos only", auth: AuthConfig{KratosUpstream: upstream, Config: kratos.Config{JWKSFile: "/jwks.json"}},
			wantMode: "kratos", wantProxy: upstream, wantKratos: true,
		},
		{
			name: "kratos and development tokens coexist",
			auth: AuthConfig{KratosUpstream: upstream, Config: kratos.Config{JWKSFile: "/jwks.json"}}, dev: DevConfig{Users: []string{"dev=dev@x"}},
			wantMode: "kratos", wantProxy: upstream, wantKratos: true, wantDev: true,
		},
		{
			name: "development tokens only: dev mode, no proxy",
			auth: AuthConfig{}, dev: DevConfig{Users: []string{"dev=dev@x"}},
			wantMode: "dev", wantProxy: "", wantKratos: false, wantDev: true,
		},
		{
			name: "nothing configured: kratos reported, no key source, no proxy",
			auth: AuthConfig{}, dev: DevConfig{},
			wantMode: "kratos", wantProxy: "", wantKratos: false, wantDev: false,
		},
		{
			name: "upstream without a key source is not kratos: dev when tokens exist",
			auth: AuthConfig{KratosUpstream: "http://kratos:4433"}, dev: DevConfig{Users: []string{"dev=dev@x"}},
			wantMode: "dev", wantProxy: "", wantKratos: false, wantDev: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got := resolveAuthMode(c.auth, c.dev)
			if got.Mode != c.wantMode || got.KratosUpstream != c.wantProxy || got.Kratos != c.wantKratos ||
				got.DevUsers != c.wantDev {
				t.Fatalf("got %+v, want mode %q proxy %q kratos %v dev %v", got, c.wantMode, c.wantProxy, c.wantKratos, c.wantDev)
			}
		})
	}
}

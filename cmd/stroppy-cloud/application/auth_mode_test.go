package application

import (
	"testing"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/kratos"
)

// The auth mode is one decision for the proxy, the verifier chain and the
// public config: every allowed combination of Kratos settings and
// development tokens resolves the same way wherever it is read.
func TestResolveAuthMode(t *testing.T) {
	t.Parallel()

	const upstream = "http://kratos:4433"
	kratosOnly := AuthConfig{KratosUpstream: upstream, Config: kratos.Config{JWKSFile: "/jwks.json"}}
	cases := []struct {
		name       string
		auth       AuthConfig
		dev        DevConfig
		wantMode   string
		wantProxy  string
		wantKratos bool
	}{
		{
			name: "kratos only", auth: kratosOnly,
			wantMode: "kratos", wantProxy: upstream, wantKratos: true,
		},
		{
			name: "development tokens only: dev mode, no proxy",
			auth: AuthConfig{}, dev: DevConfig{Users: []string{"dev=dev@x"}},
			wantMode: "dev", wantProxy: "", wantKratos: false,
		},
		{
			name: "nothing configured: kratos reported, no key source, no proxy",
			auth: AuthConfig{}, dev: DevConfig{},
			wantMode: "kratos", wantProxy: "", wantKratos: false,
		},
		{
			name: "an upstream without a key source is not kratos: dev when tokens exist",
			auth: AuthConfig{KratosUpstream: upstream}, dev: DevConfig{Users: []string{"dev=dev@x"}},
			wantMode: "dev", wantProxy: "", wantKratos: false,
		},
		{
			name:     "a key source without an upstream is kratos without a proxy",
			auth:     AuthConfig{Config: kratos.Config{JWKSFile: "/jwks.json"}},
			wantMode: "kratos", wantProxy: "", wantKratos: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got := resolveAuthMode(c.auth, c.dev)
			if got.Mode != c.wantMode || got.KratosUpstream != c.wantProxy || got.Kratos != c.wantKratos {
				t.Fatalf("got %+v, want mode %q proxy %q kratos %v", got, c.wantMode, c.wantProxy, c.wantKratos)
			}
		})
	}
}

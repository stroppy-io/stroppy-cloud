package application

import (
	"strings"
	"testing"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/kratos"
)

// Development tokens are passwords. Beside a Kratos sign-in they are a back
// door and the start refuses them; alone (dev mode) they are allowed on a
// loopback listener only — dev mode is local by definition.
func TestDevUsersRefusal(t *testing.T) {
	t.Parallel()

	dev := DevConfig{Users: []string{"dev=dev@x"}}
	kratos := AuthConfig{
		KratosUpstream: "http://kratos:4433",
		Config:         kratos.Config{JWKSFile: "/jwks.json"},
	}
	cases := []struct {
		name    string
		auth    AuthConfig
		addr    string
		dev     DevConfig
		wantErr string
	}{
		{name: "no tokens, Kratos on any listener", auth: kratos, addr: ":18347", dev: DevConfig{}},
		{name: "tokens beside Kratos are a back door", auth: kratos, addr: "127.0.0.1:18347", dev: dev, wantErr: "STROPPY_DEV_USERS"},
		{name: "tokens on every interface in dev mode", addr: ":18347", dev: dev, wantErr: "STROPPY_HTTP_ADDR"},
		{name: "tokens on 0.0.0.0 in dev mode", addr: "0.0.0.0:18347", dev: dev, wantErr: "STROPPY_HTTP_ADDR"},
		{name: "tokens on a public name in dev mode", addr: "cloud.stroppy.io:443", dev: dev, wantErr: "STROPPY_HTTP_ADDR"},
		{name: "tokens on the empty listener in dev mode", addr: "", dev: dev, wantErr: "STROPPY_HTTP_ADDR"},
		{name: "tokens on 127.0.0.1 in dev mode", addr: "127.0.0.1:18347", dev: dev},
		{name: "tokens on ::1 in dev mode", addr: "[::1]:18347", dev: dev},
		{name: "tokens on localhost in dev mode", addr: "localhost:18347", dev: dev},
		{name: "tokens on a loopback without a port", addr: "127.0.0.1", dev: dev},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			err := devUsersRefusal(c.auth, c.addr, c.dev)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("addr %q: unexpected error %v", c.addr, err)
				}

				return
			}

			if err == nil {
				t.Fatalf("addr %q: want a refusal naming %s", c.addr, c.wantErr)
			}

			if !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("addr %q: %v does not name %s", c.addr, err, c.wantErr)
			}
		})
	}

	t.Run("the back-door refusal names both settings", func(t *testing.T) {
		t.Parallel()

		err := devUsersRefusal(kratos, "127.0.0.1:18347", dev)
		if err == nil || !strings.Contains(err.Error(), "STROPPY_DEV_USERS") ||
			!strings.Contains(err.Error(), "STROPPY_AUTH_KRATOS_UPSTREAM") {
			t.Fatalf("want both settings named, got %v", err)
		}
	})
}

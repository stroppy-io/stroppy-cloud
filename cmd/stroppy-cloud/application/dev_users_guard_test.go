package application

import (
	"strings"
	"testing"
)

// Development tokens are passwords: the server starts with them only on a
// loopback listener, or with the stand's explicit flag — never on a
// listener the world can reach.
func TestDevUsersRefusal(t *testing.T) {
	t.Parallel()

	dev := DevConfig{Users: []string{"dev=dev@x"}}
	cases := []struct {
		name    string
		addr    string
		dev     DevConfig
		wantErr bool
	}{
		{name: "no tokens, any listener", addr: ":18347", dev: DevConfig{}},
		{name: "tokens on every interface", addr: ":18347", dev: dev, wantErr: true},
		{name: "tokens on 0.0.0.0", addr: "0.0.0.0:18347", dev: dev, wantErr: true},
		{name: "tokens on a public name", addr: "cloud.stroppy.io:443", dev: dev, wantErr: true},
		{name: "tokens on the empty listener", addr: "", dev: dev, wantErr: true},
		{name: "tokens on 127.0.0.1", addr: "127.0.0.1:18347", dev: dev},
		{name: "tokens on ::1", addr: "[::1]:18347", dev: dev},
		{name: "tokens on localhost", addr: "localhost:18347", dev: dev},
		{name: "tokens on a loopback without a port", addr: "127.0.0.1", dev: dev},
		{name: "tokens on every interface with the stand's flag", addr: ":18347", dev: DevConfig{Users: dev.Users, AllowNonLoopback: true}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			err := devUsersRefusal(c.addr, c.dev)
			if (err != nil) != c.wantErr {
				t.Fatalf("addr %q: error %v, want error %v", c.addr, err, c.wantErr)
			}

			if c.wantErr && !strings.Contains(err.Error(), "STROPPY_DEV_ALLOW_NON_LOOPBACK") {
				t.Fatalf("the refusal must name the setting: %v", err)
			}
		})
	}
}

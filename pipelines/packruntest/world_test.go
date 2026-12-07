package packruntest

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The registry door of a world that holds no closure answers not found: a
// run that asks is refused, never cut off by a panic. The door is the
// tenant's own token, the read method and the tenant's prefix.
func TestRegistryDoorWithoutClosure(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		method string
		path   string
		token  string
		down   bool
		want   int
	}{
		{name: "the closure", method: http.MethodGet, path: "/api/v1/t/demo/packs/closures/sha256:abc", token: "secret", want: http.StatusNotFound},
		{name: "another tenant", method: http.MethodGet, path: "/api/v1/t/other/packs/closures/sha256:abc", token: "secret", want: http.StatusUnauthorized},
		{name: "another token", method: http.MethodGet, path: "/api/v1/t/demo/packs/closures/sha256:abc", token: "nope", want: http.StatusUnauthorized},
		{name: "another method", method: http.MethodPost, path: "/api/v1/t/demo/packs/closures/sha256:abc", token: "secret", want: http.StatusUnauthorized},
		{name: "the registry is down", method: http.MethodGet, path: "/api/v1/t/demo/packs/closures/sha256:abc", token: "secret", down: true, want: http.StatusBadGateway},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			world := &World{opts: Options{Tenant: "demo", Token: "secret", RegistryDown: tc.down}}
			recorder := httptest.NewRecorder()

			request := httptest.NewRequest(tc.method, tc.path, http.NoBody)
			request.Header.Set("Authorization", "Bearer "+tc.token)

			world.serveClosure(recorder, request)

			if recorder.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tc.want, recorder.Body.String())
			}
		})
	}
}

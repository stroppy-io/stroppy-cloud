package activities

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// fileOf is a closure file checked against its content.
func fileOf(tb testing.TB, content string) spec.ClosureFile {
	tb.Helper()

	sum := sha256.Sum256([]byte(content))

	return spec.ClosureFile{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content)), Content: []byte(content)}
}

// aClosure is a closure with two modules.
func aClosure(tb testing.TB) *spec.Closure {
	tb.Helper()

	return &spec.Closure{Modules: map[string]spec.ClosureModule{
		"acme/x@v0":      {Version: "0.1.0", Files: map[string]spec.ClosureFile{"pack.star": fileOf(tb, "pack(...)\n")}},
		"stroppy/std@v0": {Version: "0.12.0", Files: map[string]spec.ClosureFile{"std.star": fileOf(tb, "x = 1\n")}},
	}}
}

// serveRegistry answers one closure to a caller bearing the run's token,
// whatever digest it asked for: the checks under test are the fetcher's.
func serveRegistry(tb testing.TB, closure *spec.Closure, status int) *httptest.Server {
	tb.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/t/acme/packs/closures/") || r.Header.Get("Authorization") != "Bearer run-token" {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(closure)
	}))
	tb.Cleanup(server.Close)

	return server
}

func requestFor(server *httptest.Server, digest string) FetchClosureRequest {
	return FetchClosureRequest{
		Registry: spec.Registry{URL: server.URL + "/", TokenSecret: "pack-run-8f1c3f2a"},
		Tenant:   "acme", SHA256: digest,
	}
}

func tokenReader(context.Context, string) (string, error) { return "run-token", nil }

// The fetcher sends the run's token under the digest's path and returns
// the closure checked.
func TestFetchClosure(t *testing.T) {
	t.Parallel()

	closure := aClosure(t)
	digest, err := closure.Digest()
	require.NoError(t, err)

	server := serveRegistry(t, closure, http.StatusOK)

	got, err := NewClosureFetcher(tokenReader).FetchClosure(context.Background(), requestFor(server, digest))
	require.NoError(t, err)
	require.Equal(t, closure.Addresses(), got.Closure.Addresses())
	require.NoError(t, got.Closure.Verify())
}

// A refusal names the registry's status; a secret that cannot be read, a
// document under another digest and a tampered file are errors too.
func TestFetchClosureRefusals(t *testing.T) {
	t.Parallel()

	closure := aClosure(t)
	digest, err := closure.Digest()
	require.NoError(t, err)

	// The tampered file keeps the hash the digest covers; its content lies.
	tampered := aClosure(t)
	module := tampered.Modules["acme/x@v0"]
	original := module.Files["pack.star"]
	module.Files["pack.star"] = spec.ClosureFile{SHA256: original.SHA256, Size: original.Size, Content: []byte("tampered")}
	tampered.Modules["acme/x@v0"] = module

	cases := map[string]struct {
		status  int
		served  *spec.Closure
		asked   string
		secrets SecretReader
		want    string
	}{
		"not found":     {http.StatusNotFound, closure, digest, tokenReader, "404"},
		"other digest":  {http.StatusOK, closure, "sha256:" + strings.Repeat("0", 64), tokenReader, "asked for"},
		"tampered file": {http.StatusOK, tampered, digest, tokenReader, "content does not match its hash"},
		"no token": {http.StatusOK, closure, digest, func(context.Context, string) (string, error) {
			return "", errors.New("door down")
		}, "door down"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			server := serveRegistry(t, c.served, c.status)

			_, err := NewClosureFetcher(c.secrets).FetchClosure(context.Background(), requestFor(server, c.asked))
			require.ErrorContains(t, err, c.want)
		})
	}
}

// The default fetcher reads its secrets from the worker plane.
func TestNewClosureFetcherDefaultSecrets(t *testing.T) {
	t.Parallel()

	require.NotNil(t, NewClosureFetcher(nil).secrets)
}

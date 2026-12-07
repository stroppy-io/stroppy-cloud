package activities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/graphene-ci/pipeline/pkg/workerapi"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// NameClosureFetch is the wire name of FetchClosure.
const NameClosureFetch = "stroppy.pack.closure"

// closureTimeout bounds the registry call: a closure is Starlark, small.
const closureTimeout = 30 * time.Second

// refusalBytes is how much of a refusal's body travels into the error.
const refusalBytes = 1024

// Errors of a fetch: a registry refusal, a document under another digest.
var (
	ErrRegistry      = errors.New("registry")
	ErrClosureDigest = errors.New("closure digest")
)

// SecretReader reads a Graphene secret at the point of use.
type SecretReader func(ctx context.Context, name string) (string, error)

// ClosureFetcher fetches closures from the registry with the run's scoped
// token (design §6): one fetch per run — Temporal keeps the activity's
// result, so a replay never asks again — and nothing is kept in the
// worker beyond the call.
type ClosureFetcher struct {
	secrets SecretReader
	client  *http.Client
}

// NewClosureFetcher builds a fetcher over the secret reader; the default
// reader is the worker plane's.
func NewClosureFetcher(secrets SecretReader) *ClosureFetcher {
	if secrets == nil {
		secrets = workerapi.GetSecret
	}

	return &ClosureFetcher{secrets: secrets, client: &http.Client{Timeout: closureTimeout}}
}

// FetchClosureRequest names the closure and the run's reach to the registry.
type FetchClosureRequest struct {
	Registry spec.Registry `json:"registry"`
	Tenant   string        `json:"tenant"`
	SHA256   string        `json:"sha256"`
}

// FetchClosureResult is the closure with its content, checked.
type FetchClosureResult struct {
	Closure *spec.Closure `json:"closure"`
}

// FetchClosure gets a closure by its digest from the registry and checks
// it: the document's digest, then every file's hash. The token is the
// run's own (a tenant member's): the registry answers what the tenant sees.
func (f *ClosureFetcher) FetchClosure(ctx context.Context, req FetchClosureRequest) (FetchClosureResult, error) {
	token, err := f.secrets(ctx, req.Registry.TokenSecret)
	if err != nil {
		return FetchClosureResult{}, fmt.Errorf("registry token: %w", err)
	}

	address := fmt.Sprintf("%s/api/v1/t/%s/packs/closures/%s",
		strings.TrimRight(req.Registry.URL, "/"), url.PathEscape(req.Tenant), url.PathEscape(req.SHA256))

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return FetchClosureResult{}, fmt.Errorf("closure request: %w", err)
	}

	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")

	response, err := f.client.Do(request)
	if err != nil {
		return FetchClosureResult{}, fmt.Errorf("registry: %w", err)
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, refusalBytes))

		return FetchClosureResult{}, fmt.Errorf("%w: %s: %s", ErrRegistry, response.Status, strings.TrimSpace(string(body)))
	}

	var closure spec.Closure
	if err := json.NewDecoder(response.Body).Decode(&closure); err != nil {
		return FetchClosureResult{}, fmt.Errorf("closure: %w", err)
	}

	digest, err := closure.Digest()
	if err != nil {
		return FetchClosureResult{}, err
	}

	if digest != req.SHA256 {
		return FetchClosureResult{}, fmt.Errorf("%w: is %s, asked for %s", ErrClosureDigest, digest, req.SHA256)
	}

	if err := closure.Verify(); err != nil {
		return FetchClosureResult{}, err
	}

	return FetchClosureResult{Closure: &closure}, nil
}

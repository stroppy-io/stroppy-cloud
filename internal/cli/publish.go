package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
)

// maxAnswerBytes bounds a registry answer read by the CLI.
const maxAnswerBytes = 16 << 20

// errServer is a --server that is not an http(s) URL.
var errServer = errors.New("the server must be an http or https URL")

// errAnswer is an answer the CLI could not decode.
var errAnswer = errors.New("the registry's answer is not JSON")

// endpoint joins the server URL and a route into an absolute http(s)
// URL; anything else is refused before a request is made.
func endpoint(server, route string) (*url.URL, error) {
	target, err := url.Parse(server)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errServer, err)
	}

	if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return nil, fmt.Errorf("%w: %q", errServer, server)
	}

	target.Path = strings.TrimRight(target.Path, "/") + route
	target.RawQuery, target.Fragment = "", ""

	return target, nil
}

// publishResult is the registry's answer to a publish.
type publishResult struct {
	OK          bool               `json:"ok"`
	Address     string             `json:"address,omitempty"`
	Error       string             `json:"error,omitempty"`
	Diagnostics []check.Diagnostic `json:"diagnostics,omitempty"`
	Tests       []host.TestCase    `json:"tests,omitempty"`
}

// publishHTTP sends a package directory to the registry: the shared
// scope (stroppy/*) through the admin door, a tenant's package through
// its tenant door.
func publishHTTP(
	ctx context.Context, server, token, slug, name string, files map[string]host.File,
) (*publishResult, error) {
	for path, file := range files {
		if string(file.Path) != path {
			normalized, err := host.NewFile(path, file.Content)
			if err != nil {
				return nil, fmt.Errorf("file %s: %w", path, err)
			}

			files[path] = normalized
		}
	}

	body, err := json.Marshal(map[string]any{"name": name, "files": files})
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}

	route := "/api/v1/t/" + url.PathEscape(slug) + "/packs:publish"
	if owner, _, _ := strings.Cut(name, "/"); owner == abi.ScopeShared {
		route = "/api/v1/admin/packs:publish"
	}

	target, err := endpoint(server, route)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("publish request: %w", err)
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes))
	if err != nil {
		return nil, fmt.Errorf("read answer: %w", err)
	}

	var out publishResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%w: %s: %s", errAnswer, res.Status, strings.TrimSpace(string(raw)))
	}

	if res.StatusCode != http.StatusOK && out.Error == "" {
		out.Error = problemOf(res.Status, raw)
	}

	return &out, nil
}

// problemOf reads an RFC 9457 Problem; an unreadable body is the status.
func problemOf(status string, raw []byte) string {
	var problem struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	}

	if err := json.Unmarshal(raw, &problem); err != nil {
		return status
	}

	return strings.TrimSpace(problem.Code + " " + problem.Detail)
}

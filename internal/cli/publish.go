package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
)

// endpoint joins the server URL and a route into an absolute http(s)
// URL; anything else is refused before a request is made.
func endpoint(server, route string) (*url.URL, error) {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("server %q must be an http or https URL", server)
	}
	u.Path = strings.TrimRight(u.Path, "/") + route
	u.RawQuery, u.Fragment = "", ""
	return u, nil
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
func publishHTTP(ctx context.Context, server, token, slug, name string, files map[string]host.File) (*publishResult, error) {
	for path, f := range files {
		if string(f.Path) != path {
			nf, err := host.NewFile(path, f.Content)
			if err != nil {
				return nil, err
			}
			files[path] = nf
		}
	}
	body, err := json.Marshal(map[string]any{"name": name, "files": files})
	if err != nil {
		return nil, err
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
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	var out publishResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(raw)))
	}
	if res.StatusCode != http.StatusOK && out.Error == "" {
		var problem struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
		}
		if err := json.Unmarshal(raw, &problem); err != nil {
			out.Error = res.Status
		} else {
			out.Error = strings.TrimSpace(problem.Code + " " + problem.Detail)
		}
	}
	return &out, nil
}

//go:build integration

package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/examples"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
)

// packDependency names a package another one is published with, in the
// `deps` of its manifest; a `load` of a file is not a dependency line.
var packDependency = regexp.MustCompile(`"stroppy/([a-z0-9-]+@v\d+)"\s*:\s*"\d`)

// publishStroppy publishes every shipped package of packs/stroppy through
// the admin door, each after what it depends on; a package an earlier test
// of the suite published is left as it is.
func publishStroppy(t *testing.T, e *e2e) {
	t.Helper()

	dirs, err := filepath.Glob(filepath.Join("..", "..", "..", "packs", "stroppy", "*@v*"))
	require.NoError(t, err)
	require.NotEmpty(t, dirs)

	files := map[string]map[string][]byte{}
	deps := map[string][]string{}
	for _, dir := range dirs {
		// A package goes by its major line: std has two.
		name := filepath.Base(dir)
		files[name] = treeFiles(t, dir)

		for _, m := range packDependency.FindAllStringSubmatch(string(files[name]["pack.star"]), -1) {
			deps[name] = append(deps[name], m[1])
		}
	}

	var order []string

	visited := map[string]bool{}

	var visit func(string)

	visit = func(name string) {
		if visited[name] {
			return
		}

		visited[name] = true

		for _, dep := range deps[name] {
			visit(dep)
		}

		order = append(order, name)
	}

	for _, name := range slices.Sorted(maps.Keys(files)) {
		visit(name)
	}

	root := e.person("root@example.com", "Root")
	ci, err := e.app.services.Tokens.CreateCI(auth.WithActor(context.Background(), root), root, "publish-stroppy", nil)
	require.NoError(t, err)

	for _, name := range order {
		published := e.req(http.MethodPost, "/api/v1/admin/packs:publish",
			publishBody(t, "stroppy/"+packName(name), files[name]), ci.Secret)
		if published.Status == http.StatusOK {
			e.want(published, http.StatusOK, new(packRelease))

			continue
		}

		// The shared area is one for the suite: an earlier test may have
		// published the package, and a published version is immutable.
		e.problem(published, http.StatusConflict, "conflict", "pack_already_published")
	}
}

// packName is a package's name without its major line.
func packName(line string) string {
	name, _, _ := strings.Cut(line, "@")

	return name
}

// idempotent posts an empty body with an Idempotency-Key.
func idempotent(t *testing.T, e *e2e, path, key, token string) resp {
	t.Helper()

	r, err := http.NewRequestWithContext(context.Background(), http.MethodPost, e.ts.URL+path, strings.NewReader(`{}`))
	require.NoError(t, err)
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", key)

	res, err := http.DefaultClient.Do(r)
	require.NoError(t, err)
	defer res.Body.Close()

	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	e.recordAcceptanceHTTP(http.MethodPost, path, res.StatusCode)

	return resp{Status: res.StatusCode, Body: raw}
}

func TestE2EExamples(t *testing.T) {
	e := e2eServer(t)
	// The published closures are served by the server's own registry door.
	e.graphene.mu.Lock()
	e.graphene.registryURL = e.ts.URL
	e.graphene.packImage = "registry.test/interpreter:published"
	e.graphene.mu.Unlock()

	publishStroppy(t, e)

	owner := e.person(slug("owner")+"@example.com", "Owner")
	ten := e.tenant(owner, slug("examples"))
	tok := e.token(owner, ten)
	base := "/api/v1/t/" + ten.Slug

	var prof struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	e.want(e.req(http.MethodPost, base+"/providers", map[string]any{
		"name": "yc", "kind": "yandex",
		"settings":    map[string]any{"cloud_id": "b1gcloud000000000000", "folder_id": "b1gfolder00000000000", "zone": "ru-central1-a", "network": map[string]any{"kind": "create"}},
		"credentials": map[string]any{"sa_key_json": `{"id":"ajekey00000000000000","service_account_id":"ajesa000000000000000","created_at":"2026-01-01T00:00:00Z","key_algorithm":"RSA_2048","public_key":"-----BEGIN PUBLIC KEY-----\nMIIB\n-----END PUBLIC KEY-----\n","private_key":"-----BEGIN PRIVATE KEY-----\nMIIE\n-----END PRIVATE KEY-----\n"}`},
	}, tok), http.StatusCreated, &prof)
	eventually(t, 10*time.Second, func() bool {
		e.want(e.req(http.MethodGet, base+"/providers/"+prof.ID, nil, tok), http.StatusOK, &prof)
		return prof.Status == "ready"
	})

	var gallery struct {
		Data []struct {
			ID     string         `json:"id"`
			Use    string         `json:"use"`
			Pack   string         `json:"pack"`
			Test   string         `json:"test"`
			Inputs map[string]any `json:"inputs"`
		} `json:"data"`
	}
	e.want(e.req(http.MethodGet, "/api/v1/catalog/examples", nil, tok), http.StatusOK, &gallery)

	// The gallery is the domain's list, and carries no prose.
	require.Len(t, gallery.Data, len(examples.Gallery))
	for i, item := range gallery.Data {
		want := examples.Gallery[i]
		require.Equal(t, want.ID, item.ID)
		require.Equal(t, want.Use, item.Use)
		require.Equal(t, want.Pack(), item.Pack)
		require.Equal(t, want.Test, item.Test)
		require.Len(t, item.Inputs, len(want.Inputs))
	}

	e.want(e.req(http.MethodGet, "/api/v1/catalog/examples?pack=stroppy/postgres-tpcb", nil, tok), http.StatusOK, &gallery)
	require.Len(t, gallery.Data, 2)
	require.Equal(t, "tpcb-mysql", gallery.Data[0].ID)

	t.Run("an example becomes a preset of the tenant", func(t *testing.T) {
		for _, want := range examples.Gallery {
			var preset struct {
				ID     string         `json:"id"`
				Name   string         `json:"name"`
				Test   string         `json:"test"`
				Inputs map[string]any `json:"inputs"`
			}
			e.want(
				e.req(http.MethodPost, base+"/examples/"+want.ID+":clone", map[string]any{"name": "My " + want.ID}, tok),
				http.StatusCreated, &preset,
			)
			require.NotEqual(t, uuid.Nil, preset.ID)
			require.Equal(t, "My "+want.ID, preset.Name)
			require.Equal(t, want.Test, preset.Test)

			// What the example gives is what the preset holds, beside the
			// inputs and the nested fields it leaves to their defaults.
			for key, value := range want.Inputs {
				given, givenErr := json.Marshal(value)
				require.NoError(t, givenErr)

				var expected any
				require.NoError(t, json.Unmarshal(given, &expected))
				requireHolds(t, expected, preset.Inputs[key], want.ID+": input "+key)
			}

			// The preset names a test that is really published: the line's
			// stable release (`owner/name@vN/X.Y.Z/key`), with its key.
			at := strings.LastIndex(want.Test, "/")
			line, key := want.Test[:at], want.Test[at+1:]

			var resolved struct {
				Test          string `json:"test"`
				ClosureSHA256 string `json:"closure_sha256"`
			}
			e.want(e.req(http.MethodGet, base+"/presets/"+preset.ID+":describe", nil, tok), http.StatusOK, &resolved)
			require.True(t, strings.HasPrefix(resolved.Test, line+"/"), resolved.Test)
			require.True(t, strings.HasSuffix(resolved.Test, "/"+key), resolved.Test)
			// owner/name@vN, the release, the key.
			require.Len(t, strings.Split(resolved.Test, "/"), 4)
			require.NotEqual(t, want.Test, resolved.Test, "a release is pinned")
			require.NotEmpty(t, resolved.ClosureSHA256)
		}

		var presets struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		e.want(e.req(http.MethodGet, base+"/presets?limit=100", nil, tok), http.StatusOK, &presets)
		require.Len(t, presets.Items, len(examples.Gallery))

		e.problem(
			e.req(http.MethodPost, base+"/examples/nope:clone", map[string]any{"name": "nope"}, tok),
			http.StatusNotFound, "not_found", "example_not_found",
		)
		e.problem(
			e.req(http.MethodPost, base+"/examples/tpcb-mysql:clone", map[string]any{"name": "   "}, tok),
			http.StatusUnprocessableEntity, "invalid",
		)
	})

	t.Run("a quick run launches the example as it is", func(t *testing.T) {
		var receipt struct {
			ID            string `json:"id"`
			ClosureSHA256 string `json:"closure_sha256"`
		}
		key := slug("example")
		e.want(idempotent(t, e, base+"/examples/tpcc-postgres-smoke:quick-run", key, tok), http.StatusAccepted, &receipt)
		require.NotEqual(t, uuid.Nil, receipt.ID)
		require.NotEmpty(t, receipt.ClosureSHA256)

		// The same key asks for the same run.
		var again struct {
			ID string `json:"id"`
		}
		e.want(idempotent(t, e, base+"/examples/tpcc-postgres-smoke:quick-run", key, tok), http.StatusAccepted, &again)
		require.Equal(t, receipt.ID, again.ID)

		var run struct {
			Pack struct {
				Test          string `json:"test"`
				ClosureSHA256 string `json:"closure_sha256"`
			} `json:"pack"`
		}
		e.want(e.req(http.MethodGet, base+"/runs/"+receipt.ID, nil, tok), http.StatusOK, &run)
		require.Equal(t, receipt.ClosureSHA256, run.Pack.ClosureSHA256)
		require.True(t, strings.HasPrefix(run.Pack.Test, "stroppy/postgres-tpcc@"), run.Pack.Test)
		require.True(t, strings.HasSuffix(run.Pack.Test, "/tpcc"), run.Pack.Test)
		require.False(t, strings.HasPrefix(run.Pack.Test, "stroppy/postgres-tpcc@v0/"), "a release is pinned: %s", run.Pack.Test)

		// The run carries what the example gave it.
		var warehouses, replicas, given string
		require.NoError(t, testDB.Pool.QueryRow(t.Context(),
			`select snapshot->'pack'->'visible_inputs'->>'warehouses', snapshot->'pack'->'visible_inputs'->>'replicas',
			       snapshot->'pack'->>'request_hash'
			 from runs where id = $1`, receipt.ID,
		).Scan(&warehouses, &replicas, &given))
		require.Equal(t, "10", warehouses)
		require.Equal(t, "0", replicas)
		require.NotEmpty(t, given)

		e.problem(
			e.req(http.MethodPost, base+"/examples/nope:quick-run", map[string]any{}, tok),
			http.StatusNotFound, "not_found", "example_not_found",
		)
	})

	t.Run("a viewer can read the gallery and change nothing", func(t *testing.T) {
		viewer := e.person(slug("viewer")+"@example.com", "Viewer")
		e.member(ten, viewer, tenant.RoleViewer)
		vtok := e.token(viewer, ten)

		e.want(e.req(http.MethodGet, "/api/v1/catalog/examples", nil, vtok), http.StatusOK, &gallery)
		require.Len(t, gallery.Data, len(examples.Gallery))

		e.problem(
			e.req(http.MethodPost, base+"/examples/tpcb-mysql:clone", map[string]any{"name": "no"}, vtok),
			http.StatusForbidden, "forbidden",
		)
		e.problem(
			e.req(http.MethodPost, base+"/examples/tpcc-postgres-smoke:quick-run", map[string]any{}, vtok),
			http.StatusForbidden, "forbidden",
		)
	})
}

// requireHolds checks that held carries everything given: equal scalars,
// and for objects and lists every given field and item, beside the
// defaults the server fills in.
func requireHolds(t *testing.T, given, held any, where string) {
	t.Helper()

	switch want := given.(type) {
	case map[string]any:
		switch got := held.(type) {
		case map[string]any:
			for key, value := range want {
				requireHolds(t, value, got[key], where+"."+key)
			}
		default:
			require.Failf(t, "not an object", "%s: got %v", where, held)
		}
	case []any:
		switch got := held.(type) {
		case []any:
			require.Len(t, got, len(want), where)

			for i, value := range want {
				requireHolds(t, value, got[i], fmt.Sprintf("%s[%d]", where, i))
			}
		default:
			require.Failf(t, "not a list", "%s: got %v", where, held)
		}
	default:
		require.Equal(t, given, held, where)
	}
}

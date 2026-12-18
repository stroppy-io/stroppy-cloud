//go:build integration

package application

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestIntegrationPackShareLifecycle(t *testing.T) {
	t.Parallel()

	e, base, token, payload := packageFaultFixture(t)
	var launched runView
	e.want(e.req(http.MethodPost, base+"/runs", payload, token), http.StatusCreated, &launched)
	requireRecoveredPackage(t, e, base, token, launched.ID)
	runPath := base + "/runs/" + launched.ID

	var published struct {
		ID, Token, URL string
		Active         bool
		Target         struct{ Kind, ID string }
	}
	e.want(e.req(http.MethodPost, runPath+":share", map[string]string{
		"ttl": "7d", "scope": "metrics", "title": "Package report",
	}, token), http.StatusCreated, &published)
	require.True(t, published.Active)
	require.Equal(t, "run", published.Target.Kind)
	require.Equal(t, launched.ID, published.Target.ID)
	require.True(t, strings.HasSuffix(published.URL, "/s/"+published.Token))

	var run struct{ Shares []struct{ ID string } }
	e.want(e.req(http.MethodGet, runPath, nil, token), http.StatusOK, &run)
	require.Len(t, run.Shares, 1)
	require.Equal(t, published.ID, run.Shares[0].ID)

	public := "/api/v1/public/share/" + published.Token
	e.want(e.req(http.MethodGet, public, nil, ""), http.StatusOK, nil)
	exported := e.req(http.MethodGet, public+"/export?format=md", nil, "")
	e.want(exported, http.StatusOK, nil)
	require.Contains(t, string(exported.Body), "# Package report")

	sharePath := base + "/shares/" + published.ID
	var patched struct {
		Scope     string
		ExpiresAt *string `json:"expires_at"`
		ViewCount int     `json:"view_count"`
	}
	e.want(e.req(http.MethodPatch, sharePath, map[string]string{"scope": "overview", "ttl": "0s"}, token), http.StatusOK, &patched)
	require.Equal(t, "overview", patched.Scope)
	require.Nil(t, patched.ExpiresAt)
	require.Equal(t, 2, patched.ViewCount)
	e.want(e.req(http.MethodPost, sharePath+":rebuild", nil, token), http.StatusOK, nil)

	var listed struct{ Data []struct{ ID string } }
	e.want(e.req(http.MethodGet, base+"/shares?target_kind=run&active=true", nil, token), http.StatusOK, &listed)
	require.Len(t, listed.Data, 1)
	require.Equal(t, published.ID, listed.Data[0].ID)
	e.problem(e.req(http.MethodGet, public+"/metrics:names", nil, ""), http.StatusForbidden, "forbidden")
	e.want(e.req(http.MethodDelete, sharePath, nil, token), http.StatusNoContent, nil)
	e.problem(e.req(http.MethodGet, public, nil, ""), http.StatusNotFound, "not_found")
	e.problem(e.req(http.MethodDelete, sharePath, nil, token), http.StatusConflict, "conflict")
}

// A publication of a package run shows what the run pinned and what its
// launch was given — its inputs, never their secrets — its steps and the
// package's words in every language; the report page comes only with a
// publication that shows data. A published comparison of package runs keeps
// the difference in what they were given.
func TestIntegrationSharePackRun(t *testing.T) {
	t.Parallel()

	e, tok, slug, release := publishedPackFixture(t)
	e.graphene.mu.Lock()
	e.graphene.speed = 10
	e.graphene.mu.Unlock()
	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug

	var first, second struct {
		ID string `json:"id"`
	}
	for i, receipt := range []*struct {
		ID string `json:"id"`
	}{&first, &second} {
		e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
			"test": slug + "/x@v0/0.1.0/x", "inputs": map[string]int{"warehouses": 5 + i}, "provider_profile_id": profileID, "bind": fixtureBind(),
		}, tok), http.StatusCreated, receipt)
		require.Equal(t, "completed", finishRunWithin(t, e, base, tok, receipt.ID, 60*time.Second).Status)
	}
	for _, tc := range []struct {
		scope string
		page  bool
	}{{scope: "overview"}, {scope: "metrics", page: true}, {scope: "configs", page: true}} {
		t.Run(tc.scope, func(t *testing.T) {
			var share struct {
				Token string `json:"token"`
			}
			e.want(e.req(http.MethodPost, base+"/runs/"+first.ID+":share", map[string]any{
				"scope": tc.scope, "title": "x report",
			}, tok), http.StatusCreated, &share)

			var snap struct {
				Scope string `json:"scope"`
				Run   struct {
					Status string `json:"status"`
					Pack   *struct {
						Test          string                       `json:"test"`
						ClosureSHA256 string                       `json:"closure_sha256"`
						Inputs        map[string]string            `json:"inputs"`
						Timeline      struct{ Steps []struct{} }   `json:"timeline"`
						Page          *struct{ Frames []struct{} } `json:"page"`
						Texts         map[string]map[string]string `json:"texts"`
						Measures      map[string]struct {
							Unit   string `json:"unit"`
							Better string `json:"better"`
						} `json:"measures"`
						Machines []struct {
							Name string `json:"name"`
							Role string `json:"role"`
						} `json:"machines"`
					} `json:"pack"`
					Configs map[string]map[string]string `json:"configs"`
				} `json:"run"`
			}
			r := e.req(http.MethodGet, "/api/v1/public/share/"+share.Token, nil, "")
			e.want(r, http.StatusOK, &snap)

			require.Equal(t, tc.scope, snap.Scope)
			require.Equal(t, "completed", snap.Run.Status)
			require.NotNil(t, snap.Run.Pack, "a package run is published as one")
			pack := snap.Run.Pack
			require.Equal(t, slug+"/x@0.1.0/x", pack.Test)
			require.Equal(t, release.ClosureSHA256, pack.ClosureSHA256)
			require.Equal(t, map[string]string{"warehouses": "5"}, pack.Inputs)
			require.Len(t, pack.Timeline.Steps, 1)
			require.Equal(t, "reqps", pack.Measures["tps"].Unit)
			require.Equal(t, "higher", pack.Measures["tps"].Better)
			// Three database machines: the fixture's stand.
			require.Len(t, pack.Machines, 3, "the stand the run was given")
			require.Equal(t, "db", pack.Machines[0].Role)

			if tc.page {
				require.NotNil(t, pack.Page, "a publication that shows data carries the report page")
				require.NotEmpty(t, pack.Page.Frames)
				// The package's own words, over the words of its closure.
				for key, word := range map[string]string{
					"tests.x": "x", "inputs.warehouses": "w", "steps.run": "r",
					"measures.tps": "t", "texts.stand": "{subject}",
				} {
					require.Equal(t, word, pack.Texts["en"][key], key)
				}
				require.Equal(t, "Runs", pack.Texts["en"]["inputs.runs"], "a dependency's words come too")
				require.Equal(t, "Измерение", pack.Texts["ru"]["measures.tps"])
			} else {
				require.Nil(t, pack.Page, "an overview carries no data")
				require.Equal(t, "t", pack.Texts["en"]["measures.tps"], "the words are no data: they always come")
			}
			require.Empty(t, snap.Run.Configs, "a package run has no config files to show")

			// The report is an allowlist: nothing of the run's spec or the
			// stand's credentials is in it.
			require.NotContains(t, string(r.Body), "run_spec")
			require.NotContains(t, string(r.Body), "credentials")
		})
	}

	t.Run("a comparison keeps the difference in the inputs", func(t *testing.T) {
		var share struct {
			Token string `json:"token"`
		}
		e.want(e.req(http.MethodPost, base+"/compare:share", map[string]any{
			"run_ids": []string{first.ID, second.ID}, "title": "x against x",
		}, tok), http.StatusCreated, &share)

		var snap struct {
			Comparison struct {
				Columns []struct {
					Pack *struct {
						Test string `json:"test"`
					} `json:"pack"`
				} `json:"columns"`
				SpecDiff map[string]struct {
					Changes []struct {
						Path string `json:"path"`
						A    string `json:"a"`
						B    string `json:"b"`
					} `json:"changes"`
				} `json:"spec_diff"`
			} `json:"comparison"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/public/share/"+share.Token, nil, ""), http.StatusOK, &snap)

		require.Len(t, snap.Comparison.Columns, 2)
		require.Equal(t, slug+"/x@0.1.0/x", snap.Comparison.Columns[1].Pack.Test)
		require.Equal(t, "inputs.warehouses", snap.Comparison.SpecDiff[second.ID].Changes[0].Path)
		require.Equal(t, "5", snap.Comparison.SpecDiff[second.ID].Changes[0].A)
		require.Equal(t, "6", snap.Comparison.SpecDiff[second.ID].Changes[0].B)
	})

	t.Run("the comparison carries the pages", func(t *testing.T) {
		var set struct {
			Pages map[string]struct {
				Widget struct {
					Kind string `json:"kind"`
				} `json:"widget"`
			} `json:"pages"`
			Runs map[string]struct {
				Test        string `json:"test"`
				Unavailable bool   `json:"unavailable"`
			} `json:"runs"`
		}
		e.want(e.req(http.MethodPost, base+"/compare:render", map[string]any{
			"runs": []string{first.ID, second.ID}, "locale": "ru",
		}, tok), http.StatusOK, &set)

		require.Len(t, set.Pages, 1, "one page for both runs: the same pinned test")
		require.NotEmpty(t, set.Pages[slug+"/x@v0/0.1.0/x"].Widget.Kind)
		for _, id := range []string{first.ID, second.ID} {
			require.False(t, set.Runs[id].Unavailable, "run %s is read", id)
			require.Equal(t, slug+"/x@v0/0.1.0/x", set.Runs[id].Test)
		}

		e.problem(e.req(http.MethodPost, base+"/compare:render", map[string]any{
			"runs": []string{},
		}, tok), http.StatusUnprocessableEntity, "invalid")
	})
}

// The platform's run list shows a package run of any tenant as the tenant's
// own list does: its cells come in one call, and only a platform admin may
// ask for them.
func TestIntegrationAdminRunCells(t *testing.T) {
	t.Parallel()

	e, tok, slug, _ := publishedPackFixture(t)
	e.graphene.mu.Lock()
	e.graphene.speed = 10
	e.graphene.mu.Unlock()
	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug

	var run struct {
		ID string `json:"id"`
	}
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/x@v0/0.1.0/x", "inputs": map[string]int{"warehouses": 4}, "provider_profile_id": profileID, "bind": fixtureBind(),
	}, tok), http.StatusCreated, &run)
	require.Equal(t, "completed", finishRunWithin(t, e, base, tok, run.ID, 60*time.Second).Status)

	root := e.person("root@example.com", "Root")
	// A token is minted in a tenant; the admin's own is not the run's.
	admin := e.token(root, e.tenant(root, "ops"+uuid.NewString()[:8]))

	var cells struct {
		Pages map[string]struct {
			Texts map[string]string `json:"texts"`
		} `json:"pages"`
		Runs map[string]struct {
			Test        string `json:"test"`
			Unavailable bool   `json:"unavailable"`
			Locals      struct {
				Input map[string]string `json:"input"`
			} `json:"locals"`
		} `json:"runs"`
	}
	body := map[string]any{"runs": []string{run.ID}, "surface": "row", "locale": "ru"}
	e.want(e.req(http.MethodPost, "/api/v1/admin/runs:render", body, admin), http.StatusOK, &cells)

	require.Len(t, cells.Pages, 1, "one page for the pinned test")
	one := cells.Runs[run.ID]
	require.False(t, one.Unavailable)
	require.Equal(t, slug+"/x@v0/0.1.0/x", one.Test)
	require.Equal(t, "4", one.Locals.Input["warehouses"], "the admin is no member of the tenant and still reads the cell")

	// An id that is no run is left out, never an error of the list.
	var none struct {
		Runs map[string]struct{} `json:"runs"`
	}
	e.want(e.req(http.MethodPost, "/api/v1/admin/runs:render", map[string]any{
		"runs": []string{uuid.NewString()}, "surface": "row", "locale": "ru",
	}, admin), http.StatusOK, &none)
	require.Empty(t, none.Runs)

	e.problem(e.req(http.MethodPost, "/api/v1/admin/runs:render", map[string]any{
		"runs": []string{run.ID}, "surface": "row", "locale": "ru",
	}, tok), http.StatusForbidden, "forbidden")
}

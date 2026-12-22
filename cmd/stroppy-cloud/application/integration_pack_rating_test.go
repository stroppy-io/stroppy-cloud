//go:build integration

package application

import (
	"bytes"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// ratingFiles is the x package with a rank over tps by the warehouses input
// inside the hardware class, a recorded value derived from that input and a
// switch that fails the run after recording.
func ratingFiles(t *testing.T, module string) map[string][]byte {
	t.Helper()

	files := xFiles(t)
	source := []byte(xSrc)
	for _, pair := range [][2]string{
		{
			`warehouses = input.int("warehouses", min = 1, default = 10)`,
			`warehouses = input.int("warehouses", min = 1, default = 10, facet = "scale")` + "\n" + `boom = input.bool("boom", default = False, facet = "option")`,
		},
		{"def stand(i, env):", "broken = failure(\"broken\")\ndef stand(i, env):"},
		{"    ctx.sleep(seconds(0), step = s_run)", "    ctx.sleep(seconds(0), step = s_run)\n    ctx.record({tps: i.warehouses * 10})\n    if i.boom:\n        ctx.fail(broken)"},
		{
			"x = test(\"x\", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], run = run)",
			"x = test(\"x\", inputs = [warehouses, boom], stand = stand, steps = [s_run], measures = [tps], failures = [broken], run = run, score = tps,\n" +
				"    ranks = [rank(\"tps_best\", tps, aggregate = \"best\", compare_by = [warehouses], partition = [hw_class()])])",
		},
	} {
		require.Contains(t, string(source), pair[0])
		source = bytes.Replace(source, []byte(pair[0]), []byte(pair[1]), 1)
	}

	files["x.star"] = source
	files["locales/en.json"] = []byte(`{"tests.x":"x","inputs.warehouses":"w","inputs.boom":"b","steps.run":"r","measures.tps":"t","failures.broken":"broken","ranks.tps_best":"best"}`)
	files["locales/ru.json"] = []byte(`{"tests.x":"x","inputs.warehouses":"w","inputs.boom":"б","steps.run":"r","measures.tps":"t","failures.broken":"сломан","ranks.tps_best":"лучший"}`)
	files["pack.star"] = bytes.ReplaceAll(files["pack.star"], []byte(`"acropack/x"`), []byte("\""+module+"\""))

	return files
}

type ratingEntry struct {
	Rank       int               `json:"rank"`
	Pack       string            `json:"pack"`
	Test       string            `json:"test"`
	Key        string            `json:"key"`
	Measure    string            `json:"measure"`
	Aggregate  string            `json:"aggregate"`
	Unit       string            `json:"unit"`
	Better     string            `json:"better"`
	Value      float64           `json:"value"`
	Median     float64           `json:"median"`
	Runs       int               `json:"runs"`
	RunID      string            `json:"run_id"`
	Origin     string            `json:"origin"`
	Class      string            `json:"class"`
	Labels     map[string]string `json:"labels"`
	Compare    map[string]string `json:"compare"`
	TenantName string            `json:"tenant_name"`
	ShareToken string            `json:"share_token"`
	Machines   []struct {
		Count    int    `json:"count"`
		VCPU     int    `json:"vcpu"`
		Platform string `json:"platform"`
	} `json:"machines"`
}

type ratingPage struct {
	Data []ratingEntry `json:"data"`
	Meta struct {
		HasMore bool `json:"has_more"`
	} `json:"meta"`
}

// A package rating end to end on the simulation contour: two real runs of a
// rated package, the tenant rating and the global one over the recorded
// rows, the opt-in and status guards of the query, and the public switch.
func TestIntegrationPackRating(t *testing.T) {
	t.Parallel()

	e := packIntegrationServer(t)
	e.graphene.mu.Lock()
	e.graphene.registryURL = e.ts.URL
	e.graphene.packImage = "registry.test/interpreter:published"
	e.graphene.mu.Unlock()
	owner := e.person("dev@packrating.test", "Dev Rating")
	ten := e.tenant(owner, "Rating")
	tok := e.token(owner, ten)
	slug := ten.Slug
	root := e.person("root@example.com", "Root")
	e.member(ten, root, "admin")

	share := func(module string, files map[string][]byte) {
		r := e.req(http.MethodPost, "/api/v1/admin/packs:publish", publishBody(t, module, files), e.token(root, ten))
		if r.Status != http.StatusOK {
			e.problem(r, http.StatusConflict, "conflict", "pack_already_published")
		}
	}
	share("stroppy/std", treeFiles(t, "../../../packs/stroppy/std@v0"))
	share("stroppy/x", ratingFiles(t, "stroppy/x"))

	var res packRelease
	e.want(e.req(http.MethodPost, "/api/v1/t/"+slug+"/packs:publish", publishBody(t, slug+"/x", ratingFiles(t, slug+"/x")), tok),
		http.StatusOK, &res)
	require.True(t, res.OK, "%+v", res)

	base := "/api/v1/t/" + slug
	profile := e.yandexProfile(tok, slug)
	launch := func(test string, inputs map[string]any) string {
		var receipt struct{ ID uuid.UUID }
		e.want(e.req(http.MethodPost, base+"/runs", map[string]any{"test": test, "inputs": inputs, "provider_profile_id": profile, "bind": fixtureBind()}, tok),
			http.StatusCreated, &receipt)
		view := finishRunWithin(t, e, base, tok, receipt.ID.String(), 30*time.Second)
		if inputs["boom"] == true {
			require.Equal(t, "failed", view.Status)
		} else {
			require.Equal(t, "completed", view.Status)
		}

		return receipt.ID.String()
	}
	publish := func(id string, global bool) {
		var view runView
		e.want(e.req(http.MethodPatch, base+"/runs/"+id, map[string]any{"rating": map[string]bool{"tenant": true, "global": global}}, tok),
			http.StatusOK, &view)
	}
	tenantRating := func(token, query string) ratingPage {
		var page ratingPage
		e.want(e.req(http.MethodGet, base+"/packs/rating?"+query, nil, token), http.StatusOK, &page)

		return page
	}
	publicRating := func(query string) ratingPage {
		var page ratingPage
		e.want(e.req(http.MethodGet, "/api/v1/public/packs/rating?"+query, nil, ""), http.StatusOK, &page)

		return page
	}

	tenantTest := slug + "/x@v0/0.1.0/x"
	first := launch(tenantTest, map[string]any{"warehouses": 2})
	second := launch(tenantTest, map[string]any{"warehouses": 2})
	// Its author never opts it in: the warehouses-2 median counts two runs.
	launch(tenantTest, map[string]any{"warehouses": 2})
	wide := launch(tenantTest, map[string]any{"warehouses": 7})
	failed := launch(tenantTest, map[string]any{"warehouses": 2, "boom": true})

	// A launch ranks nothing until its author opts it in.
	require.Empty(t, tenantRating(tok, "owner="+slug+"&name=x").Data)
	for _, id := range []string{first, second, wide, failed} {
		publish(id, false)
	}

	t.Run("tenant rating: completed runs opted in", func(t *testing.T) {
		page := tenantRating(tok, "owner="+slug+"&name=x")
		require.Len(t, page.Data, 2)
		require.False(t, page.Meta.HasMore)

		top := page.Data[0]
		require.Equal(t, 1, top.Rank)
		require.Equal(t, slug+"/x@0.1.0", top.Pack)
		require.Equal(t, "x", top.Test)
		require.Equal(t, "tps_best", top.Key)
		require.Equal(t, "tps", top.Measure)
		require.Equal(t, "best", top.Aggregate)
		require.Equal(t, "reqps", top.Unit)
		require.Equal(t, "higher", top.Better)
		require.InDelta(t, 20, top.Value, 0)
		require.InDelta(t, 20, top.Median, 0)
		require.Equal(t, 2, top.Runs)
		require.Contains(t, []string{first, second}, top.RunID)
		require.Equal(t, "provisioned", top.Origin)
		require.Equal(t, map[string]string{"warehouses": "2"}, top.Compare)
		require.Equal(t, map[string]string{}, top.Labels)
		require.Empty(t, top.TenantName)
		require.Empty(t, top.ShareToken, "the tenant rating links into the tenant, not to a public report")
		// The machines of the run holding the value, as people read them.
		require.NotEmpty(t, top.Machines)
		require.Positive(t, top.Machines[0].Count)
		require.Positive(t, top.Machines[0].VCPU)

		other := page.Data[1]
		require.Equal(t, 1, other.Rank)
		require.Equal(t, map[string]string{"warehouses": "7"}, other.Compare)
		require.InDelta(t, 70, other.Value, 0)
		require.Equal(t, wide, other.RunID)
	})

	// The run list answers whole: every run with its card, the previous
	// comparable run read through the real query (same line, same scale).
	t.Run("the run list brings each run's card", func(t *testing.T) {
		type chip struct{ Input, Label, Value string }

		var list struct {
			Data []struct {
				ID   string `json:"id"`
				Card *struct {
					Title    string `json:"title"`
					System   []chip `json:"system"`
					Scale    []chip `json:"scale"`
					Score    *struct{ Measure, Better string }
					Previous *struct {
						RunID string  `json:"run_id"`
						Value float64 `json:"value"`
					} `json:"previous"`
				} `json:"card"`
			} `json:"data"`
		}

		e.want(e.req(http.MethodGet, base+"/runs?sort=created_at", nil, tok), http.StatusOK, &list)
		require.NotEmpty(t, list.Data)
		require.Nil(t, list.Data[0].Card, "a list that did not ask for cards has none")

		e.want(e.req(http.MethodGet, base+"/runs?sort=created_at&cards=en", nil, tok), http.StatusOK, &list)

		at := map[string]int{}
		for i := range list.Data {
			at[list.Data[i].ID] = i
		}

		card := list.Data[at[second]].Card
		require.NotNil(t, card)
		require.Equal(t, "x", card.Title)
		require.Equal(t, []chip{{"warehouses", "w", "2"}}, card.Scale)
		require.Empty(t, card.System, "the switch was left at its default")
		require.Equal(t, "tps", card.Score.Measure)
		require.NotNil(t, card.Previous)
		require.Equal(t, first, card.Previous.RunID)
		require.InDelta(t, 20, card.Previous.Value, 0)
		require.Nil(t, list.Data[at[first]].Card.Previous, "the first run has nothing before it")
		require.Nil(t, list.Data[at[wide]].Card.Previous, "no earlier run at 7 warehouses")
		require.Equal(t, []chip{{"boom", "b", "true"}}, list.Data[at[failed]].Card.System)
	})

	t.Run("filters narrow the rating and refusals name the input", func(t *testing.T) {
		require.Len(t, tenantRating(tok, "owner="+slug+"&name=x&rank=tps_best&period=all").Data, 2)
		require.Len(t, tenantRating(tok, "owner="+slug+"&name=x&rank=nope").Data, 0)
		require.Len(t, tenantRating(tok, "owner="+slug+"&name=x&test=nope").Data, 0)
		require.Len(t, tenantRating(tok, "owner="+slug+"&name=x&origin=brought").Data, 0)
		require.Len(t, tenantRating(tok, "owner="+slug+"&name=y").Data, 0)

		e.problem(e.req(http.MethodGet, base+"/packs/rating?owner=Bad&name=x", nil, tok), http.StatusUnprocessableEntity, "invalid")

		outsider := e.person("dev@outsider.test", "Outsider")
		foreign := e.tenant(outsider, "Foreign")
		foreignTok := e.token(outsider, foreign)

		var foreignPage ratingPage
		e.want(e.req(http.MethodGet, "/api/v1/t/"+foreign.Slug+"/packs/rating?owner="+slug+"&name=x", nil, foreignTok), http.StatusOK, &foreignPage)
		require.Len(t, foreignPage.Data, 0)
		e.problem(e.req(http.MethodGet, base+"/packs/rating?owner="+slug+"&name=x", nil, foreignTok), http.StatusNotFound, "not_found", "tenant_not_found")
	})

	t.Run("public rating: published runs of a system package only", func(t *testing.T) {
		require.Len(t, publicRating("name=x").Data, 0)

		systemTest := "stroppy/x@v0/0.1.0/x"
		shown := launch(systemTest, map[string]any{"warehouses": 5})
		// The author's own link for chosen readers, configs included: the
		// rating never hands it out.
		var private struct {
			ID    string `json:"id"`
			Token string `json:"token"`
		}
		e.want(e.req(http.MethodPost, base+"/runs/"+shown+":share", map[string]any{"scope": "configs"}, tok), http.StatusCreated, &private)
		publish(shown, true)
		launch(systemTest, map[string]any{"warehouses": 5})
		publish(launch("stroppy/x@v0/0.1.0/x", map[string]any{"warehouses": 5}), false)

		page := publicRating("name=x")
		require.Len(t, page.Data, 1)
		entry := page.Data[0]
		require.Equal(t, "stroppy/x@0.1.0", entry.Pack)
		require.Equal(t, "tps_best", entry.Key)
		require.InDelta(t, 50, entry.Value, 0)
		require.Equal(t, 1, entry.Runs)
		require.Equal(t, shown, entry.RunID)
		require.Equal(t, ten.Name, entry.TenantName)
		require.Equal(t, "provisioned", entry.Origin)
		// A published run opens its public report: the run's numbers and
		// how it was set up, shared on the author's behalf.
		require.NotEmpty(t, entry.ShareToken)
		require.NotEqual(t, private.Token, entry.ShareToken)
		require.Equal(t, entry.ShareToken, publicRating("name=x").Data[0].ShareToken)
		var report struct {
			Scope string `json:"scope"`
			Run   struct {
				ID string `json:"id"`
			} `json:"run"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/public/share/"+entry.ShareToken, nil, ""), http.StatusOK, &report)
		require.Equal(t, "metrics", report.Scope)
		// The author revokes the rating's link: the row keeps no link, and
		// the rating does not make another one behind the author's back.
		var shares struct {
			Data []struct {
				ID    string `json:"id"`
				Token string `json:"token"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, base+"/shares", nil, tok), http.StatusOK, &shares)
		for _, sh := range shares.Data {
			if sh.Token == entry.ShareToken {
				e.want(e.req(http.MethodDelete, base+"/shares/"+sh.ID, nil, tok), http.StatusNoContent, nil)
			}
		}
		require.Empty(t, publicRating("name=x").Data[0].ShareToken)
		// The public rating lists the line with its one published run.
		var rated struct {
			Data []struct {
				Name string `json:"name"`
				Runs int    `json:"runs"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/public/packs/rated?period=7d", nil, ""), http.StatusOK, &rated)
		runs := map[string]int{}
		for _, line := range rated.Data {
			runs[line.Name] = line.Runs
		}
		require.Equal(t, 1, runs["x"], "%+v", rated)
		e.problem(e.req(http.MethodGet, "/api/v1/public/packs/rated?period=2w", nil, ""), http.StatusUnprocessableEntity, "invalid")

		// The words of the ranked release read without a tenant.
		var words struct {
			Texts map[string]map[string]string `json:"texts"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/public/packs/texts?name=x&version=0.1.0", nil, ""), http.StatusOK, &words)
		require.Equal(t, "лучший", words.Texts["ru"]["ranks.tps_best"])
		require.Equal(t, "best", words.Texts["en"]["ranks.tps_best"])
		e.problem(e.req(http.MethodGet, "/api/v1/public/packs/texts?name=x&version=9.9.9", nil, ""), http.StatusNotFound, "not_found")
	})

	t.Run("the public switch closes the global rating", func(t *testing.T) {
		var settings struct {
			PublicRatingEnabled bool `json:"public_rating_enabled"`
		}
		rtok := e.token(root, ten)
		e.want(e.req(http.MethodPatch, "/api/v1/admin/settings", map[string]any{"public_rating_enabled": false}, rtok), http.StatusOK, &settings)
		e.problem(e.req(http.MethodGet, "/api/v1/public/packs/rating?name=x", nil, ""), http.StatusNotFound, "not_found", "public_rating_not_found")
		e.problem(e.req(http.MethodGet, "/api/v1/public/packs/rated", nil, ""), http.StatusNotFound, "not_found", "public_rating_not_found")
		e.problem(e.req(http.MethodGet, "/api/v1/public/packs/texts?name=x&version=0.1.0", nil, ""), http.StatusNotFound, "not_found", "public_rating_not_found")
		e.want(e.req(http.MethodPatch, "/api/v1/admin/settings", map[string]any{"public_rating_enabled": true}, rtok), http.StatusOK, &settings)
		require.True(t, settings.PublicRatingEnabled)
	})
}

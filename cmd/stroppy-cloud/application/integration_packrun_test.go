//go:build integration

package application

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A pack run end to end on the simulation contour: the registry publishes
// the package, the preparation pins its closure and mints the run's token
// into the tenant's Graphene namespace, the real client starts the run at
// the fake door, the real interpreter fetches the closure from the real
// registry door with that token, and the run comes back with its step.
// publishedPackFixture is a tenant with stroppy/stroppy and a package x
// published: x records tps and draws its result and row pages. A simulated
// pack run of it fetches its closure from the real server.
func publishedPackFixture(t *testing.T) (e *e2e, tok, slug string, release packRelease) {
	t.Helper()

	e = packIntegrationServer(t)
	owner := e.person("dev@packrun.test", "Dev Packrun")
	ten := e.tenant(owner, "Packrun")
	tok = e.token(owner, ten)
	slug = ten.Slug

	root := e.person("root@example.com", "Root")
	e.member(ten, root, "admin")
	publishSharedPart(t, e, e.token(root, ten))

	return e, tok, slug, publishFixturePack(t, e, tok, slug)
}

func publishFixturePack(t *testing.T, e *e2e, tok, slug string) packRelease {
	t.Helper()

	e.graphene.mu.Lock()
	e.graphene.registryURL = e.ts.URL
	e.graphene.packImage = "registry.test/interpreter:published"
	e.graphene.mu.Unlock()

	files := xFiles(t)
	files["test.star"] = bytes.Replace(files["test.star"], []byte(`role("db", count = 1)`),
		[]byte(`role("db", count = 3, zone_spread = 3)`), 1)
	files["test.star"] = bytes.Replace(files["test.star"], []byte("def stand(i, env):"),
		[]byte("report = file(\"report\", kind = \"json\", schema = {\"type\": \"object\"})\ndef stand(i, env):"), 1)
	files["test.star"] = bytes.Replace(files["test.star"], []byte("    ctx.sleep(seconds(0), step = s_run)"),
		[]byte(`    ctx.sleep(seconds(1), step = s_run)
    ctx.record({tps: 42})
    ctx.save(report, {"rows": 42})`), 1)
	files["test.star"] = bytes.Replace(files["test.star"], []byte("measures = [tps], run = run"),
		[]byte(`measures = [tps], files = [report], run = run, pages = pages(results = stat(tps.value()), row = grid(
            stat(tps.value()), fmt("stand", subject = cel("'warehouses ' + string(inputs.warehouses)"))))`), 1)
	// The row of the run table: the result and the stand the engine names
	// with a CEL expression over the run's inputs.
	files["test.star"] = bytes.Replace(files["test.star"], []byte("load(\"stroppy/stroppy@v1\", \"progress_of\")"),
		[]byte("load(\"stroppy/stroppy@v1\", \"progress_of\")\nload(\"@source\", \"cel\")\nload(\"@ui\", \"fmt\", \"grid\")\n"), 1)
	require.True(t, bytes.Contains(files["test.star"], []byte("fmt(\"stand\"")), "the row carries the stand's name")
	files["locales/en.json"] = bytes.Replace(files["locales/en.json"], []byte(`"measures.tps":"t"`),
		[]byte(`"measures.tps":"t","texts.stand":"{subject}","files.report":"Run report"`), 1)
	files["locales/ru.json"] = bytes.Replace(files["locales/ru.json"], []byte(`"measures.tps":"t"`),
		[]byte(`"measures.tps":"Измерение","texts.stand":"{subject}","files.report":"Отчёт прогона"`), 1)

	files["test.star"] = bytes.ReplaceAll(files["test.star"], []byte(`"acropack/x"`), []byte(`"`+slug+`/x"`))
	var published, release packRelease
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, slug+"/x", files), tok), 200, &published)
	require.True(t, published.OK, "%+v", published)
	e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/packs/"+slug+"/x/0.1.0", nil, tok), 200, &release)
	require.NotEmpty(t, release.ClosureSHA256)

	return release
}

func TestIntegrationPackRunMetadata(t *testing.T) {
	t.Parallel()

	e, base, tok, payload := packageFaultFixture(t)
	payload["note"] = "after the kernel update"
	var receipt runView
	e.want(e.req(http.MethodPost, base+"/runs", payload, tok), http.StatusCreated, &receipt)
	requireRecoveredPackage(t, e, base, tok, receipt.ID)
	path := base + "/runs/" + receipt.ID

	var patched struct {
		Notes  string
		Labels map[string]string
	}
	e.want(e.req(http.MethodGet, path, nil, tok), http.StatusOK, &patched)
	require.Equal(t, "after the kernel update", patched.Notes)
	e.want(e.req(http.MethodPatch, path, map[string]any{
		"notes": "# hi", "labels": map[string]string{"ci": "1"},
	}, tok), http.StatusOK, &patched)
	require.Equal(t, "# hi", patched.Notes)
	require.Equal(t, "1", patched.Labels["ci"])

	e.want(e.req(http.MethodPut, base+"/favorites/run/"+receipt.ID, nil, tok), http.StatusNoContent, nil)
	var list struct{ Data []runView }
	filtered := base + "/runs?status=completed&favorites=true&labels=ci:1&sort=measure&measure=tps&order=desc"
	e.want(e.req(http.MethodGet, filtered, nil, tok), http.StatusOK, &list)
	require.Len(t, list.Data, 1)
	require.Equal(t, receipt.ID, list.Data[0].ID)
	require.True(t, list.Data[0].IsFavorite)

	var facets struct{ Data []struct{ Field string } }
	e.want(e.req(http.MethodGet, base+"/runs:facets", nil, tok), http.StatusOK, &facets)
	require.NotEmpty(t, facets.Data)
	out := e.req(http.MethodGet, path+"/export?format=md", nil, tok)
	e.want(out, http.StatusOK, nil)
	require.Contains(t, string(out.Body), "# x")

	e.want(e.req(http.MethodDelete, base+"/favorites/run/"+receipt.ID, nil, tok), http.StatusNoContent, nil)
	e.want(e.req(http.MethodGet, filtered, nil, tok), http.StatusOK, &list)
	require.Empty(t, list.Data)
}

func TestIntegrationPackRun(t *testing.T) {
	t.Parallel()

	e, tok, slug, release := publishedPackFixture(t)

	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug

	var receipt struct {
		ID            uuid.UUID
		ClosureSHA256 string `json:"closure_sha256"`
	}
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/x@0.1.0", "inputs": map[string]int{"warehouses": 2}, "provider_profile_id": profileID, "bind": fixtureBind(),
	}, tok), 201, &receipt)
	require.Equal(t, release.ClosureSHA256, receipt.ClosureSHA256)
	require.Equal(t, "completed", finishRunWithin(t, e, base, tok, receipt.ID.String(), 30*time.Second).Status)

	stored, err := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx).ByID(e.ctx, receipt.ID)
	require.NoError(t, err)
	var input spec.PackRun
	require.NoError(t, json.Unmarshal(stored.RunSpec, &input))
	require.NoError(t, input.Validate())
	require.Equal(t, release.ClosureSHA256, input.Closure.SHA256)
	require.Len(t, input.Network.Subnets, 3)
	require.Equal(t, []string{"ru-central1-a", "ru-central1-d", "ru-central1-e"},
		[]string{input.Network.Subnets[0].Zone, input.Network.Subnets[1].Zone, input.Network.Subnets[2].Zone})

	var result spec.PackResult
	require.NoError(t, json.Unmarshal(stored.Result, &result))
	require.Equal(t, slug+"/x@0.1.0", result.Test)
	require.Len(t, result.Steps, 1)
	require.Equal(t, "run", result.Steps[0].Key)
	require.Nil(t, result.Failure)
	rows, err := repositories.NewResultRepo(e.app.infra.Postgres.TxDB).OfRun(e.ctx, receipt.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "tps", rows[0].Measure)
	require.InDelta(t, 42, rows[0].Value, 0)
	require.Equal(t, "reqps", rows[0].Unit)
	require.Equal(t, result.Rows[0].At.UTC().Truncate(time.Microsecond), rows[0].RecordedAt.UTC())
	require.Equal(t, "provisioned", rows[0].Origin)

	path := base + "/runs/" + receipt.ID.String()
	var timeline struct {
		Steps []struct {
			Key        string    `json:"key"`
			StartedAt  time.Time `json:"started_at"`
			FinishedAt time.Time `json:"finished_at"`
		} `json:"steps"`
	}
	e.want(e.req(http.MethodGet, path+"/timeline", nil, tok), http.StatusOK, &timeline)
	require.Len(t, timeline.Steps, 1)
	step := timeline.Steps[0]
	require.Equal(t, "run", step.Key)
	require.False(t, step.StartedAt.IsZero())
	require.False(t, step.FinishedAt.Before(step.StartedAt))

	var page struct {
		Widget struct {
			Kind string `json:"kind"`
		} `json:"widget"`
		Frames []struct {
			Frames []struct {
				Fields []struct {
					Values []float64 `json:"values"`
				} `json:"fields"`
			} `json:"frames"`
		} `json:"frames"`
		Texts map[string]string `json:"texts"`
	}
	e.want(e.req(http.MethodPost, path+"/pages/results:render", map[string]string{"locale": "ru"}, tok),
		http.StatusOK, &page)
	require.Equal(t, "stat", page.Widget.Kind)
	require.Equal(t, "Измерение", page.Texts["measures.tps"])
	require.Len(t, page.Frames, 1)
	require.Len(t, page.Frames[0].Frames, 1)
	require.Len(t, page.Frames[0].Frames[0].Fields, 1)
	require.Equal(t, []float64{42}, page.Frames[0].Frames[0].Fields[0].Values)

	// The run table sorts by what a package recorded: a measure's value.
	var byMeasure struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	e.want(e.req(http.MethodGet, base+"/runs?sort=measure&measure=tps&order=desc", nil, tok), http.StatusOK, &byMeasure)
	require.NotEmpty(t, byMeasure.Data)
	require.Equal(t, receipt.ID.String(), byMeasure.Data[0].ID)
	// A measure nobody recorded orders nothing; a malformed key is refused.
	e.want(e.req(http.MethodGet, base+"/runs?sort=measure&measure=unrecorded", nil, tok), http.StatusOK, nil)
	e.problem(e.req(http.MethodGet, base+"/runs?sort=measure&measure=Bad-Key", nil, tok), http.StatusUnprocessableEntity, "invalid")

	// The test knows the run it had, and the run list narrows to a test.
	var used struct {
		Usage struct {
			Runs    int `json:"runs"`
			LastRun *struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"last_run"`
		} `json:"usage"`
	}
	e.want(e.req(http.MethodGet, base+"/tests/"+slug+"/x", nil, tok), http.StatusOK, &used)
	require.Equal(t, 1, used.Usage.Runs)
	require.NotNil(t, used.Usage.LastRun)
	require.Equal(t, receipt.ID.String(), used.Usage.LastRun.ID)
	require.Equal(t, "completed", used.Usage.LastRun.Status)

	for query, want := range map[string]int{slug + "/x": 1, slug + "/other": 0} {
		e.want(e.req(http.MethodGet, base+"/runs?test="+url.QueryEscape(query), nil, tok), http.StatusOK, &byMeasure)
		require.Len(t, byMeasure.Data, want, query)
	}

	// A renamed profile is renamed in the runs it launched.
	var renamed struct{ Name string }
	e.want(e.req(http.MethodPatch, base+"/providers/"+profileID, map[string]any{"name": "yc-renamed"}, tok), http.StatusOK, &renamed)
	var named struct {
		Summary struct {
			Profile struct{ Name string } `json:"provider_profile"`
		} `json:"summary"`
	}
	e.want(e.req(http.MethodGet, path, nil, tok), http.StatusOK, &named)
	require.Equal(t, "yc-renamed", named.Summary.Profile.Name)

	// The run table: one surface of many runs in one call — the page once
	// per pinned test, the frames per run; an id that is no run of this
	// tenant is unavailable, and the rest of the set stands.
	address := slug + "/x@0.1.0"
	missing := uuid.NewString()
	type setRun struct {
		Frames []struct {
			Frames []struct {
				Fields []struct {
					Values []any `json:"values"`
				} `json:"fields"`
			} `json:"frames"`
		} `json:"frames"`
		Test        string `json:"test"`
		Unavailable bool   `json:"unavailable"`
	}
	var set struct {
		Pages map[string]struct {
			Widget struct {
				Kind string `json:"kind"`
			} `json:"widget"`
			Texts map[string]string `json:"texts"`
		} `json:"pages"`
		Runs map[string]setRun `json:"runs"`
	}
	e.want(e.req(http.MethodPost, base+"/runs:render", map[string]any{
		"runs": []string{receipt.ID.String(), missing}, "surface": "row", "locale": "ru",
	}, tok), http.StatusOK, &set)
	require.Len(t, set.Pages, 1)
	require.Equal(t, "grid", set.Pages[address].Widget.Kind)
	require.Equal(t, "Измерение", set.Pages[address].Texts["measures.tps"])
	require.Equal(t, "{subject}", set.Pages[address].Texts["texts.stand"])
	require.Len(t, set.Runs, 2)
	require.Equal(t, address, set.Runs[receipt.ID.String()].Test)
	require.False(t, set.Runs[receipt.ID.String()].Unavailable)

	// The result, then the stand's name computed over the run's inputs.
	done := set.Runs[receipt.ID.String()]
	require.Equal(t, []any{float64(42)}, done.Frames[0].Frames[0].Fields[0].Values)
	require.Equal(t, []any{"warehouses 2"}, done.Frames[1].Frames[0].Fields[0].Values)
	require.True(t, set.Runs[missing].Unavailable, "a run that is not there")
	require.Empty(t, set.Runs[missing].Frames)

	// Another tenant's member, another tenant's runs: nothing is read.
	outsider := e.person("stranger@packrun.test", "Stranger Packrun")
	other := e.tenant(outsider, "Strangers")
	stranger := e.token(outsider, other)
	var foreign struct {
		Runs map[string]setRun `json:"runs"`
	}
	e.want(e.req(http.MethodPost, "/api/v1/t/"+other.Slug+"/runs:render", map[string]any{
		"runs": []string{receipt.ID.String()}, "surface": "row",
	}, stranger), http.StatusOK, &foreign)
	require.True(t, foreign.Runs[receipt.ID.String()].Unavailable)

	// A list has its bounds at the door: a page of runs at most, the list surfaces only.
	e.problem(e.req(http.MethodPost, base+"/runs:render", map[string]any{"runs": []string{}, "surface": "row"}, tok),
		http.StatusUnprocessableEntity, "invalid")
	e.problem(e.req(http.MethodPost, base+"/runs:render", map[string]any{"runs": []string{receipt.ID.String()}, "surface": "results"}, tok),
		http.StatusUnprocessableEntity, "invalid")
}

// A file the test saves with ctx.save is a downloadable artifact of the run
// under the ref the result names: the real list and download handlers
// answer with its bytes, and the run's page reads it back through the
// production sources.
func TestIntegrationPackRunSavesFile(t *testing.T) {
	t.Parallel()

	e := packIntegrationServer(t)
	e.graphene.mu.Lock()
	e.graphene.registryURL = e.ts.URL
	e.graphene.packImage = "registry.test/interpreter:published"
	e.graphene.mu.Unlock()
	owner := e.person("dev@packfile.test", "Dev Packfile")
	ten := e.tenant(owner, "Packfile")
	tok := e.token(owner, ten)
	slug := ten.Slug
	root := e.person("root@example.com", "Root")
	e.member(ten, root, "admin")
	publishSharedPart(t, e, e.token(root, ten))

	files := xFiles(t)
	files["test.star"] = []byte(`
load("@test", "test", "input", "step", "measure", "file")
load("@source", "cel")
load("@ui", "pages", "section", "kv", "file_link", "checks", "code")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = seconds(1))
tps = measure("tps", unit = "reqps", better = "higher")
report = file("report", kind = "json")
def stand(i, env):
    return [role("db", count = 1)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
    ctx.save(report, {"name": "main", "tps": 42, "warehouses": i.warehouses})
    ctx.record({tps: 42})
x = test("acropack/x", "0.1.0", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps],
         files = [report], run = run,
         pages = pages(results = section("results", kv(fields = {"tps": report.at("$.tps")}), file_link(file = report),
                                           checks(report.at("$"), ok = cel("tps == 42"), label = "name"), code(report.at("$.name")))))
`)
	files["test.star"] = bytes.ReplaceAll(files["test.star"], []byte(`"acropack/x"`), []byte("\""+slug+"/x\""))
	files["locales/en.json"] = []byte(`{"title":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t","files.report":"report","sections.results":"results"}`)
	files["locales/ru.json"] = []byte(`{"title":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t","files.report":"отчёт","sections.results":"результаты"}`)
	var res packRelease
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, slug+"/x", files), tok), 200, &res)
	require.True(t, res.OK, "%+v", res)

	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug
	var receipt struct {
		ID uuid.UUID `json:"id"`
	}
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/x@0.1.0", "inputs": map[string]int{"warehouses": 2}, "provider_profile_id": profileID, "bind": fixtureBind(),
	}, tok), 201, &receipt)
	require.Equal(t, "completed", finishRunWithin(t, e, base, tok, receipt.ID.String(), 30*time.Second).Status)

	stored, err := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx).ByID(e.ctx, receipt.ID)
	require.NoError(t, err)
	var result spec.PackResult
	require.NoError(t, json.Unmarshal(stored.Result, &result))
	require.Len(t, result.Files, 1, "the saved file is in the run's result")
	file := result.Files[0]
	require.Equal(t, "report", file.Key)
	require.Equal(t, receipt.ID.String()+"-file-report", file.Name)
	want := `{"name":"main","tps":42,"warehouses":2}`

	path := base + "/runs/" + receipt.ID.String()
	var list struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Size int64  `json:"size_bytes"`
		} `json:"data"`
	}
	e.want(e.req(http.MethodGet, path+"/artifacts", nil, tok), http.StatusOK, &list)
	// The saved file and the machine's final network snapshot are listed.
	require.Len(t, list.Data, 2, "the saved file and the final snapshot: %+v", list.Data)
	require.Equal(t, file.Name, list.Data[0].Name)
	require.Equal(t, int64(len(want)), list.Data[0].Size)
	require.Equal(t, spec.SnapshotArtifactName(receipt.ID.String(), "final", "db-1"), list.Data[1].Name)

	// The harness decodes a JSON body; raw message keeps the bytes as sent.
	var got json.RawMessage
	e.want(e.req(http.MethodGet, path+"/artifacts/"+file.Name, nil, tok), http.StatusOK, &got)
	require.JSONEq(t, want, string(got))

	var page struct {
		Checks []struct {
			Items []map[string]any `json:"items"`
		} `json:"checks"`
		Frames []struct {
			Source struct {
				File string `json:"file"`
			} `json:"source"`
			Frames []struct {
				Fields []struct {
					Values any `json:"values"`
				} `json:"fields"`
			} `json:"frames"`
		} `json:"frames"`
	}
	e.want(e.req(http.MethodPost, path+"/pages/results:render", map[string]string{"locale": "en"}, tok), http.StatusOK, &page)
	// Three widgets read the file: the kv its tps, the checks the whole
	// document, the code block one text member (a run's tuning).
	require.Len(t, page.Frames, 3, "the page read the file: %+v", page.Frames)
	for _, frame := range page.Frames {
		require.Equal(t, "report", frame.Source.File)
	}
	assertJSON(t, "[42]", page.Frames[0].Frames[0].Fields[0].Values)
	assertJSON(t, `[{"name":"main","tps":42,"warehouses":2}]`, page.Frames[1].Frames[0].Fields[0].Values)
	assertJSON(t, `["main"]`, page.Frames[2].Frames[0].Fields[0].Values)
	require.Equal(t, []map[string]any{{"label": "main", "ok": true}}, page.Checks[0].Items,
		"the CEL check read the file's rows: %+v", page.Checks)
}

// A run that fails after it saved the file keeps it as a downloadable
// artifact of the run, and its page still reads it: a partial result.
// failingPackFixture is a tenant with a published package whose test saves
// a report and then fails: what a failed package run leaves behind.
func failingPackFixture(t *testing.T) (e *e2e, base, tok, slug, profileID string) {
	t.Helper()

	e = packIntegrationServer(t)
	e.graphene.mu.Lock()
	e.graphene.registryURL = e.ts.URL
	e.graphene.packImage = "registry.test/interpreter:published"
	e.graphene.mu.Unlock()
	owner := e.person("dev@packfail.test", "Dev Packfail")
	ten := e.tenant(owner, "Packfail")
	tok = e.token(owner, ten)
	slug = ten.Slug
	root := e.person("root@example.com", "Root")
	e.member(ten, root, "admin")
	publishSharedPart(t, e, e.token(root, ten))

	files := xFiles(t)
	files["test.star"] = []byte(`
load("@test", "test", "input", "step", "measure", "file", "failure")
load("@ui", "pages", "section", "kv")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = seconds(1))
tps = measure("tps", unit = "reqps", better = "higher")
report = file("report", kind = "json")
broken = failure("broken")
def stand(i, env):
    return [role("db", count = 1)]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s_run)
    ctx.save(report, {"tps": 7, "warehouses": i.warehouses})
    ctx.fail(broken)
x = test("acropack/x", "0.1.0", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps],
         files = [report], failures = [broken], run = run,
         pages = pages(results = section("results", kv(fields = {"tps": report.at("$.tps")}))))
`)
	files["test.star"] = bytes.ReplaceAll(files["test.star"], []byte(`"acropack/x"`), []byte("\""+slug+"/x\""))
	files["locales/en.json"] = []byte(`{"title":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t","files.report":"report","failures.broken":"broken","sections.results":"results"}`)
	files["locales/ru.json"] = []byte(`{"title":"x","inputs.warehouses":"w","steps.run":"r","measures.tps":"t","files.report":"отчёт","failures.broken":"сломан","sections.results":"результаты"}`)
	var res packRelease
	e.want(e.req("POST", "/api/v1/t/"+slug+"/packs:publish", publishBody(t, slug+"/x", files), tok), 200, &res)
	require.True(t, res.OK, "%+v", res)

	profileID = e.yandexProfile(tok, slug)
	base = "/api/v1/t/" + slug

	return e, base, tok, slug, profileID
}

func TestIntegrationPackRunSavesFileBeforeFailure(t *testing.T) {
	t.Parallel()

	e, base, tok, slug, profileID := failingPackFixture(t)
	var receipt struct {
		ID uuid.UUID `json:"id"`
	}
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/x@0.1.0", "inputs": map[string]int{"warehouses": 3}, "provider_profile_id": profileID, "bind": fixtureBind(),
	}, tok), 201, &receipt)
	require.Equal(t, "failed", finishRunWithin(t, e, base, tok, receipt.ID.String(), 30*time.Second).Status)

	stored, err := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx).ByID(e.ctx, receipt.ID)
	require.NoError(t, err)
	var result spec.PackResult
	require.NoError(t, json.Unmarshal(stored.Result, &result))
	require.Len(t, result.Files, 1, "the partial result keeps the saved file")
	require.Equal(t, "broken", result.Failure.Key)
	want := `{"tps":7,"warehouses":3}`
	path := base + "/runs/" + receipt.ID.String()
	var list struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	e.want(e.req(http.MethodGet, path+"/artifacts", nil, tok), http.StatusOK, &list)
	// The saved file outlives the failed run, beside the snapshot the
	// failure took of its machine.
	require.Len(t, list.Data, 2, "the saved file and the failure snapshot: %+v", list.Data)
	require.Equal(t, receipt.ID.String()+"-file-report", list.Data[0].Name)
	require.Equal(t, spec.SnapshotArtifactName(receipt.ID.String(), "failure", "db-1"), list.Data[1].Name)
	var got json.RawMessage
	e.want(e.req(http.MethodGet, path+"/artifacts/"+receipt.ID.String()+"-file-report", nil, tok), http.StatusOK, &got)
	require.JSONEq(t, want, string(got))
	var page struct {
		Frames []struct {
			Frames []struct {
				Fields []struct {
					Values []float64 `json:"values"`
				} `json:"fields"`
			} `json:"frames"`
		} `json:"frames"`
	}
	e.want(e.req(http.MethodPost, path+"/pages/results:render", map[string]string{"locale": "en"}, tok), http.StatusOK, &page)
	require.Len(t, page.Frames, 1, "the failed run's page read the file: %+v", page.Frames)
	require.Equal(t, []float64{7}, page.Frames[0].Frames[0].Fields[0].Values)
}

// assertJSON compares a decoded JSON value with a document, whatever number
// type the harness decoded it to.
func assertJSON(t *testing.T, want string, got any) {
	t.Helper()

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, want, string(raw))
}

// The local stand's shape: the background workers beside the test's own
// admission and projection, runs playing out over wall-clock time. A pack
// run there keeps its start, its steps and its results — never finished
// from a status alone, without what it went through.
func TestIntegrationPackRunBesideWorkers(t *testing.T) {
	t.Parallel()

	e, tok, slug, release := publishedPackFixture(t)
	e.graphene.mu.Lock()
	e.graphene.speed = 10
	e.graphene.mu.Unlock()
	e.app.startWorkers()

	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug
	for _, warehouses := range []int{3, 2, 7, 5, 11} {
		var receipt struct {
			ID            uuid.UUID
			ClosureSHA256 string `json:"closure_sha256"`
		}
		e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
			"test": slug + "/x@0.1.0", "inputs": map[string]int{"warehouses": warehouses}, "provider_profile_id": profileID, "bind": fixtureBind(),
		}, tok), http.StatusCreated, &receipt)
		require.Equal(t, release.ClosureSHA256, receipt.ClosureSHA256)

		var done struct {
			Status     string     `json:"status"`
			StartedAt  *time.Time `json:"started_at"`
			FinishedAt *time.Time `json:"finished_at"`
		}
		path := base + "/runs/" + receipt.ID.String()
		eventually(t, 60*time.Second, func() bool {
			e.app.services.Runs.AdmitQueued(e.ctx)
			e.app.services.Projector.Tick(e.ctx)
			e.want(e.req(http.MethodGet, path, nil, tok), http.StatusOK, &done)
			return done.Status == "completed" || done.Status == "failed" || done.Status == "cancelled"
		})
		require.Equal(t, "completed", done.Status, "run %s", receipt.ID)
		require.NotNil(t, done.StartedAt, "run %s started", receipt.ID)
		require.False(t, done.StartedAt.After(*done.FinishedAt))

		var results struct {
			Items []struct {
				Measure string  `json:"measure"`
				Value   float64 `json:"value"`
			} `json:"items"`
		}
		e.want(e.req(http.MethodGet, path+"/results", nil, tok), http.StatusOK, &results)
		require.Len(t, results.Items, 1, "run %s recorded its result", receipt.ID)
		require.Equal(t, "tps", results.Items[0].Measure)
		require.InDelta(t, 42, results.Items[0].Value, 0)
	}

	// The runs differ in what they were given: the comparison names the
	// input, and nothing else of theirs differs.
	var first, second struct {
		ID string `json:"id"`
	}
	var recent struct {
		Data []struct {
			ID        string `json:"id"`
			CreatedAt string `json:"created_at"`
		} `json:"data"`
	}
	e.want(e.req(http.MethodGet, base+"/runs?sort=created_at&order=asc", nil, tok), http.StatusOK, &recent)
	require.GreaterOrEqual(t, len(recent.Data), 2)
	first.ID, second.ID = recent.Data[0].ID, recent.Data[1].ID

	var cmp struct {
		SpecDiff map[string]struct {
			Changes []struct {
				Path string `json:"path"`
				Op   string `json:"op"`
				A    any    `json:"a"`
				B    any    `json:"b"`
			} `json:"changes"`
		} `json:"spec_diff"`
	}
	e.want(e.req(http.MethodPost, base+"/compare", map[string]any{"run_ids": []string{first.ID, second.ID}}, tok),
		http.StatusOK, &cmp)
	require.Empty(t, cmp.SpecDiff[first.ID], "the baseline differs from nothing")
	require.Equal(t, "3", cmp.SpecDiff[second.ID].Changes[0].A, "inputs.warehouses: %+v", cmp.SpecDiff)
	require.Equal(t, "2", cmp.SpecDiff[second.ID].Changes[0].B)
	require.Len(t, cmp.SpecDiff[second.ID].Changes, 1, "the same test, the same closure")
}

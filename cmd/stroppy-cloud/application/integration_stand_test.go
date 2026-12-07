//go:build integration

package application

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
)

/*
LOCAL STAND: the whole server, clickable, with nothing installed — the
real application over testcontainers Postgres, VictoriaLogs and
VictoriaMetrics, the Graphene door running the real pipelines on a clock,
dev-mode login. Start it with

	STROPPY_LOCAL_STAND=1 go test -tags integration ./cmd/stroppy-cloud/application \
	  -run TestLocalStand -timeout 0 -v

then open the SPA (or point the Vite dev server) at the printed address and
log in with a dev token. Runs play out `speed` times faster than real time
(STROPPY_LOCAL_STAND_SPEED, default 10); a run's `sim` label picks what goes
wrong (see parseSimLabel). Ctrl+C stops it.
*/
func TestLocalStand(t *testing.T) {
	if os.Getenv("STROPPY_LOCAL_STAND") == "" {
		t.Skip("set STROPPY_LOCAL_STAND=1 to start the local stand")
	}
	addr := envOr("STROPPY_LOCAL_STAND_ADDR", "127.0.0.1:18347")
	speed, err := strconv.ParseFloat(envOr("STROPPY_LOCAL_STAND_SPEED", "10"), 64)
	if err != nil || speed <= 0 {
		t.Fatalf("STROPPY_LOCAL_STAND_SPEED: %q", os.Getenv("STROPPY_LOCAL_STAND_SPEED"))
	}
	e := e2eServerWith(t, e2eOptions{
		Speed: speed, Addr: addr, PublicURL: "http://" + addr,
		DevUsers: []string{"dev=dev@stroppy.local=Developer", "admin=root@example.com=Admin", "viewer=viewer@stroppy.local=Viewer"},
	})
	e.graphene.labelScenarios = true
	e.app.startWorkers()
	slug := seedStand(t, e)
	packRun := seedStandPack(t, e, slug)

	fmt.Printf(`
  stroppy-cloud local stand is up

    server   http://%s   (API /api/v1, SPA /)
    tokens   dev (tenant owner) · admin (platform admin) · viewer (invited viewer)
    tenant   %s
    package  http://%s/t/%s/runs/%s/results
    speed    %gx real time
    stores   VictoriaLogs %s · VictoriaMetrics %s

  pick a failure with a run label, e.g.  sim=fail-segment:main  sim=hold:segment.started  sim=tps:900
  Ctrl+C stops the stand.

`, addr, slug, addr, slug, packRun, speed, victoriaLogsURL, victoriaMetricsURL)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// seedStand prepares a tenant the way a person would through the UI: a
// verified provider, a database, a workload, a test, the examples, and a
// few runs in different states.
func seedStand(t *testing.T, e *e2e) string {
	t.Helper()
	tok := "dev"
	var tn struct {
		Slug string `json:"slug"`
	}
	e.want(e.req(http.MethodPost, "/api/v1/tenants", map[string]any{"name": "demo"}, tok), http.StatusCreated, &tn)
	base := "/api/v1/t/" + tn.Slug
	e.want(e.req(http.MethodPost, "/api/v1/tenants/"+tn.Slug+"/invites", map[string]any{"email": "viewer@stroppy.local", "role": "viewer"}, tok), http.StatusCreated, nil)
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
	// What the old gallery cloned into the library: a database and a
	// workload of the old path (a suite follows, of the test created below).
	// The gallery of 0.8 is tests of the shipped packages; these stay until
	// the old path goes.
	e.want(e.req(http.MethodPost, base+"/databases", map[string]any{
		"name": "Example: PostgreSQL 17 single", "kind": "postgres", "version": "17",
		"params": map[string]any{"version": "17"},
	}, tok), http.StatusCreated, nil)
	e.want(e.req(http.MethodPost, base+"/workloads", map[string]any{
		"name": "Example: TPC-C smoke", "stroppy_version": catalog.StroppyRelease, "protocol": "pg",
		"segments": []any{map[string]any{
			"name": "main", "workload": map[string]any{"script": "tpcc/tx", "scale_factor": 1},
			"run": map[string]any{"vus": 8, "duration": "5m"},
		}},
	}, tok), http.StatusCreated, nil)
	var db, wl, test struct {
		ID string `json:"id"`
	}
	e.want(e.req(http.MethodPost, base+"/databases", map[string]any{"name": "pg-ha", "kind": "postgres", "version": "17", "params": map[string]any{"version": "17", "replicas": 1, "haproxy": 1}}, tok), http.StatusCreated, &db)
	e.want(e.req(http.MethodPost, base+"/workloads", map[string]any{
		"name": "tpcc 5m", "stroppy_version": catalog.StroppyRelease, "protocol": "pg",
		"segments": []any{
			map[string]any{"name": "warmup", "workload": map[string]any{"script": "tpcc/tx", "scale_factor": 1}, "run": map[string]any{"vus": 4, "duration": "1m"}},
			map[string]any{"name": "main", "workload": map[string]any{"script": "tpcc/tx", "scale_factor": 1}, "run": map[string]any{"vus": 16, "duration": "5m"}},
		},
		"options": map[string]any{"baseline": map[string]any{"enabled": true, "tiers": []any{"noop"}, "quick": true}},
	}, tok), http.StatusCreated, &wl)
	e.want(e.req(http.MethodPost, base+"/tests", map[string]any{
		"name": "pg ha tpcc", "database": map[string]any{"ref": map[string]any{"id": db.ID}}, "workload": map[string]any{"ref": map[string]any{"id": wl.ID}},
		"provider_profile_id": prof.ID, "keep": "2h",
		"sizes": map[string]any{"db": map[string]any{"size": "S"}, "db-replica": map[string]any{"size": "S"}, "proxy": map[string]any{"size": "XS"}, "runner": map[string]any{"size": "S"}},
	}, tok), http.StatusCreated, &test)
	e.want(e.req(http.MethodPost, base+"/suites", map[string]any{
		"name":        "Example: PostgreSQL vs CockroachDB",
		"tests":       []any{map[string]any{"ref": map[string]any{"id": test.ID}}},
		"axes":        map[string]any{"sizes": []any{map[string]any{"db": map[string]any{"size": "S"}, "runner": map[string]any{"size": "S"}}, map[string]any{"db": map[string]any{"size": "M"}, "runner": map[string]any{"size": "S"}}}},
		"concurrency": 1,
	}, tok), http.StatusCreated, nil)
	for _, launch := range []map[string]any{
		{"name": "baseline run", "labels": map[string]any{"sim": "tps:1180"}},
		{"name": "faster candidate", "labels": map[string]any{"sim": "tps:1320"}},
		{"name": "broken segment", "labels": map[string]any{"sim": "fail-segment:main"}},
		{"name": "live run (held)", "labels": map[string]any{"sim": "hold:segment.finished"}},
	} {
		e.want(e.req(http.MethodPost, base+"/tests/"+test.ID+":launch", launch, tok), http.StatusCreated, nil)
	}
	return tn.Slug
}

// seedStandPack creates a pinned run via the same registry and admission
// APIs as a customer. The fixture is local to this test server.
func seedStandPack(t *testing.T, e *e2e, slug string) string {
	t.Helper()
	e.graphene.mu.Lock()
	e.graphene.registryURL = e.ts.URL
	e.graphene.packImage = "registry.test/interpreter:published"
	e.graphene.mu.Unlock()

	base := "/api/v1/t/" + slug
	var profiles struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	e.want(e.req(http.MethodGet, base+"/providers", nil, "dev"), http.StatusOK, &profiles)
	if len(profiles.Data) != 1 {
		t.Fatalf("browser fixture needs one provider, got %d", len(profiles.Data))
	}

	publishStroppy(t, e)

	files := xFiles()
	files["pack.star"] = bytes.ReplaceAll(files["pack.star"], []byte("acropack/x"), []byte(slug+"/x"))
	files["pack.star"] = bytes.ReplaceAll(files["pack.star"], []byte(`deps = {"stroppy/std@v0": "0.12.0"}, `), nil)
	files["x.star"] = []byte(`
load("@ui", "column")
warehouses = input.int("warehouses", min = 1, default = 1)
s_run = step("run", expected = seconds(1))
tps = measure("tps", unit = "reqps", better = "higher")
report = file("report", kind = "json", schema = {"type": "object"})
def stand(i, env):
    return [role("runner", size = "s", generator = True)]
def run(ctx, i, st):
    ctx.step(s_run)
    ctx.sleep(seconds(1))
    ctx.record({tps: 30 + i.warehouses})
    ctx.save(report, {"assertions": [{"name": "rows", "ok": True}, {"name": "index", "ok": False}]})
x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], files = [report], run = run,
         ranks = [rank("tps_best", tps, aggregate = "best", compare_by = [warehouses])],
         pages = pages(
            # The row of the run table, as a package on std declares it.
            row = {
                column("subject"): fmt("stand", subject = cel("'demo/x@0.1.0 · ' + string(inputs.warehouses) + ' warehouses'")),
                column("workload"): fmt("workload", workload = "x"),
                column("result"): grid(stat(tps.value()), sparkline(tps.series())),
            },
            results = grid(stat(tps.value()), checks(report.at("$.assertions[*]"), ok = cel("ok"), label = "name"),
                                      file_link(report)), overview = stat(tps.value()), sidebar = [warehouses]))
`)

	files["locales/en.json"] = []byte(`{"tests.x":"Browser fixture","inputs.warehouses":"Warehouses","steps.run":"Measurement","measures.tps":"Measured rate","files.report":"Run report","ranks.tps_best":"Best measured rate","texts.stand":"{subject}","texts.workload":"{workload}","columns.subject":"Stand","columns.workload":"Load","columns.result":"Result"}`)
	files["locales/ru.json"] = []byte(`{"tests.x":"Браузерная проверка","inputs.warehouses":"Склады","steps.run":"Замер","measures.tps":"Измеренная скорость","files.report":"Отчёт прогона","ranks.tps_best":"Лучшая измеренная скорость","texts.stand":"{subject}","texts.workload":"{workload}","columns.subject":"Стенд","columns.workload":"Нагрузка","columns.result":"Результат"}`)
	var published packRelease
	e.want(e.req(http.MethodPost, base+"/packs:publish", publishBody(t, slug+"/x", files), "dev"), http.StatusOK, &published)
	if !published.OK {
		t.Fatalf("publish browser fixture: %+v", published)
	}

	// The first run is the fixture; the next two give its rating more lines.
	var receipt struct {
		ID string `json:"id"`
	}
	for _, warehouses := range []int{3, 2, 7} {
		e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
			"test": slug + "/x@v0/0.1.0/x", "provider_profile_id": profiles.Data[0].ID, "inputs": map[string]int{"warehouses": warehouses},
		}, "dev"), http.StatusCreated, &receipt)
		finishRunWithin(t, e, base, "dev", receipt.ID, 30*time.Second)
	}

	return receipt.ID
}

// The stand's own sequence — its runs and its package launched while the
// background workers already project — keeps every package run's start,
// steps and results. A run seen finished by its status alone, without what
// it went through, loses them.
func TestIntegrationStandPackageRunsKeepTheirStart(t *testing.T) {
	t.Parallel()

	e := packIntegrationServerWith(t, e2eOptions{
		Speed: 10, Addr: "127.0.0.1:0", PublicURL: "http://127.0.0.1:0",
		DevUsers: []string{"dev=dev@stroppy.local=Developer"},
	})
	e.app.startWorkers()
	slug := seedStand(t, e)
	seedStandPack(t, e, slug)

	var runs struct {
		Data []struct {
			ID         string     `json:"id"`
			Pack       *struct{}  `json:"pack"`
			Status     string     `json:"status"`
			StartedAt  *time.Time `json:"started_at"`
			FinishedAt *time.Time `json:"finished_at"`
		} `json:"data"`
	}
	e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/runs", nil, "dev"), http.StatusOK, &runs)
	checked := 0
	for _, run := range runs.Data {
		if run.Pack == nil {
			continue
		}

		checked++
		require.Equal(t, "completed", run.Status, "run %s", run.ID)
		require.NotNil(t, run.StartedAt, "run %s started", run.ID)
		require.False(t, run.StartedAt.After(*run.FinishedAt), "run %s finished after its start", run.ID)
		var results struct {
			Items []struct {
				Measure string  `json:"measure"`
				Value   float64 `json:"value"`
			} `json:"items"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/runs/"+run.ID+"/results", nil, "dev"), http.StatusOK, &results)
		require.Len(t, results.Items, 1, "run %s recorded its result", run.ID)
	}
	require.Equal(t, 3, checked)
}

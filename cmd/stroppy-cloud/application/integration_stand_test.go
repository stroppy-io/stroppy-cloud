//go:build integration

package application

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/transport/ws"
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

	// A hold keeps a run where its first milestone of that name opens: a
	// live step to look at in the browser. It starts after the seeding, whose
	// own run has to end (STROPPY_LOCAL_STAND_HOLD).
	e.graphene.hold(envOr("STROPPY_LOCAL_STAND_HOLD", ""))

	fmt.Printf(`
  stroppy-cloud local stand is up

    server   http://%s   (API /api/v1, SPA /)
    tokens   dev (tenant owner) · admin (platform admin) · viewer (invited viewer)
    tenant   %s
    package  http://%s/t/%s/runs/%s/results
    speed    %gx real time
    stores   VictoriaLogs %s · VictoriaMetrics %s

  pick a failure with a run label, e.g.  sim=fail-segment:main  sim=hold:segment.started  sim=tps:900
  STROPPY_LOCAL_STAND_HOLD=<milestone> holds every run right after it, e.g. step.started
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

// seedStand creates the demo tenant, invites its viewer and verifies its provider.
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
	// The verification is a replayed pipeline: at the stand's speed it takes
	// seconds, more on a loaded machine.
	eventually(t, 60*time.Second, func() bool {
		e.want(e.req(http.MethodGet, base+"/providers/"+prof.ID, nil, tok), http.StatusOK, &prof)
		return prof.Status == "ready"
	})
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

	files := xFiles(t)
	files["pack.star"] = bytes.ReplaceAll(files["pack.star"], []byte("acropack/x"), []byte(slug+"/x"))
	files["pack.star"] = bytes.ReplaceAll(files["pack.star"], []byte(`deps = {"stroppy/std@v0": "`+stdVersion(t)+`"}, `), nil)
	files["x.star"] = []byte(`
load("@ui", "column", "tabs")
load("@source", "metric")
load("@test", "pick")
# What the run list shows of the run: the system under test, the scale, the load.
engine = input.choice("engine", ["sim"], default = "sim", facet = "system")
warehouses = input.int("warehouses", min = 1, default = 1, facet = "scale")
measurement = input.duration("measurement", min = seconds(1), default = seconds(1), facet = "workload")
# Progress as stroppy reports it: a live step shows its share of work.
s_run = step("run", expected = lambda i: i.measurement,
             progress = progress(ratio = metric("max(stroppy_progress_ratio)"),
                                 activities = metric("stroppy_progress_current and stroppy_progress_activity_active > 0")))
# The live series of the rate is the platform's, as stroppy/std reads it.
tps = measure("tps", unit = "reqps", better = "higher", series = metric("sum(stroppy_tps)"))
latency = measure("latency", unit = "ms", better = "lower")
report = file("report", kind = "json", schema = {"type": "object"})
def stand(i, env):
    return [role("runner", generator = True)]
def run(ctx, i, st):
    ctx.sleep(i.measurement, step = s_run)
    ctx.record({tps: 30 + i.warehouses, latency: 20 + i.warehouses})
    ctx.save(report, {"assertions": [{"name": "rows", "ok": True}, {"name": "index", "ok": False}]})
x = test("x", inputs = [engine, warehouses, measurement], stand = stand, steps = [s_run], measures = [tps, latency], files = [report], run = run,
         score = tps, system = "Simulated engine",
         ranks = [rank("tps_best", tps, aggregate = "best", compare_by = [warehouses])],
         pages = pages(
            # The row of the run table, as a package on std declares it.
            row = {
                column("subject"): fmt("stand", subject = cel("'demo/x@0.1.0 · ' + string(inputs.warehouses) + ' warehouses'")),
                column("workload"): fmt("workload", workload = "x"),
                column("result"): grid(stat(tps.value()), sparkline(tps.series())),
                column("measured_latency"): stat(latency.value()),
            },
            results = grid(stat(tps.value()), checks(report.at("$.assertions[*]"), ok = cel("ok"), label = "name"),
                                      file_link(report)),
            overview = tabs(("rate", stat(tps.value())), ("delay", stat(latency.value()))),
            sidebar = [warehouses]),
         # What the Metrics tab opens with, as a package on std declares it.
         metrics = [pick("tps", name = "stroppy_tps"),
                    # Several lines of one expression: a label each one sets tells them apart.
                    pick("rates", expr = 'label_replace(stroppy_tps, "rate", "transactions", "", "") or '
                         + 'label_replace(stroppy_queries_per_second, "rate", "queries", "", "")'),
                    pick("cpu", name = "docker.container.cpu.percent"), pick("memory", name = "docker.container.memory.bytes")])
`)

	files["locales/en.json"] = []byte(`{"tests.x":"Browser fixture","inputs.engine":"Engine","inputs.engine.sim":"Simulated engine","inputs.warehouses":"Warehouses","inputs.measurement":"Measurement duration","steps.run":"Measurement","measures.tps":"Measured rate","needs.tps":"the measurement has to finish","measures.latency":"Measured latency","columns.measured_latency":"Measured latency","files.report":"Run report","ranks.tps_best":"Best measured rate","texts.stand":"{subject}","texts.workload":"{workload}","tabs.rate":"Rate","tabs.delay":"Latency","metrics.tps":"Transactions per second","metrics.rates":"Rates of the workload","metrics.cpu":"Processor load, %","metrics.memory":"Memory","columns.subject":"Stand","columns.workload":"Load","columns.result":"Result"}`)
	files["locales/ru.json"] = []byte(`{"tests.x":"Браузерная проверка","inputs.engine":"Движок","inputs.engine.sim":"Симулированный движок","inputs.warehouses":"Склады","inputs.measurement":"Длительность замера","steps.run":"Замер","measures.tps":"Измеренная скорость","needs.tps":"замер должен дойти до конца","measures.latency":"Измеренная задержка","columns.measured_latency":"Измеренная задержка","files.report":"Отчёт прогона","ranks.tps_best":"Лучшая измеренная скорость","texts.stand":"{subject}","texts.workload":"{workload}","tabs.rate":"Скорость","tabs.delay":"Задержка","metrics.tps":"Транзакций в секунду","metrics.rates":"Скорости нагрузки","metrics.cpu":"Загрузка процессора, %","metrics.memory":"Память","columns.subject":"Стенд","columns.workload":"Нагрузка","columns.result":"Результат"}`)
	var published packRelease
	e.want(e.req(http.MethodPost, base+"/packs:publish", publishBody(t, slug+"/x", files), "dev"), http.StatusOK, &published)
	if !published.OK {
		t.Fatalf("publish browser fixture: %+v", published)
	}

	seedMatrixOnStand(t, e, slug, "dev", profiles.Data[0].ID, slug+"/x@0.1.0/x", "runner")

	// The first run is the fixture; the next two give its rating more lines.
	var receipt struct {
		ID string `json:"id"`
	}
	for _, warehouses := range []int{3, 2, 7} {
		e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
			"test": slug + "/x@v0/0.1.0/x", "provider_profile_id": profiles.Data[0].ID, "bind": fixtureBind(), "inputs": map[string]int{"warehouses": warehouses},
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
			ID        string    `json:"id"`
			CreatedAt time.Time `json:"created_at"`
			Pack      *struct {
				Test string `json:"test"`
			} `json:"pack"`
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
		var measures []string
		for _, result := range results.Items {
			measures = append(measures, result.Measure)
		}
		require.ElementsMatch(t, []string{"tps", "latency"}, measures, "run %s recorded both measures", run.ID)

		var metrics struct {
			Data []struct {
				Name string `json:"name"`
				Kind string `json:"kind"`
			} `json:"data"`
		}
		e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/runs/"+run.ID+"/metrics:names", nil, "dev"), http.StatusOK, &metrics)
		kinds := map[string]string{}
		for _, m := range metrics.Data {
			kinds[m.Name] = m.Kind
		}
		require.Equal(t, map[string]string{
			"stroppy_fixture_queue_depth": "unknown", "stroppy_tps": "unknown", "stroppy_queries_per_second": "unknown",
		}, kinds, "VictoriaMetrics holds the platform series; a rising gauge is not identified as a counter")

		// The row's sparkline reads the live rate over the run, not the one
		// recorded result.
		var rows struct {
			Runs map[string]struct {
				Frames []struct {
					Source struct {
						Kind string `json:"kind"`
					} `json:"source"`
					Frames []struct {
						Fields []struct {
							Values []any `json:"values"`
						} `json:"fields"`
					} `json:"frames"`
				} `json:"frames"`
			} `json:"runs"`
		}
		e.want(e.req(http.MethodPost, "/api/v1/t/"+slug+"/runs:render",
			map[string]any{"runs": []string{run.ID}, "surface": "row", "locale": "en"}, "dev"), http.StatusOK, &rows)
		points := 0
		for _, frame := range rows.Runs[run.ID].Frames {
			if frame.Source.Kind == "measure_series" {
				for _, f := range frame.Frames {
					points += len(f.Fields[0].Values)
				}
			}
		}
		require.Greater(t, points, 1, "the row's series is the run's live rate")

		var drawn struct{ Fn string }
		seriesPath := "/api/v1/t/" + slug + "/runs/" + run.ID + "/metrics:series?name=stroppy_fixture_queue_depth"
		e.want(e.req(http.MethodGet, seriesPath, nil, "dev"), http.StatusOK, &drawn)
		require.Equal(t, "value", drawn.Fn)
		e.want(e.req(http.MethodGet, seriesPath+"&fn=rate", nil, "dev"), http.StatusOK, &drawn)
		require.Equal(t, "rate", drawn.Fn)

		var raw struct{ Status string }
		rawPath := "/api/v1/t/" + slug + "/runs/" + run.ID + "/metrics:raw"
		e.want(e.req(http.MethodPost, rawPath, map[string]string{"query": "stroppy_fixture_queue_depth"}, "dev"), http.StatusOK, &raw)
		require.Equal(t, "success", raw.Status)

		var journal struct {
			Data []struct {
				Message string
				Role    string
				Machine string
				Phase   string
			}
		}
		logsPath := "/api/v1/t/" + slug + "/runs/" + run.ID + "/logs?role=runner&machine=runner-1&level=info&stream=agent"
		e.want(e.req(http.MethodGet, logsPath, nil, "dev"), http.StatusOK, &journal)
		require.Len(t, journal.Data, 1, "the package fixture's agent log is visible with all three filters")
		require.Equal(t, "Simulated agent ready", journal.Data[0].Message)
		require.Equal(t, "runner", journal.Data[0].Role)
		require.Equal(t, "runner-1", journal.Data[0].Machine)

		window := url.Values{"start": {run.StartedAt.Format(time.RFC3339Nano)}, "end": {run.FinishedAt.Format(time.RFC3339Nano)}}
		window.Set("phase", "teardown")
		e.want(e.req(http.MethodGet, logsPath+"&"+window.Encode(), nil, "dev"), http.StatusOK, &journal)
		require.Empty(t, journal.Data, "the provisioning log must not match teardown even with explicit bounds")
		window.Set("phase", "provisioning,teardown")
		e.want(e.req(http.MethodGet, logsPath+"&"+window.Encode(), nil, "dev"), http.StatusOK, &journal)
		require.Len(t, journal.Data, 1)
		require.Equal(t, "provisioning", journal.Data[0].Phase)

		var page struct {
			Widget struct {
				Kind string `json:"kind"`
				Tabs []struct {
					Key string `json:"key"`
				} `json:"tabs"`
			} `json:"widget"`
		}
		e.want(e.req(http.MethodPost, "/api/v1/t/"+slug+"/runs/"+run.ID+"/pages/overview:render",
			map[string]any{"tabs": map[string]string{"overview": "delay"}}, "dev"), http.StatusOK, &page)
		require.Equal(t, "tabs", page.Widget.Kind)
		require.Len(t, page.Widget.Tabs, 2)
		require.Equal(t, "delay", page.Widget.Tabs[1].Key)
	}
	require.Equal(t, 3, checked)

	path := "/api/v1/t/" + slug + "/runs"
	values := url.Values{"pack_test": {slug + "/x@0.1.0/x"}, "sort": {"created_at"}, "order": {"desc"}}
	pinned := runs
	pinned.Data = nil
	e.want(e.req(http.MethodGet, path+"?"+values.Encode(), nil, "dev"), http.StatusOK, &pinned)
	require.Len(t, pinned.Data, 3)
	require.NotNil(t, pinned.Data[0].Pack)
	require.Equal(t, values.Get("pack_test"), pinned.Data[0].Pack.Test)

	values.Set("created_before", pinned.Data[0].CreatedAt.Format(time.RFC3339Nano))
	values.Set("limit", "1")
	previous := pinned
	previous.Data = nil
	e.want(e.req(http.MethodGet, path+"?"+values.Encode(), nil, "dev"), http.StatusOK, &previous)
	require.Len(t, previous.Data, 1)
	require.Equal(t, pinned.Data[1].ID, previous.Data[0].ID)

	var profiles struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/providers", nil, "dev"), http.StatusOK, &profiles)
	require.Len(t, profiles.Data, 1)
	launchBody := map[string]any{
		"test": slug + "/x@0.1.0/x", "provider_profile_id": profiles.Data[0].ID, "bind": fixtureBind(),
		"inputs": map[string]any{"warehouses": 3, "measurement": "25m"},
	}
	var active runView
	e.want(e.req(http.MethodPost, path, launchBody, "dev"), http.StatusCreated, &active)
	runPath := path + "/" + active.ID
	eventually(t, 15*time.Second, func() bool {
		e.want(e.req(http.MethodGet, runPath, nil, "dev"), http.StatusOK, &active)
		return active.Status == "running"
	})
	e.want(e.req(http.MethodPost, runPath+":cancel", nil, "dev"), http.StatusOK, &active)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("last projected status: %s", active.Status)
		}
	})
	eventually(t, 15*time.Second, func() bool {
		e.want(e.req(http.MethodGet, runPath, nil, "dev"), http.StatusOK, &active)
		return active.Status == "cancelled"
	})

	var shellRun runView
	e.want(e.req(http.MethodPost, path, launchBody, "dev"), http.StatusCreated, &shellRun)
	shellPath := path + "/" + shellRun.ID
	eventually(t, 20*time.Second, func() bool {
		var overview struct {
			Machines []struct {
				Name    string `json:"name"`
				AgentID string `json:"agent_id"`
			}
		}
		e.want(e.req(http.MethodGet, shellPath+"/overview", nil, "dev"), http.StatusOK, &overview)
		return len(overview.Machines) == 1 && overview.Machines[0].Name == "runner-1" && overview.Machines[0].AgentID != ""
	})
	terminal := dialWS(t, e, "dev")
	terminal.send(ws.Frame{Type: "subscribe", SubID: "pack-shell", Topic: "agent.pty/" + shellRun.ID + "/runner-1"})
	terminal.next(5*time.Second, "ack", "pack-shell")
	require.Contains(t, string(terminal.next(5*time.Second, "event", "pack-shell").Payload), `"session_id"`)
	terminal.send(ws.Frame{Type: "input", SubID: "pack-shell", Payload: json.RawMessage(`{"close":true}`)})
	require.Contains(t, string(terminal.next(5*time.Second, "event", "pack-shell").Payload), `"closed"`)
	terminal.send(ws.Frame{Type: "input", SubID: "pack-shell", Payload: json.RawMessage(`{"cols":80,"rows":24}`)})
	require.Contains(t, string(terminal.next(5*time.Second, "error", "pack-shell").Payload), `"shell_not_found"`)
	e.want(e.req(http.MethodPost, shellPath+":cancel", nil, "dev"), http.StatusOK, nil)
}

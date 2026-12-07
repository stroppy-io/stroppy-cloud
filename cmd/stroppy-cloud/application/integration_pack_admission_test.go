//go:build integration

package application

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/stands"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/graphene"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Package queue recovery scans all tenants, so each fake Graphene needs its own database.
func packIntegrationServer(t *testing.T) *e2e {
	t.Helper()

	return packIntegrationServerWith(t, e2eOptions{})
}

// packIntegrationServerWith is packIntegrationServer on the given harness
// options (the simulation speed, the dev users).
func packIntegrationServerWith(t *testing.T, opts e2eOptions) *e2e {
	t.Helper()

	ctx := t.Context()
	name := "pack_" + uuid.NewString()
	_, err := testDB.Pool.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	require.NoError(t, err)

	conn := testDB.Pool.Config().ConnConfig
	database, err := postgres.New(ctx, &postgres.Config{
		Host: conn.Host, Port: int(conn.Port), User: conn.User, Password: conn.Password,
		Database: name, SSLMode: "disable", QueryLogLevel: "error",
	}, testLog)
	require.NoError(t, err)
	t.Cleanup(database.Close)
	require.NoError(t, database.Migrate(ctx))

	return e2eServerOn(t, opts, database)
}

func TestIntegrationPackRunAdmission(t *testing.T) {
	t.Parallel()

	e := packIntegrationServer(t)
	e.graphene.registryURL = e.ts.URL
	actor := e.person(slug("pack-owner")+"@example.com", "Owner")
	ten := e.tenant(actor, slug("pack-admission"))
	owner := e.token(actor, ten)
	profile := e.yandexProfile(owner, ten.Slug)
	base := "/api/v1/t/" + ten.Slug
	ownerActor := e.person(slug("pack-admin")+"@example.com", "Admin")
	e.member(ten, ownerActor, "admin")
	ci := e.serviceToken(ownerActor, ten, "member")
	viewer := e.person(slug("pack-viewer")+"@example.com", "Viewer")
	e.member(ten, viewer, "viewer")
	readOnly := e.token(viewer, ten)
	path := base + "/runs"
	e.problem(e.req(http.MethodPost, path+":validate", map[string]any{"test": "not-an-address"}, owner), 422, "invalid", "test_address")
	e.problem(e.req(http.MethodPost, path, map[string]any{"test": "not-an-address"}, readOnly), 403, "forbidden")
	e.problem(e.req(http.MethodPost, path, map[string]any{"test": "not-an-address"}, ci), 422, "invalid", "idempotency_key_required")

	name := ten.Slug + "/smoke"
	files := map[string][]byte{
		"pack.star": []byte(`pack(name = "` + name + `", version = "0.1.0", abi = 1, exports = ["smoke.star"], locales = "locales")`),
		"smoke.star": []byte(`
count = input.int("count", min = 1, default = 1)
s = step("run")
rows = measure("rows", unit = "count", better = "higher")
triple = refusal("triple", field = count, params = ["count"])
failed = failure("smoke_failed")
def can_start(i, st):
    if i.count == 3:
        refuse(triple, count = i.count)
def stand(i, env):
    return [role("db", count = i.count)]
def run(ctx, i, st):
    ctx.step(s)
    ctx.record({rows: 1})
    if i.count == 4:
        ctx.fail(failed)
smoke = test("smoke", inputs = [count], stand = stand, steps = [s], measures = [rows], refusals = [triple], failures = [failed], can_start = can_start, run = run)
`),
		"locales/en.json": []byte(`{"tests.smoke":"smoke","inputs.count":"count","steps.run":"run","measures.rows":"rows","failures.smoke_failed":"smoke failed","refusals.triple":"three is not supported"}`),
		"locales/ru.json": []byte(`{"tests.smoke":"smoke","inputs.count":"count","steps.run":"run","measures.rows":"rows","failures.smoke_failed":"smoke failed","refusals.triple":"three is not supported"}`),
	}
	var published packRelease
	e.want(e.req(http.MethodPost, base+"/packs:publish", publishBody(t, name, files), owner), 200, &published)
	require.True(t, published.OK, "%+v", published)

	test := name + "@v0/smoke"
	invalid := e.req(http.MethodPost, path+":validate", map[string]any{"test": test, "inputs": map[string]any{"count": -1}}, owner)
	e.problem(invalid, 422, "invalid", "pack_inputs_invalid")
	require.Contains(t, string(invalid.Body), `"path":"count"`)
	refused := e.req(http.MethodPost, path+":validate", map[string]any{"test": test, "inputs": map[string]any{"count": 3}}, owner)
	e.problem(refused, 422, "invalid", "pack_start_refused")
	require.Contains(t, string(refused.Body), `"refusals":[{"key":"triple","field":"count","params":{"count":"3"}}]`)

	body := map[string]any{"test": test}
	var validation struct {
		ClosureSHA256 string `json:"closure_sha256"`
	}
	e.want(e.req(http.MethodPost, path+":validate", body, owner), 200, &validation)
	require.NotEmpty(t, validation.ClosureSHA256)

	type receipt struct {
		ID            string `json:"id"`
		ClosureSHA256 string `json:"closure_sha256"`
		QueuePosition int    `json:"queue_position"`
	}
	var first, replay receipt
	e.want(postPackRun(t, e, path, ci, "pack-run-1", body), 201, &first)
	e.want(postPackRun(t, e, path, ci, "pack-run-1", body), 201, &replay)
	require.Equal(t, first, replay)
	require.NotEmpty(t, first.ID)
	require.Equal(t, 1, first.QueuePosition)
	require.Equal(t, validation.ClosureSHA256, first.ClosureSHA256)
	e.problem(postPackRun(t, e, path, ci, "pack-run-1", map[string]any{"test": test, "inputs": map[string]any{"count": 2}}), 409, "conflict", "run_idempotency_conflict")
	const pinned = "registry.test/interpreter:old-content"
	e.graphene.mu.Lock()
	e.graphene.packImage = pinned
	e.graphene.mu.Unlock()
	e.faults.set("StartRun", -1, false)
	e.app.services.Runs.AdmitQueued(e.ctx)
	require.Positive(t, e.faults.count())
	id, err := uuid.Parse(first.ID)
	require.NoError(t, err)
	repo := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx)
	stored, err := repo.ByID(e.ctx, id)
	require.NoError(t, err)
	require.NotNil(t, stored.AdmittedAt)
	require.Equal(t, pinned, stored.PipelineRevision)
	var inputs spec.PackRun
	require.NoError(t, json.Unmarshal(stored.RunSpec, &inputs))
	require.Len(t, inputs.Network.Subnets, 1)
	require.Equal(t, "ru-central1-a", inputs.Network.Subnets[0].Zone)

	e.graphene.mu.Lock()
	e.graphene.packImage = "registry.test/interpreter:new-content"
	e.graphene.mu.Unlock()
	e.faults.set("", 0, false)
	r := finishRunWithin(t, e, base, owner, first.ID, 30*time.Second)
	require.Equal(t, "completed", r.Status)
	stored, err = repo.ByID(e.ctx, id)
	require.NoError(t, err)
	var result spec.PackResult
	require.NoError(t, json.Unmarshal(stored.Result, &result))
	require.Len(t, result.Steps, 1)
	require.Equal(t, "run", result.Steps[0].Key)
	require.Len(t, stored.State.PackSteps, 1)
	require.Equal(t, "run", stored.State.PackSteps[0].Key)
	e.graphene.mu.Lock()
	started := e.graphene.runs[first.ID]
	e.graphene.mu.Unlock()
	require.NotNil(t, started)
	require.Equal(t, graphene.PipelinePackRun, started.pipeline)
	require.Equal(t, pinned, started.image)
	e.want(postPackRun(t, e, path, ci, "pack-run-1", body), 201, &replay)
	require.Equal(t, first, replay)
	finished := path + "/" + first.ID
	var timeline struct {
		Steps []struct{ Key string } `json:"steps"`
	}
	e.want(e.req(http.MethodGet, finished+"/timeline", nil, owner), 200, &timeline)
	require.Len(t, timeline.Steps, 1)
	require.Equal(t, "run", timeline.Steps[0].Key)
	e.want(e.req(http.MethodGet, finished+"/results", nil, owner), 200, nil)
	e.want(e.req(http.MethodPost, finished+"/pages/results:render", map[string]any{}, owner), 200, nil)

	// Keep the real profile cache and production quota adapter in the path.
	quotaPath := base + "/providers/" + profile + "/quotas:refresh"
	quota := func(limit, used float64) {
		e.graphene.mu.Lock()
		e.graphene.quotas = []provider.Quota{{Name: "compute.instanceCores.count", Limit: limit, Used: used, Unit: "cores"}}
		e.graphene.mu.Unlock()
		e.want(e.req(http.MethodPost, quotaPath, nil, owner), 200, nil)
	}
	quota(1, 1)
	over, headers := sendPackRun(t, e, path, ci, "quota-hard", body)
	e.problem(over, 429, "limit_exceeded", "provider_quota_exceeded")
	require.Equal(t, "60", headers.Get("Retry-After"))
	quota(1000, 999)
	var held receipt
	e.want(postPackRun(t, e, path, ci, "quota-wait", body), 201, &held)
	waiting := e.req(http.MethodGet, path+"/"+held.ID, nil, owner)
	e.want(waiting, 200, nil)
	require.Contains(t, string(waiting.Body), `"waiting_for":"quota"`)
	e.want(e.req(http.MethodPost, path+"/"+held.ID+":cancel", nil, owner), 200, nil)
	quota(1000, 0)

	var partial receipt
	e.want(postPackRun(t, e, path, ci, "pack-partial", map[string]any{"test": test, "inputs": map[string]any{"count": 4}}), 201, &partial)
	require.Equal(t, "failed", finishRunWithin(t, e, base, owner, partial.ID, 30*time.Second).Status)
	failedTimeline := e.req(http.MethodGet, path+"/"+partial.ID+"/timeline", nil, owner)
	e.want(failedTimeline, 200, nil)
	require.Contains(t, string(failedTimeline.Body), `"key":"smoke_failed"`)
	partialResults := e.req(http.MethodGet, path+"/"+partial.ID+"/results", nil, owner)
	e.want(partialResults, 200, nil)
	require.Contains(t, string(partialResults.Body), `"measure":"rows"`)

	verifyPackLibrary(t, e, base, owner, ci, readOnly, test)

	var rerun struct {
		ID   uuid.UUID
		Pack struct {
			ClosureSHA256 string `json:"closure_sha256"`
		}
	}
	e.want(postPackRun(t, e, finished+":rerun", ci, "pack-rerun", nil), 201, &rerun)
	require.NotEqual(t, id, rerun.ID)
	require.Equal(t, validation.ClosureSHA256, rerun.Pack.ClosureSHA256)
	require.Equal(t, "completed", finishRunWithin(t, e, base, owner, rerun.ID.String(), 30*time.Second).Status)
	e.problem(e.req(http.MethodPost, finished+":rerun", map[string]bool{"resume": true}, owner), 422, "invalid", "pack_run_invalid")
	e.problem(e.req(http.MethodPost, finished+":save-as-test", map[string]string{"name": "Not a legacy test"}, owner), 422, "invalid", "pack_run_invalid")
}

func verifyPackLibrary(t *testing.T, e *e2e, base, owner, ci, readOnly, test string) {
	t.Helper()
	other := e.person(slug("foreign-owner")+"@example.com", "Owner")
	foreign := e.tenant(other, slug("foreign-packs"))
	foreignToken := e.token(other, foreign)
	foreignBase := "/api/v1/t/" + foreign.Slug
	presetBody := map[string]any{"name": "Smoke", "test": test}
	var preset struct{ ID uuid.UUID }
	e.problem(e.req(http.MethodPost, base+"/presets", presetBody, readOnly), 403, "forbidden")
	e.want(e.req(http.MethodPost, base+"/presets", presetBody, owner), 201, &preset)
	presetPath := base + "/presets/" + preset.ID.String()
	e.want(e.req(http.MethodGet, presetPath, nil, readOnly), 200, nil)
	e.want(e.req(http.MethodPost, presetPath+":validate", nil, owner), 200, nil)
	// What the preset names now: the exact test behind the major line, its
	// closure and its form — readable by a viewer, as the preset is.
	var described struct {
		Test          string `json:"test"`
		ClosureSHA256 string `json:"closure_sha256"`
		Manifest      struct {
			Key    string `json:"key"`
			Inputs []struct {
				Key  string `json:"key"`
				Kind string `json:"kind"`
			} `json:"inputs"`
		} `json:"manifest"`
	}
	e.want(e.req(http.MethodGet, presetPath+":describe", nil, readOnly), 200, &described)
	// The major line of the address now names the exact release.
	require.Equal(t, strings.Replace(test, "@v0/smoke", "@v0/0.1.0/smoke", 1), described.Test)
	require.NotEmpty(t, described.ClosureSHA256)
	require.Equal(t, "smoke", described.Manifest.Key)
	require.Equal(t, "count", described.Manifest.Inputs[0].Key)
	e.problem(e.req(http.MethodGet, foreignBase+"/presets/"+preset.ID.String(), nil, foreignToken), 404, "not_found")

	var matrix struct{ ID uuid.UUID }
	matrixBody := map[string]any{"name": "Smoke matrix", "presets": []uuid.UUID{preset.ID}, "axes": []any{map[string]any{"input": "count", "values": []int{1, 2, 3}}}}
	e.problem(e.req(http.MethodPost, foreignBase+"/matrices", matrixBody, foreignToken), 404, "not_found")
	e.want(e.req(http.MethodPost, base+"/matrices", matrixBody, owner), 201, &matrix)
	matrixPath := base + "/matrices/" + matrix.ID.String()
	type cell struct {
		RunID   uuid.UUID `json:"run_id"`
		Refusal string    `json:"refusal"`
	}
	var preview struct{ Cells []cell }
	e.want(e.req(http.MethodPost, matrixPath+":preview", nil, readOnly), 200, &preview)
	require.Len(t, preview.Cells, 3)
	require.Equal(t, "pack_start_refused", preview.Cells[2].Refusal)

	type matrixRun struct {
		ID    uuid.UUID
		Cells []cell
	}
	var submission, replay matrixRun
	e.want(postPackRun(t, e, matrixPath+":run", ci, "matrix-1", nil), 202, &submission)
	require.Len(t, submission.Cells, 3)
	require.NotEqual(t, uuid.Nil, submission.Cells[0].RunID)
	require.NotEqual(t, submission.Cells[0].RunID, submission.Cells[1].RunID)
	require.Equal(t, preview.Cells[2], submission.Cells[2])
	e.want(e.req(http.MethodGet, base+"/matrix-runs/"+submission.ID.String(), nil, owner), 200, nil)
	e.problem(e.req(http.MethodGet, foreignBase+"/matrix-runs/"+submission.ID.String(), nil, foreignToken), 404, "not_found")
	var listed struct{ Data []struct{ ID uuid.UUID } }
	filter := "/runs?preset_id=" + preset.ID.String() + "&matrix_run_id=" + submission.ID.String()
	e.want(e.req(http.MethodGet, base+filter, nil, readOnly), 200, &listed)
	require.Len(t, listed.Data, 2)
	require.Contains(t, []uuid.UUID{submission.Cells[0].RunID, submission.Cells[1].RunID}, listed.Data[0].ID)
	e.want(e.req(http.MethodGet, foreignBase+filter, nil, foreignToken), 200, &listed)
	require.Empty(t, listed.Data)
	delete(matrixBody, "axes")
	e.want(e.req(http.MethodPut, matrixPath, matrixBody, owner), 200, nil)
	e.want(postPackRun(t, e, matrixPath+":run", ci, "matrix-1", nil), 202, &replay)
	require.Equal(t, submission, replay)

	// A cell whose run failed is launched again inside the same submission,
	// and the same key replays that retry: no third run.
	matrixBody["axes"] = []any{map[string]any{"input": "count", "values": []int{4}}}
	e.want(e.req(http.MethodPut, matrixPath, matrixBody, owner), 200, nil)
	var failing matrixRun
	e.want(postPackRun(t, e, matrixPath+":run", owner, "matrix-fail", nil), 202, &failing)
	require.Len(t, failing.Cells, 1)
	failedRun := finishRunWithin(t, e, base, owner, failing.Cells[0].RunID.String(), 30*time.Second)
	require.Equal(t, "failed", failedRun.Status)
	launchPath := base + "/matrix-runs/" + failing.ID.String()
	e.problem(postPackRun(t, e, launchPath+":retry-failed", readOnly, "retry-1", nil), 403, "forbidden")
	var retried, replayed matrixRun
	e.want(postPackRun(t, e, launchPath+":retry-failed", owner, "retry-1", nil), 202, &retried)
	require.NotEqual(t, failing.Cells[0].RunID, retried.Cells[0].RunID, "the failed cell got a new run")
	e.want(postPackRun(t, e, launchPath+":retry-failed", owner, "retry-1", nil), 202, &replayed)
	require.Equal(t, retried.Cells[0].RunID, replayed.Cells[0].RunID)

	// The launch is stopped: its live run is asked to stop; a viewer may not.
	e.problem(e.req(http.MethodPost, launchPath+":cancel", nil, readOnly), 403, "forbidden")
	var cancelled matrixRun
	e.want(e.req(http.MethodPost, launchPath+":cancel", nil, owner), 200, &cancelled)
	require.Equal(t, retried, cancelled)
	var stopping runView
	e.want(e.req(http.MethodGet, base+"/runs/"+retried.Cells[0].RunID.String(), nil, owner), 200, &stopping)
	require.Contains(t, []string{"cancelling", "cancelled"}, stopping.Status)

	// The matrix is left as it was, with no axes.
	delete(matrixBody, "axes")
	e.want(e.req(http.MethodPut, matrixPath, matrixBody, owner), 200, nil)

	var initial, repeated struct{ ID uuid.UUID }
	e.want(postPackRun(t, e, presetPath+":run", ci, "preset-1", nil), 202, &initial)
	presetBody["inputs"] = map[string]any{"count": 2}
	e.want(e.req(http.MethodPut, presetPath, presetBody, owner), 200, nil)
	e.want(postPackRun(t, e, presetPath+":run", ci, "preset-1", nil), 202, &repeated)
	require.Equal(t, initial, repeated)

	// A preset travels as a document: YAML or JSON by `Accept`; it imports
	// under another name, and differs from its copy field by field.
	raw := e.req(http.MethodGet, presetPath+":export", nil, readOnly)
	e.want(raw, 200, nil)
	var document map[string]any
	require.NoError(t, json.Unmarshal(raw.Body, &document))
	require.Equal(t, "Preset", document["kind"])
	metadata := document["metadata"].(map[string]any)
	metadata["name"] = "Smoke copy"
	document["spec"].(map[string]any)["inputs"].(map[string]any)["count"] = float64(3)
	var copy struct{ ID uuid.UUID }
	e.want(e.req(http.MethodPost, base+"/presets:import", document, readOnly), http.StatusForbidden, nil)
	e.want(e.req(http.MethodPost, base+"/presets:import", document, owner), 201, &copy)
	require.NotEqual(t, preset.ID, copy.ID)
	var changes struct{ Changes []map[string]any }
	e.want(e.req(http.MethodGet, presetPath+":diff?against="+copy.ID.String(), nil, owner), 200, &changes)
	require.Len(t, changes.Changes, 1)
	require.Equal(t, "inputs.count", changes.Changes[0]["path"])
	document["spec"].(map[string]any)["provider_profile"] = "no such profile"
	e.problem(e.req(http.MethodPost, base+"/presets:import", document, owner), 422, "invalid", "provider_profile_not_found")
	// The document is one the library's YAML reader takes too.
	req, err := http.NewRequestWithContext(e.ctx, http.MethodGet, e.ts.URL+presetPath+":export", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+readOnly)
	req.Header.Set("Accept", "application/yaml")
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	yaml, err := io.ReadAll(res.Body)
	require.NoError(t, res.Body.Close())
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Contains(t, string(yaml), "kind: Preset")

	runIDs := []uuid.UUID{submission.Cells[0].RunID, submission.Cells[1].RunID, initial.ID}
	for _, target := range []struct {
		kind, result string
		id           uuid.UUID
	}{{"preset", "run", preset.ID}, {"matrix", "matrix_run", matrix.ID}} {
		var plan struct{ ID uuid.UUID }
		e.want(e.req(http.MethodPost, base+"/schedules", map[string]any{"name": "Smoke " + target.kind, "cron": "0 8 * * *", "enabled": false, "target": map[string]any{"kind": target.kind, "id": target.id}}, owner), 201, &plan)
		path := base + "/schedules/" + plan.ID.String()
		var firing struct {
			ID   uuid.UUID
			Kind string
		}
		e.want(e.req(http.MethodPost, path+":run-now", nil, owner), 201, &firing)
		require.Equal(t, target.result, firing.Kind)
		history := e.req(http.MethodGet, path+"/history", nil, owner)
		e.want(history, 200, nil)
		require.Contains(t, string(history.Body), `"kind":"`+target.result+`"`)
		if firing.Kind == "run" {
			runIDs = append(runIDs, firing.ID)
		} else {
			var scheduled matrixRun
			e.want(e.req(http.MethodGet, base+"/matrix-runs/"+firing.ID.String(), nil, owner), 200, &scheduled)
			require.Len(t, scheduled.Cells, 1)
			runIDs = append(runIDs, scheduled.Cells[0].RunID)
		}
	}
	for _, id := range runIDs {
		require.Equal(t, "completed", finishRunWithin(t, e, base, owner, id.String(), 30*time.Second).Status)
	}
}

func postPackRun(t *testing.T, e *e2e, path, token, key string, payload any) resp {
	t.Helper()
	response, _ := sendPackRun(t, e, path, token, key, payload)
	return response
}

func sendPackRun(t *testing.T, e *e2e, path, token, key string, payload any) (resp, http.Header) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if payload == nil {
		raw = nil
	}
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(e.ctx, http.MethodPost, e.ts.URL+path, bytes.NewReader(raw))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return resp{Status: res.StatusCode, Body: body}, res.Header
}

func TestIntegrationPackStandLeaseAtomic(t *testing.T) {
	t.Parallel()

	e := packIntegrationServer(t)
	tenant := e.tenant(e.person(slug("lease-owner")+"@example.com", "Owner"), slug("lease-tenant"))
	repo := repositories.NewStandRepo(e.app.infra.Postgres.TxDB)
	left, right := uuid.New(), uuid.New()
	for _, stand := range []stands.Stand{{ID: left, TenantID: tenant.ID, Name: "left", State: stands.StateFree, Origin: stands.OriginSSH}, {ID: right, TenantID: tenant.ID, Name: "right", State: stands.StateFree, Origin: stands.OriginSSH}} {
		require.NoError(t, repo.Insert(e.ctx, stand))
	}
	first, second := uuid.New(), uuid.New()
	ok, err := repo.LeasePackStands(e.ctx, tenant.ID, first, []string{"right"})
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = repo.LeasePackStands(e.ctx, tenant.ID, second, []string{"left", "right"})
	require.NoError(t, err)
	require.False(t, ok)
	row, err := repo.ByID(e.ctx, left)
	require.NoError(t, err)
	require.Nil(t, row.LeasedTo)
	require.NoError(t, repo.FinishPackStand(e.ctx, right, first, true))
	ok, err = repo.LeasePackStands(e.ctx, tenant.ID, second, []string{"left", "right"})
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, repo.FinishPackStand(e.ctx, right, first, false))
	row, err = repo.ByID(e.ctx, right)
	require.NoError(t, err)
	require.Equal(t, &second, row.LeasedTo)
	require.Equal(t, &first, row.DirtyBy)
}

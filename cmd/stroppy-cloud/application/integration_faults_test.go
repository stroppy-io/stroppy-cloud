//go:build integration

package application

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
)

// Fail at the HTTP boundary, before dispatch or after the server committed
// the RPC. No real Graphene installation is disrupted by these tests.
type rpcFaults struct {
	mu        sync.Mutex
	method    string
	remaining int
	after     bool
	hits      int
}

func (f *rpcFaults) set(method string, count int, after bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.method, f.remaining, f.after, f.hits = method, count, after, 0
}
func (f *rpcFaults) count() int { f.mu.Lock(); defer f.mu.Unlock(); return f.hits }
func (f *rpcFaults) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		fail := f.remaining != 0 && strings.HasSuffix(r.URL.Path, "/"+f.method)
		after := f.after
		if fail {
			f.hits++
			if f.remaining > 0 {
				f.remaining--
			}
		}
		f.mu.Unlock()
		if !fail {
			next.ServeHTTP(w, r)
			return
		}
		if after {
			next.ServeHTTP(httptest.NewRecorder(), r)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"code":"unavailable","message":"injected connection loss"}`)
	})
}

func packageFaultFixture(t *testing.T) (e *e2e, base, token string, payload map[string]any) {
	t.Helper()

	e, token, slug, _ := publishedPackFixture(t)
	return e, "/api/v1/t/" + slug, token, map[string]any{
		"test": slug + "/x@0.1.0/x", "provider_profile_id": e.yandexProfile(token, slug), "bind": fixtureBind(),
	}
}

func requireRecoveredPackage(t *testing.T, e *e2e, base, token, id string) {
	t.Helper()

	result := finishRunWithin(t, e, base, token, id, 30*time.Second)
	require.Equal(t, "completed", result.Status)

	timeline := e.req(http.MethodGet, base+"/runs/"+id+"/timeline", nil, token)
	e.want(timeline, http.StatusOK, nil)
	require.Contains(t, string(timeline.Body), `"key":"run"`)
}

func TestE2ESubmissionFaultRecovery(t *testing.T) {
	for _, after := range []bool{false, true} {
		name := "run unavailable before acceptance"
		if after {
			name = "run accepted but answer lost"
		}
		t.Run(name, func(t *testing.T) {
			e, base, token, payload := packageFaultFixture(t)
			// Keep the fault active through the client's immediate RPC retries.
			e.faults.set("StartRun", -1, after)
			var first, again runView
			e.want(postPackRun(t, e, base+"/runs", token, "pack-recovery", payload), http.StatusCreated, &first)
			e.want(postPackRun(t, e, base+"/runs", token, "pack-recovery", payload), http.StatusCreated, &again)
			require.Equal(t, first.ID, again.ID)
			require.GreaterOrEqual(t, e.faults.count(), 3)
			e.want(e.req(http.MethodGet, base+"/runs/"+first.ID, nil, token), http.StatusOK, &again)
			require.Equal(t, "pending", again.Status)
			e.faults.set("", 0, false)
			requireRecoveredPackage(t, e, base, token, first.ID)
		})
	}
}

func TestE2EResultOutageRecovery(t *testing.T) {
	e, base, tok, payload := packageFaultFixture(t)
	var r runView
	e.want(e.req(http.MethodPost, base+"/runs", payload, tok), http.StatusCreated, &r)
	e.faults.set("RunResult", -1, false)
	e.app.services.Projector.Tick(e.ctx)
	eventually(t, 10*time.Second, func() bool { return e.faults.count() > 0 && !e.app.services.Projector.Following(uuid.MustParse(r.ID)) })
	e.want(e.req(http.MethodGet, base+"/runs/"+r.ID, nil, tok), http.StatusOK, &r)
	if r.Status == "completed" || r.Status == "failed" {
		t.Fatal("terminal row lost its result retry")
	}
	e.faults.set("", 0, false)
	requireRecoveredPackage(t, e, base, tok, r.ID)
}

func TestE2ECancelCommandSurvivesStaleProjection(t *testing.T) {
	e, base, tok, payload := packageFaultFixture(t)
	e.graphene.hold("step.started")
	var r runView
	e.want(e.req(http.MethodPost, base+"/runs", payload, tok), http.StatusCreated, &r)
	path := base + "/runs/" + r.ID
	e.problem(e.req(http.MethodDelete, path, nil, tok), http.StatusConflict, "conflict", "cancel_run_before_delete")
	e.faults.set("CancelRun", -1, false)
	e.problem(e.req(http.MethodPost, path+":cancel", nil, tok), http.StatusServiceUnavailable, "unavailable")
	if e.faults.count() < 3 {
		t.Fatal("cancellation outage did not cover immediate RPC retries")
	}
	repo := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx)
	id := uuid.MustParse(r.ID)
	marked, err := repo.ByID(e.ctx, id)
	require.NoError(t, err)
	require.Equal(t, run.StatusCancelling, marked.Status, "the unavailable RPC must leave a pending cancellation")
	// A stale stream can report running after HTTP persisted cancellation.
	if err := repo.SetStatus(e.ctx, id, run.StatusRunning, run.PhaseWorkload, "", nil, nil); err != nil {
		t.Fatal(err)
	}
	row, err := repo.ByID(e.ctx, id)
	require.NoError(t, err)
	require.Equal(t, run.StatusCancelling, row.Status, "stale observer must not erase cancellation")
	e.faults.set("", 0, false)
	r = finishRun(t, e, base, tok, r.ID)
	if r.Status != "cancelled" {
		t.Fatal("lost cancel RPC was not retried")
	}
	e.problem(e.req(http.MethodPost, path+":cancel", nil, tok), http.StatusConflict, "conflict", "run_already_finished")
	e.want(e.req(http.MethodDelete, path, nil, tok), http.StatusNoContent, nil)
	e.problem(e.req(http.MethodGet, path, nil, tok), http.StatusNotFound, "not_found")
	e.graphene.mu.Lock()
	deleted := append([]string(nil), e.graphene.deleted...)
	e.graphene.mu.Unlock()
	require.Contains(t, deleted, "run/"+r.ID)
}

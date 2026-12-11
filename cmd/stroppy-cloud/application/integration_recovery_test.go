//go:build integration

package application

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/graphene"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
)

func TestE2EObserverRecovery(t *testing.T) {
	e, base, tok, payload := packageFaultFixture(t)
	e.graphene.hold("step.started")
	var launched runView
	e.want(e.req(http.MethodPost, base+"/runs", payload, tok), http.StatusCreated, &launched)
	first, cancel := context.WithCancel(e.ctx)
	defer cancel()
	e.app.services.Projector.Tick(first)
	eventually(t, 10*time.Second, func() bool {
		var view runView
		e.want(e.req(http.MethodGet, base+"/runs/"+launched.ID, nil, tok), http.StatusOK, &view)
		return view.Phase == "workload"
	})
	repo := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx)
	before, err := repo.ByID(e.ctx, uuid.MustParse(launched.ID))
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	eventually(t, 5*time.Second, func() bool { return !e.app.services.Projector.Following(before.ID) })
	// A fresh observer has no in-memory cursors. It must use persisted state.
	services, err := buildServices(e.ctx, e.app.cfg, e.app.infra, e.app.shutdown, testLog)
	if err != nil {
		t.Fatal(err)
	}
	observer := services.Projector
	if observer.Tick(e.ctx) < 1 {
		t.Fatal("fresh observer did not recover the run")
	}
	if observer.Tick(e.ctx) != 0 {
		t.Fatal("duplicate follower for an active run")
	}
	e.graphene.release(launched.ID)
	eventually(t, 10*time.Second, func() bool {
		var view runView
		e.want(e.req(http.MethodGet, base+"/runs/"+launched.ID, nil, tok), http.StatusOK, &view)
		return view.Status == "completed"
	})
	var measurements struct {
		Items []struct {
			Measure string  `json:"measure"`
			Value   float64 `json:"value"`
		} `json:"items"`
	}
	e.want(e.req(http.MethodGet, base+"/runs/"+launched.ID+"/results", nil, tok), http.StatusOK, &measurements)
	if len(measurements.Items) != 1 || measurements.Items[0].Measure != "tps" || measurements.Items[0].Value != 42 {
		t.Fatalf("recovery lost the recorded measurement: %+v", measurements.Items)
	}
	after, err := repo.ByID(e.ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.LastEventID <= before.LastEventID {
		t.Fatal("cursor did not advance")
	}
	var events struct {
		Data []struct {
			ID   string
			Kind string
		}
	}
	e.want(e.req(http.MethodGet, base+"/runs/"+launched.ID+"/events?limit=200", nil, tok), http.StatusOK, &events)
	counts := map[string]int{}
	for _, event := range events.Data {
		counts[event.Kind]++
	}
	if counts["run-started"] != 1 || counts["run-completed"] != 1 {
		t.Fatalf("replayed/lost terminal milestones: %v", counts)
	}
	var runs struct{ Data []runView }
	e.want(e.req(http.MethodGet, base+"/runs", nil, tok), http.StatusOK, &runs)
	if len(runs.Data) != 1 || runs.Data[0].ID != launched.ID {
		t.Fatal("observation recovery relaunched the workload")
	}
}

func TestE2EKeptStandRecovery(t *testing.T) {
	for _, reason := range []string{"expired", "release acknowledgement lost"} {
		t.Run(reason, func(t *testing.T) {
			e, base, tok, payload := packageFaultFixture(t)
			var original, launched runView
			e.want(e.req(http.MethodPost, base+"/runs", payload, tok), http.StatusCreated, &original)
			requireRecoveredPackage(t, e, base, tok, original.ID)
			e.want(e.req(http.MethodPost, base+"/runs/"+original.ID+":rerun",
				map[string]string{"keep": "1h"}, tok), http.StatusCreated, &launched)
			requireRecoveredPackage(t, e, base, tok, launched.ID)
			repo := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx)
			before, err := repo.ByID(e.ctx, uuid.MustParse(launched.ID))
			if err != nil || !before.StandKept {
				t.Fatalf("stand not kept: %v %+v", err, before)
			}
			if reason == "expired" {
				e.graphene.advance(2 * time.Hour)
			} else {
				// Graphene has completed deletion, but the HTTP caller disconnected
				// before the server could commit SetKeep. Leave that stale row behind.
				sctx := graphene.WithNamespace(e.ctx, before.GrapheneNamespace)
				held, err := e.app.infra.Graphene.Holdings(sctx, before.Snapshot.GrapheneStandRef(), before.GrapheneRef())
				if err != nil {
					t.Fatal(err)
				}
				for _, h := range held {
					if !strings.HasPrefix(h.Ref, "artifact/") {
						if err := e.app.infra.Graphene.KeepRelease(sctx, before.Snapshot.GrapheneStandRef(), h.Ref); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			observer := run.NewProjector(repo, e.app.infra.Graphene, e.app.services.Webhooks, graphene.WithNamespace, testLog, time.Hour, run.QuotaRequeuePause)
			eventually(t, 10*time.Second, func() bool {
				observer.Tick(e.ctx)
				var view runView
				e.want(e.req(http.MethodGet, base+"/runs/"+launched.ID, nil, tok), http.StatusOK, &view)
				return !view.StandKept
			})
			var artifacts struct{ Data []struct{ ID string } }
			e.want(e.req(http.MethodGet, base+"/runs/"+launched.ID+"/artifacts", nil, tok), http.StatusOK, &artifacts)
			if len(artifacts.Data) == 0 {
				t.Fatal("keep reconciliation lost artifacts")
			}
		})
	}
}

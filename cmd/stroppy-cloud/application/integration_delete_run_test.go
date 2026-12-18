//go:build integration

package application

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
)

// A deleted run leaves the console at once; its cloud resources are
// Graphene's to take down in the sweeper's time. The sweeper asks Graphene
// once, stops when Graphene confirms, and a run that is gone stays gone.
func TestE2EDeletedRunLeavesTheConsoleAndIsTakenDown(t *testing.T) {
	t.Parallel()

	e, tok, slug, _ := publishedPackFixture(t)
	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug

	var receipt struct{ ID uuid.UUID }
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/x@v0/0.1.0/x", "inputs": map[string]int{"warehouses": 2}, "provider_profile_id": profileID, "bind": fixtureBind(),
	}, tok), 201, &receipt)
	require.Equal(t, "completed", finishRunWithin(t, e, base, tok, receipt.ID.String(), 30*time.Second).Status)

	path := base + "/runs/" + receipt.ID.String()
	e.want(e.req(http.MethodDelete, path, nil, tok), http.StatusNoContent, nil)
	e.problem(e.req(http.MethodGet, path, nil, tok), http.StatusNotFound, "not_found")
	e.problem(e.req(http.MethodDelete, path, nil, tok), http.StatusNotFound, "not_found")

	// The sweeper asks Graphene for the run's record, and stops once it confirms.
	ref := "run/" + receipt.ID.String()
	repo := repositories.NewRunRepo(e.app.infra.Postgres.TxDB, e.app.infra.Postgres.Tx)

	asks := func() int {
		e.graphene.mu.Lock()
		defer e.graphene.mu.Unlock()

		return countRef(e.graphene.deleted, ref)
	}

	eventually(t, 30*time.Second, func() bool {
		e.app.services.Projector.Tick(e.ctx)

		pending, err := repo.CleanupPending(e.ctx)

		return err == nil && len(pending) == 0 && asks() == 1
	})

	for range 3 {
		e.app.services.Projector.Tick(e.ctx)
		time.Sleep(50 * time.Millisecond)
	}

	require.Equal(t, 1, asks(), "a confirmed cleanup is not asked again")
}

func countRef(refs []string, ref string) int {
	n := 0

	for _, of := range refs {
		if of == ref {
			n++
		}
	}

	return n
}

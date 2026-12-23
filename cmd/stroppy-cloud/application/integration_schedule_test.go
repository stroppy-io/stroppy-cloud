//go:build integration

package application

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/schedule"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/repositories"
)

func TestOnlyPackageSchedulesAreServedAndDue(t *testing.T) {
	t.Parallel()

	e := e2eServer(t)
	actor := e.person(slug("schedule-owner")+"@example.com", "Schedules")
	tenant := e.tenant(actor, "Package schedules")
	token := e.token(actor, tenant)
	repo := repositories.NewScheduleRepo(e.app.infra.Postgres.TxDB)
	past := time.Now().Add(-time.Minute)
	ids := map[string]uuid.UUID{}
	for _, kind := range []string{"test", "suite", "preset", "matrix"} {
		id := uuid.New()
		ids[kind] = id
		require.NoError(t, repo.Insert(t.Context(), schedule.Schedule{
			ID: id, TenantID: tenant.ID, Name: kind, TargetKind: schedule.TargetKind(kind), TargetID: uuid.New(),
			TargetName: kind, Cron: "@hourly", Timezone: "UTC", Enabled: true, NextRunAt: &past,
		}))
	}

	base := "/api/v1/t/" + tenant.Slug + "/schedules"
	var page struct{ Data []struct{ ID uuid.UUID } }
	e.want(e.req(http.MethodGet, base, nil, token), http.StatusOK, &page)
	require.Len(t, page.Data, 2)
	for _, kind := range []string{"test", "suite"} {
		e.problem(e.req(http.MethodGet, base+"/"+ids[kind].String(), nil, token), http.StatusNotFound, "not_found")
	}

	due, err := repo.Due(t.Context(), time.Now())
	require.NoError(t, err)
	var selected []schedule.TargetKind
	for _, entry := range due {
		if entry.TenantID == tenant.ID {
			selected = append(selected, entry.TargetKind)
		}
	}
	require.ElementsMatch(t, []schedule.TargetKind{schedule.TargetPreset, schedule.TargetMatrix}, selected)
}

func TestLegacyRunsAreNotQueued(t *testing.T) {
	t.Parallel()

	e := e2eServer(t)
	actor := e.person(slug("suite-queue-owner")+"@example.com", "Queue owner")
	tenant := e.tenant(actor, "Queue archive")
	database := e.app.infra.Postgres
	repo := repositories.NewRunRepo(database.TxDB, database.Tx)
	legacy := run.Run{
		ID: uuid.New(), TenantID: tenant.ID, GrapheneNamespace: tenant.GrapheneNamespace,
		Status: run.StatusPending, Phase: run.PhaseQueued, Trigger: run.TriggerAPI,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	profile, err := uuid.Parse(e.yandexProfile(e.token(actor, tenant), tenant.Slug))
	require.NoError(t, err)
	legacy.Snapshot.ProviderProfile = run.Ref{ID: profile}
	require.NoError(t, repo.Insert(t.Context(), legacy, ""))
	queued, err := repo.QueuedOf(t.Context(), tenant.ID)
	require.NoError(t, err)
	require.Empty(t, queued)

	saved, err := repo.ByID(t.Context(), legacy.ID)
	require.NoError(t, err)
	require.Equal(t, run.StatusPending, saved.Status)
	admitted, err := repo.AdmitQueued(t.Context(), legacy.ID)
	require.NoError(t, err)
	require.False(t, admitted)
}

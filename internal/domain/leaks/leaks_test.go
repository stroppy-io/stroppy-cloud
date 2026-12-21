package leaks

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// fakeStore answers the accounts and the runs their machines name.
type fakeStore struct {
	accounts []Account
	owners   map[string]Owner
}

func (f *fakeStore) Accounts(context.Context) ([]Account, error) { return f.accounts, nil }

func (f *fakeStore) Owners(_ context.Context, _ uuid.UUID, shorts []string) (map[string]Owner, error) {
	out := map[string]Owner{}
	for _, short := range shorts {
		if owner, ok := f.owners[short]; ok {
			out[short] = owner
		}
	}

	return out, nil
}

func TestFind(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	long, recent := now.Add(-2*time.Hour), now.Add(-5*time.Minute)
	later := now.Add(time.Hour)
	tenant, profile := uuid.New(), uuid.New()
	machine := func(run, name string, created time.Time) spec.CloudMachine {
		return spec.CloudMachine{Name: spec.CloudNamePrefix("acme", run) + "-" + name, Zone: "ru-central1-d", CreatedAt: created}
	}
	finished, running, kept, gone, unknown, fresh, short :=
		"aaaaaaaa", "bbbbbbbb", "cccccccc", "dddddddd", "eeeeeeee", "ffffffff", "11111111"

	store := &fakeStore{
		accounts: []Account{{ProfileID: profile, TenantID: tenant, Tenant: "acme", Machines: []spec.CloudMachine{
			machine(finished, "db-1", long), machine(finished, "runner-1", long),
			machine(running, "db-1", long),
			machine(kept, "db-1", long),
			machine(gone, "db-1", long),
			machine(unknown, "db-1", long),
			machine(fresh, "db-1", recent),
			machine(short, "db-1", long),
			{Name: "stroppy-other-tenant-aaaaaaaa-db-1", CreatedAt: long},
		}}},
		owners: map[string]Owner{
			finished: {ID: uuid.New(), Terminal: true, FinishedAt: &long},
			running:  {ID: uuid.New()},
			kept:     {ID: uuid.New(), Terminal: true, FinishedAt: &long, KeepUntil: &later},
			gone:     {ID: uuid.New(), Terminal: true, FinishedAt: &long, Deleted: true},
			fresh:    {ID: uuid.New(), Terminal: true, FinishedAt: &recent},
			short:    {ID: uuid.New(), Terminal: true, FinishedAt: &recent},
		},
	}

	leaks, err := New(store, func() time.Time { return now }, 15*time.Minute).Find(context.Background())
	require.NoError(t, err)

	got := map[string]Reason{}
	count := map[string]int{}
	for _, leak := range leaks {
		require.Equal(t, tenant, leak.TenantID)
		require.Equal(t, profile, leak.ProfileID)
		got[leak.Run] = leak.Reason
		count[leak.Run] = len(leak.Machines)
	}

	require.Equal(t, map[string]Reason{
		finished: ReasonRunFinished, gone: ReasonRunDeleted, unknown: ReasonRunUnknown,
	}, got, "a live run, a kept stand, a just-finished run and a just-made machine are no leak")
	require.Equal(t, 2, count[finished], "a run's machines are one leak")
}

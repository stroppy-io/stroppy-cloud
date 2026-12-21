package repositories

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/leaks"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// LeaksRepo reads the provider accounts' platform machines and the runs
// their names point at.
type LeaksRepo struct {
	q *db.Queries
}

// NewLeaksRepo builds the repository.
func NewLeaksRepo(database tx.DB) *LeaksRepo {
	return &LeaksRepo{q: db.New(database)}
}

// Accounts are the profiles whose machines the quota pipeline listed.
func (r *LeaksRepo) Accounts(ctx context.Context) ([]leaks.Account, error) {
	rows, err := r.q.ProviderCloudMachines(ctx)
	if err != nil {
		return nil, infraf("leaks: accounts: %v", err)
	}

	out := make([]leaks.Account, 0, len(rows))

	for _, row := range rows {
		var machines []spec.CloudMachine
		if err := json.Unmarshal(row.CloudMachines, &machines); err != nil {
			return nil, infraf("leaks: machines of profile %s: %v", row.ID, err)
		}

		out = append(out, leaks.Account{ProfileID: row.ID, TenantID: row.TenantID, Tenant: row.Slug, Machines: machines})
	}

	return out, nil
}

// Owners are the tenant's runs by the first eight characters of their id.
func (r *LeaksRepo) Owners(ctx context.Context, tenantID uuid.UUID, shorts []string) (map[string]leaks.Owner, error) {
	rows, err := r.q.RunsByShortIds(ctx, db.RunsByShortIdsParams{TenantID: tenantID, Shorts: shorts})
	if err != nil {
		return nil, infraf("leaks: runs: %v", err)
	}

	out := make(map[string]leaks.Owner, len(rows))
	for _, row := range rows {
		out[row.ID.String()[:8]] = leaks.Owner{
			ID: row.ID, Terminal: run.Status(row.Status).Terminal(),
			FinishedAt: row.FinishedAt, KeepUntil: row.KeepUntil, Deleted: row.DeletedAt != nil,
		}
	}

	return out, nil
}

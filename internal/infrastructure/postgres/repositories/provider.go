package repositories

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// ProviderRepo stores provider profiles.
type ProviderRepo struct {
	q  *db.Queries
	tx lifecycleTransactor
}

var _ provider.Repository = (*ProviderRepo)(nil)

// NewProviderRepo builds the repo.
func NewProviderRepo(database tx.DB, tr lifecycleTransactor) *ProviderRepo {
	return &ProviderRepo{q: db.New(database), tx: tr}
}

func (r *ProviderRepo) Insert(ctx context.Context, p provider.Profile) error {
	return r.tx.Do(ctx, func(ctx context.Context) error {
		tenant, err := r.q.LockTenantLifecycle(ctx, p.TenantID)
		if err != nil {
			return err
		}
		if tenant.Retiring {
			return errs.Conflict("tenant is being deleted").Because("tenant_is_being_deleted")
		}
		return r.insert(ctx, p)
	})
}

func (r *ProviderRepo) insert(ctx context.Context, p provider.Profile) error {
	names, _ := json.Marshal(p.SecretNames) //nolint:errcheck // []string always marshals
	settings := p.Settings
	if len(settings) == 0 {
		settings = json.RawMessage("{}")
	}
	err := r.q.InsertProviderProfile(ctx, db.InsertProviderProfileParams{
		ID: p.ID, TenantID: p.TenantID, Name: p.Name, Kind: string(p.Kind), Settings: settings,
		SecretNames: names, Status: string(p.Status), CreatedBy: p.CreatedBy, VerifyRunID: p.VerifyRunID,
	})
	if err != nil {
		if isUnique(err) {
			return errs.Conflict("a profile with this name exists").Because("a_profile_with_this_name_exists")
		}
		return infraf("provider: insert: %v", err)
	}
	return nil
}

func (r *ProviderRepo) ByID(ctx context.Context, id uuid.UUID) (provider.Profile, error) {
	row, err := r.q.ProviderProfileByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return provider.Profile{}, errs.NotFound("provider profile")
		}
		return provider.Profile{}, infraf("provider: by id: %v", err)
	}
	return profileOf(row), nil
}

func (r *ProviderRepo) OfTenant(ctx context.Context, tenantID uuid.UUID) ([]provider.Profile, error) {
	rows, err := r.q.ProviderProfilesOfTenant(ctx, tenantID)
	if err != nil {
		return nil, infraf("provider: of tenant: %v", err)
	}
	out := make([]provider.Profile, 0, len(rows))
	for _, row := range rows {
		out = append(out, profileOf(db.ProviderProfileByIDRow(row)))
	}
	return out, nil
}

func (r *ProviderRepo) Ready(ctx context.Context) ([]provider.Profile, error) {
	rows, err := r.q.ReadyProviderProfiles(ctx)
	if err != nil {
		return nil, infraf("provider: ready: %v", err)
	}
	out := make([]provider.Profile, 0, len(rows))
	for _, row := range rows {
		out = append(out, profileOf(db.ProviderProfileByIDRow(row)))
	}
	return out, nil
}

func (r *ProviderRepo) Update(ctx context.Context, id uuid.UUID, name *string, settings json.RawMessage) error {
	row, err := r.q.UpdateProviderProfile(ctx, db.UpdateProviderProfileParams{ID: id, Name: name, Settings: settings})
	if err != nil {
		if isUnique(err) {
			return errs.Conflict("a profile with this name exists").Because("a_profile_with_this_name_exists")
		}
		return infraf("provider: update: %v", err)
	}

	if row.Updated == 0 {
		return errs.NotFound("provider profile")
	}
	return nil
}

func (r *ProviderRepo) SetStatus(ctx context.Context, id uuid.UUID, status provider.Status, reason, runID string) error {
	st := string(status)
	if _, err := r.q.SetProviderStatus(ctx, db.SetProviderStatusParams{ID: id, Status: st, StatusReason: reason, VerifyRunID: runID}); err != nil {
		return infraf("provider: set status: %v", err)
	}
	return nil
}

func (r *ProviderRepo) SetQuotas(ctx context.Context, id uuid.UUID, result provider.QuotasResult) error {
	quotas := result.Quotas
	if quotas == nil || result.UnavailableReason != "" {
		quotas = []provider.Quota{}
	}
	raw, _ := json.Marshal(quotas) //nolint:errcheck // always marshals

	// A listing the key may not read clears the list: nothing is known of
	// the machines then, and an old list would name leaks that are gone.
	var machines json.RawMessage

	if result.MachinesUnavailable == "" {
		listed := result.Machines
		if listed == nil {
			listed = []spec.CloudMachine{}
		}

		var err error
		if machines, err = json.Marshal(listed); err != nil {
			return infraf("provider: machines: %v", err)
		}
	}

	if _, err := r.q.SetProviderQuotas(ctx, db.SetProviderQuotasParams{
		ID: id, Quotas: raw, ObservedAt: &result.ObservedAt, UnavailableReason: result.UnavailableReason,
		Scope: result.Scope, CloudMachines: machines, CloudMachinesUnavailable: result.MachinesUnavailable,
	}); err != nil {
		return infraf("provider: set quotas: %v", err)
	}
	return nil
}

func (r *ProviderRepo) SoftDelete(ctx context.Context, id uuid.UUID) error {
	n, err := r.q.SoftDeleteProviderProfile(ctx, id)
	if err != nil {
		return infraf("provider: delete: %v", err)
	}
	if n == 0 {
		return errs.NotFound("provider profile")
	}
	return nil
}

func profileOf(row db.ProviderProfileByIDRow) provider.Profile {
	p := provider.Profile{
		ID: row.ID, TenantID: row.TenantID, Name: row.Name, Kind: provider.Kind(row.Kind), Settings: row.Settings,
		Status: provider.Status(row.Status), StatusReason: row.StatusReason, VerifiedAt: row.VerifiedAt,
		QuotasUnavailableReason: row.QuotasUnavailableReason, QuotasScope: row.QuotasScope,
		VerifyRunID: row.VerifyRunID, QuotasObservedAt: row.QuotasObservedAt, CreatedBy: row.CreatedBy, ConfigRevision: int(row.ConfigRevision),
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, SecretNames: []string{},
	}
	_ = json.Unmarshal(row.SecretNames, &p.SecretNames) //nolint:errcheck // stored by us
	if len(row.Quotas) > 0 {
		_ = json.Unmarshal(row.Quotas, &p.Quotas) //nolint:errcheck // stored by us
	}
	return p
}

func (r *ProviderRepo) BeginOperation(ctx context.Context, id uuid.UUID, status provider.Status, runID string) error {
	return r.tx.Do(ctx, func(ctx context.Context) error {
		p, err := r.ByID(ctx, id)
		if err != nil {
			return err
		}
		tenant, err := r.q.LockTenantLifecycle(ctx, p.TenantID)
		if err != nil {
			return err
		}
		if tenant.Retiring && status != provider.StatusDeleting {
			return errs.Conflict("tenant is being deleted").Because("tenant_is_being_deleted")
		}
		if _, err := r.q.LockProviderLifecycle(ctx, id); err != nil {
			return err
		}
		st := string(status)
		n, err := r.q.BeginProviderOperation(ctx, db.BeginProviderOperationParams{ID: id, Status: st, RunID: runID})
		if err != nil {
			return infraf("provider: begin operation: %v", err)
		}
		if n == 0 {
			return errs.Conflict("provider is busy, being deleted, or has active runs or kept stands").Because("provider_busy")
		}
		return nil
	})
}

func (r *ProviderRepo) FinishOperation(ctx context.Context, id uuid.UUID, runID string, status provider.Status, reason string) error {
	st := string(status)
	_, err := r.q.FinishProviderOperation(ctx, db.FinishProviderOperationParams{ID: id, RunID: runID, Status: st, Reason: reason, Revision: int32(provider.ConfigRevision)})
	if err != nil {
		return infraf("provider: finish operation: %v", err)
	}
	return nil
}

func (r *ProviderRepo) RetryUpgrade(ctx context.Context, id uuid.UUID, runID, reason string) error {
	if _, err := r.q.RetryProviderUpgrade(ctx, db.RetryProviderUpgradeParams{ID: id, RunID: runID, Reason: reason}); err != nil {
		return infraf("provider: retry upgrade: %v", err)
	}
	return nil
}

func (r *ProviderRepo) Stale(ctx context.Context, kind provider.Kind, revision int) ([]provider.Profile, error) {
	rows, err := r.q.StaleProviderConfigs(ctx, db.StaleProviderConfigsParams{Kind: string(kind), Revision: int32(revision)}) //nolint:gosec // a small constant
	if err != nil {
		return nil, infraf("provider: stale: %v", err)
	}
	out := make([]provider.Profile, 0, len(rows))
	for _, row := range rows {
		out = append(out, profileOf(db.ProviderProfileByIDRow(row)))
	}
	return out, nil
}

func (r *ProviderRepo) BeginUpgrade(ctx context.Context, id uuid.UUID, runID string, revision int) (bool, error) {
	var ok bool
	err := r.tx.Do(ctx, func(ctx context.Context) error {
		p, err := r.ByID(ctx, id)
		if err != nil {
			return err
		}
		// The same lock order as a launch: tenant, then profile.
		if _, err := r.q.LockTenantLifecycle(ctx, p.TenantID); err != nil {
			return err
		}
		if _, err := r.q.LockProviderLifecycle(ctx, id); err != nil {
			return err
		}
		n, err := r.q.BeginProviderUpgrade(ctx, db.BeginProviderUpgradeParams{ID: id, RunID: runID, Reason: provider.UpgradeReason, Revision: int32(revision)}) //nolint:gosec // a small constant
		if err != nil {
			return infraf("provider: begin upgrade: %v", err)
		}
		ok = n > 0
		return nil
	})
	return ok, err
}

func (r *ProviderRepo) Pending(ctx context.Context) ([]provider.Profile, error) {
	rows, err := r.q.PendingProviderOperations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]provider.Profile, 0, len(rows))
	for _, row := range rows {
		out = append(out, profileOf(db.ProviderProfileByIDRow(row)))
	}
	return out, nil
}

func (r *ProviderRepo) BeginTenantDeletion(ctx context.Context, id uuid.UUID) error {
	return r.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := r.q.LockTenantLifecycle(ctx, id); err != nil {
			return err
		}
		n, err := r.q.BeginTenantRetirement(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return errs.Conflict("tenant has active runs, kept stands or provider operations").Because("tenant_has_active_work")
		}
		return nil
	})
}

func (r *ProviderRepo) UpdateConfiguration(ctx context.Context, id uuid.UUID, name *string, settings json.RawMessage, credential, runID string) error {
	return r.tx.Do(ctx, func(ctx context.Context) error {
		if err := r.BeginOperation(ctx, id, provider.StatusVerifying, runID); err != nil {
			return err
		}
		if err := r.Update(ctx, id, name, settings); err != nil {
			return err
		}
		if credential == "" {
			return nil
		}
		p, err := r.ByID(ctx, id)
		if err != nil {
			return err
		}
		names := append([]string{credential}, p.SecretNames...)
		raw, err := json.Marshal(names)
		if err != nil {
			return err
		}
		return r.q.SetProviderSecretNames(ctx, db.SetProviderSecretNamesParams{ID: id, SecretNames: raw})
	})
}

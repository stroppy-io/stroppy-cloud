package repositories

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/settings"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
)

// SettingsRepo stores tenant settings.
type SettingsRepo struct {
	q *db.Queries
}

var (
	_ settings.Repository = (*SettingsRepo)(nil)
	_ run.QueueRules      = (*SettingsRepo)(nil)
)

// NewSettingsRepo builds the repo.
func NewSettingsRepo(database tx.DB) *SettingsRepo { return &SettingsRepo{q: db.New(database)} }

func (r *SettingsRepo) Ensure(ctx context.Context, tenantID uuid.UUID) (settings.Settings, error) {
	row, err := r.q.EnsureSettings(ctx, tenantID)
	if err != nil {
		return settings.Settings{}, infraf("settings: ensure: %v", err)
	}
	return settingsRow(db.UpdateSettingsRow(row)), nil
}

func (r *SettingsRepo) Update(ctx context.Context, tenantID uuid.UUID, p settings.Patch) (settings.Settings, error) {
	params := db.UpdateSettingsParams{TenantID: tenantID, RatingTenant: p.RatingTenant, RatingGlobal: p.RatingGlobal}
	params.RunRetentionDays = int64Of(p.RunRetentionDays)

	if p.DefaultKeep != nil {
		v := p.DefaultKeep.String()
		params.DefaultKeep = &v
	}
	if p.NotificationEmails != nil {
		params.NotificationEmails, _ = json.Marshal(p.NotificationEmails) //nolint:errcheck // []string always marshals
	}

	if err := queueParams(&params, &p.Queue); err != nil {
		return settings.Settings{}, err
	}

	row, err := r.q.UpdateSettings(ctx, params)
	if err != nil {
		return settings.Settings{}, infraf("settings: update: %v", err)
	}
	return settingsRow(row), nil
}

// QueueRules is what holds the tenant's queue.
func (r *SettingsRepo) QueueRules(ctx context.Context, tenantID uuid.UUID) (settings.Queue, error) {
	st, err := r.Ensure(ctx, tenantID)

	return st.Queue, err
}

// PauseQueue pauses the tenant's queue after failures in a row.
func (r *SettingsRepo) PauseQueue(ctx context.Context, tenantID uuid.UUID) error {
	reason := string(settings.PausedByFailures)
	if _, err := r.q.UpdateSettings(ctx, db.UpdateSettingsParams{TenantID: tenantID, QueuePause: &reason}); err != nil {
		return infraf("settings: pause queue: %v", err)
	}

	return nil
}

func queueParams(params *db.UpdateSettingsParams, patch *settings.QueuePatch) error {
	if patch.Paused != nil {
		reason := string(settings.NotPaused)
		if *patch.Paused {
			reason = string(settings.PausedByUser)
		}

		params.QueuePause = &reason
	}

	params.QueueSpareMachines = int64Of(patch.SpareMachines)
	params.QueueCreatingAtOnce = int64Of(patch.CreatingAtOnce)
	params.QueueStopAfterFailures = int64Of(patch.StopAfterFailures)

	if patch.AtOnce == nil {
		return nil
	}

	raw, err := json.Marshal(patch.AtOnce)
	if err != nil {
		return infraf("settings: queue limits: %v", err)
	}

	params.QueueAtOnce = raw

	return nil
}

func settingsRow(row db.UpdateSettingsRow) settings.Settings {
	st := settings.Settings{
		TenantID: row.TenantID, RunRetentionDays: int(row.RunRetentionDays), RatingTenant: row.RatingTenant,
		RatingGlobal: row.RatingGlobal, UpdatedAt: row.UpdatedAt, NotificationEmails: []string{},
		Queue: settings.Queue{
			Pause: settings.PauseReason(row.QueuePause), SpareMachines: int(row.QueueSpareMachines),
			CreatingAtOnce:    int(row.QueueCreatingAtOnce),
			StopAfterFailures: int(row.QueueStopAfterFailures), CountsFrom: row.QueueCountsFrom,
		},
	}
	st.DefaultKeep, _ = time.ParseDuration(row.DefaultKeep)            //nolint:errcheck // stored by us
	_ = json.Unmarshal(row.NotificationEmails, &st.NotificationEmails) //nolint:errcheck // stored by us
	_ = json.Unmarshal(row.QueueAtOnce, &st.Queue.AtOnce)
	return st
}

func int64Of(v *int) *int64 {
	if v == nil {
		return nil
	}

	return new(int64(*v))
}

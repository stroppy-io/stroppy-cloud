package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/stands"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// StandRepo stores the stands: their rows and their machines' measurements.
// What a stand holds lives in Graphene; the row owns the lease and the dirt.
type StandRepo struct{ q *db.Queries }

var _ stands.Repository = (*StandRepo)(nil)

// NewStandRepo builds the repository.
func NewStandRepo(database tx.DB) *StandRepo { return &StandRepo{q: db.New(database)} }

func (r *StandRepo) Insert(ctx context.Context, stand stands.Stand) error {
	labels, err := standLabels(stand.Labels)
	if err != nil {
		return infraf("stands: labels: %v", err)
	}

	if err := r.q.PutStand(ctx, db.PutStandParams{
		ID: stand.ID, TenantID: stand.TenantID, Name: stand.Name, Origin: string(stand.Origin), State: string(stand.State),
		Labels: labels, FromRun: stand.FromRun, KeepUntil: stand.KeepUntil,
	}); isUnique(err) {
		return fmt.Errorf("%w: %q", stands.ErrNameTaken, stand.Name)
	} else if err != nil {
		return infraf("stands: put: %v", err)
	}

	return nil
}

func (r *StandRepo) ByID(ctx context.Context, id uuid.UUID) (stands.Stand, error) {
	row, err := r.q.Stand(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return stands.Stand{}, stands.ErrNotFound
	} else if err != nil {
		return stands.Stand{}, infraf("stands: by id: %v", err)
	}

	stand, err := standOf(row)
	if err != nil {
		return stands.Stand{}, err
	}

	return stand, nil
}

func (r *StandRepo) ByName(ctx context.Context, tenantID uuid.UUID, name string) (stands.Stand, error) {
	row, err := r.q.StandByName(ctx, db.StandByNameParams{TenantID: tenantID, Name: name})
	if errors.Is(err, pgx.ErrNoRows) {
		return stands.Stand{}, stands.ErrNotFound
	} else if err != nil {
		return stands.Stand{}, infraf("stands: by name: %v", err)
	}

	stand, err := standOf(db.StandRow(row))
	if err != nil {
		return stands.Stand{}, err
	}

	return stand, nil
}

func (r *StandRepo) OfTenant(ctx context.Context, tenantID uuid.UUID) ([]stands.Stand, error) {
	rows, err := r.q.StandsOfTenant(ctx, tenantID)
	if err != nil {
		return nil, infraf("stands: of tenant: %v", err)
	}

	out := make([]stands.Stand, 0, len(rows))
	for i := range rows {
		row := rows[i]

		stand, decodeErr := standOf(db.StandRow(row))
		if decodeErr != nil {
			return nil, decodeErr
		}

		out = append(out, stand)
	}

	return out, nil
}

func (r *StandRepo) Update(ctx context.Context, stand stands.Stand) error {
	labels, err := standLabels(stand.Labels)
	if err != nil {
		return infraf("stands: labels: %v", err)
	}

	if err := r.q.UpdateStand(ctx, db.UpdateStandParams{ID: stand.ID, Name: stand.Name, Labels: labels}); err != nil {
		return infraf("stands: update: %v", err)
	}

	return nil
}

func (r *StandRepo) Lease(ctx context.Context, id, run uuid.UUID) (bool, error) {
	rows, err := r.q.LeaseStand(ctx, db.LeaseStandParams{ID: id, LeasedTo: &run})
	if err != nil {
		return false, infraf("stands: lease: %v", err)
	}

	return rows == 1, nil
}

func (r *StandRepo) Dirty(ctx context.Context, id, run uuid.UUID) error {
	if err := r.q.DirtyStand(ctx, db.DirtyStandParams{ID: id, DirtyBy: &run}); err != nil {
		return infraf("stands: dirty: %v", err)
	}

	return nil
}

func (r *StandRepo) Release(ctx context.Context, id uuid.UUID, forget bool) error {
	if _, err := r.q.ReleaseStand(ctx, db.ReleaseStandParams{ID: id, Forget: &forget}); err != nil {
		return infraf("stands: release: %v", err)
	}

	return nil
}

func (r *StandRepo) Delete(ctx context.Context, id uuid.UUID) (bool, error) {
	rows, err := r.q.DeleteStand(ctx, id)
	if err != nil {
		return false, infraf("stands: delete: %v", err)
	}

	return rows == 1, nil
}

func (r *StandRepo) PutCalib(ctx context.Context, standID uuid.UUID, machine string, calib spec.Calib) error {
	raw, err := json.Marshal(calib)
	if err != nil {
		return infraf("stands: calib: %v", err)
	}

	if err := r.q.PutStandCalib(ctx, db.PutStandCalibParams{
		StandID: standID, Machine: machine, Version: calib.Version, Calib: raw, MeasuredAt: calib.MeasuredAt,
	}); err != nil {
		return infraf("stands: put calib: %v", err)
	}

	return nil
}

func (r *StandRepo) Calibs(ctx context.Context, id uuid.UUID) (map[string]spec.Calib, error) {
	rows, err := r.q.StandCalibs(ctx, id)
	if err != nil {
		return nil, infraf("stands: calibs: %v", err)
	}

	out := make(map[string]spec.Calib, len(rows))
	for i := range rows {
		row := rows[i]

		var calib spec.Calib
		if err := json.Unmarshal(row.Calib, &calib); err != nil {
			return nil, infraf("stands: calib %s: %v", row.Machine, err)
		}

		calib.Version = row.Version
		calib.MeasuredAt = row.MeasuredAt
		out[row.Machine] = calib
	}

	return out, nil
}

// standOf decodes a row; its labels are a jsonb object of the server's own.
func standOf(row db.StandRow) (stands.Stand, error) {
	var labels map[string]string
	if err := json.Unmarshal(row.Labels, &labels); err != nil {
		return stands.Stand{}, infraf("stands: labels of %s: %v", row.Name, err)
	}

	return stands.Stand{
		ID: row.ID, TenantID: row.TenantID, Name: row.Name, Origin: stands.Origin(row.Origin), State: stands.State(row.State),
		Labels: labels, FromRun: row.FromRun, LeasedTo: row.LeasedTo, DirtyBy: row.DirtyBy, KeepUntil: row.KeepUntil,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}, nil
}

// standLabels is a labels map as the row keeps it.
func standLabels(labels map[string]string) (json.RawMessage, error) {
	raw, err := json.Marshal(labels)
	if err != nil {
		return nil, fmt.Errorf("stands: labels: %w", err)
	}

	return raw, nil
}

func (r *StandRepo) LeasePackStands(ctx context.Context, tenantID, runID uuid.UUID, names []string) (bool, error) {
	n, err := r.q.LeasePackStands(ctx, db.LeasePackStandsParams{TenantID: tenantID, RunID: &runID, Names: names})
	if err != nil {
		return false, infraf("stands: lease pack stands: %v", err)
	}

	return n == int64(len(names)), nil
}

func (r *StandRepo) FinishPackStand(ctx context.Context, id, runID uuid.UUID, dirty bool) error {
	_, err := r.q.FinishPackStand(ctx, db.FinishPackStandParams{ID: id, RunID: &runID, Dirty: dirty})
	if err != nil {
		return infraf("stands: finish pack stand: %v", err)
	}

	return nil
}

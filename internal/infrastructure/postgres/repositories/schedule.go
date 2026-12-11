package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/paging"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/schedule"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
)

// ScheduleRepo stores schedules and their firing history.
type ScheduleRepo struct{ q *db.Queries }

// NewScheduleRepo builds the repository.
func NewScheduleRepo(database tx.DB) *ScheduleRepo { return &ScheduleRepo{q: db.New(database)} }

func (r *ScheduleRepo) Insert(ctx context.Context, s schedule.Schedule) error {
	ov, _ := json.Marshal(s.Overrides) //nolint:errcheck // struct
	err := r.q.InsertSchedule(ctx, db.InsertScheduleParams{
		ID: s.ID, TenantID: s.TenantID, Name: s.Name, TargetKind: string(s.TargetKind), TargetID: s.TargetID, TargetName: s.TargetName,
		Cron: s.Cron, Timezone: s.Timezone, Enabled: s.Enabled, Overrides: ov, NextRunAt: s.NextRunAt, AuthorID: s.AuthorID,
	})
	if err != nil {
		return infraf("schedule: insert: %v", err)
	}
	return nil
}

func (r *ScheduleRepo) ByID(ctx context.Context, id uuid.UUID) (schedule.Schedule, error) {
	row, err := r.q.ScheduleByID(ctx, db.ScheduleByIDParams{ID: id, SupportedKinds: schedule.TargetKinds()})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return schedule.Schedule{}, errs.NotFound("schedule")
		}
		return schedule.Schedule{}, infraf("schedule: by id: %v", err)
	}
	out := []schedule.Schedule{scheduleOf(row)}
	if err := r.liveLastRuns(ctx, out); err != nil {
		return schedule.Schedule{}, err
	}
	return out[0], nil
}

func (r *ScheduleRepo) List(ctx context.Context, tenantID uuid.UUID, q schedule.ListQuery) ([]schedule.Schedule, error) {
	limit := paging.Probe(q.Limit, paging.Default)
	onlyEnabled, onlyDisabled := false, false
	if q.Enabled != nil {
		onlyEnabled, onlyDisabled = *q.Enabled, !*q.Enabled
	}

	rows, err := r.q.SchedulesOfTenant(ctx, db.SchedulesOfTenantParams{
		TenantID: tenantID, SupportedKinds: schedule.TargetKinds(), TargetKind: q.TargetKind,
		OnlyEnabled: onlyEnabled, OnlyDisabled: onlyDisabled, SortKey: q.Sort, Desc: q.Desc,
		Lim: int64(limit), Off: int64(q.Offset),
	})
	if err != nil {
		return nil, infraf("schedule: list: %v", err)
	}
	out := make([]schedule.Schedule, 0, len(rows))
	for _, row := range rows {
		out = append(out, scheduleOf(db.ScheduleByIDRow(row)))
	}
	return out, r.liveLastRuns(ctx, out)
}

func (r *ScheduleRepo) Upcoming(ctx context.Context, tenantID uuid.UUID, limit int) ([]schedule.Schedule, error) {
	rows, err := r.q.UpcomingSchedules(ctx, db.UpcomingSchedulesParams{
		TenantID: tenantID, SupportedKinds: schedule.TargetKinds(), Lim: int64(limit),
	})
	if err != nil {
		return nil, infraf("schedule: upcoming: %v", err)
	}
	out := make([]schedule.Schedule, 0, len(rows))
	for _, row := range rows {
		out = append(out, scheduleOf(db.ScheduleByIDRow(row)))
	}
	return out, r.liveLastRuns(ctx, out)
}

func (r *ScheduleRepo) Due(ctx context.Context, now time.Time) ([]schedule.Schedule, error) {
	rows, err := r.q.DueSchedules(ctx, db.DueSchedulesParams{Now: &now, SupportedKinds: schedule.TargetKinds()})
	if err != nil {
		return nil, infraf("schedule: due: %v", err)
	}
	out := make([]schedule.Schedule, 0, len(rows))
	for _, row := range rows {
		out = append(out, scheduleOf(db.ScheduleByIDRow(row)))
	}
	return out, nil
}

func (r *ScheduleRepo) Update(ctx context.Context, id uuid.UUID, p schedule.Patch, targetName string, nextRunAt *time.Time) error {
	params := db.UpdateScheduleParams{ID: id, Name: p.Name, TargetID: p.TargetID, Cron: p.Cron, Timezone: p.Timezone, Enabled: p.Enabled, NextRunAt: nextRunAt}
	if p.TargetKind != nil {
		k := string(*p.TargetKind)
		params.TargetKind = &k
	}
	if p.TargetKind != nil || p.TargetID != nil {
		params.TargetName = &targetName
	}
	if p.Overrides != nil {
		params.Overrides, _ = json.Marshal(p.Overrides) //nolint:errcheck // struct
	}
	n, err := r.q.UpdateSchedule(ctx, params)
	if err != nil {
		return infraf("schedule: update: %v", err)
	}
	if n == 0 {
		return errs.NotFound("schedule")
	}
	return nil
}

func (r *ScheduleRepo) SetFired(ctx context.Context, id uuid.UUID, nextRunAt *time.Time, last schedule.RunRef) error {
	raw, _ := json.Marshal(last) //nolint:errcheck // struct
	if err := r.q.SetScheduleFired(ctx, db.SetScheduleFiredParams{ID: id, NextRunAt: nextRunAt, LastRun: raw}); err != nil {
		return infraf("schedule: set fired: %v", err)
	}
	return nil
}

func (r *ScheduleRepo) Delete(ctx context.Context, id uuid.UUID) error {
	n, err := r.q.SoftDeleteSchedule(ctx, id)
	if err != nil {
		return infraf("schedule: delete: %v", err)
	}
	if n == 0 {
		return errs.NotFound("schedule")
	}
	return nil
}

func (r *ScheduleRepo) AddHistory(ctx context.Context, id uuid.UUID, ref schedule.RunRef) error {
	if err := r.q.InsertScheduleHistory(ctx, db.InsertScheduleHistoryParams{ScheduleID: id, Kind: ref.Kind, RefID: ref.ID, Name: ref.Name, Status: ref.Status, Error: ref.Error}); err != nil {
		return infraf("schedule: history: %v", err)
	}
	return nil
}

func (r *ScheduleRepo) History(ctx context.Context, id uuid.UUID, limit, offset int) ([]schedule.RunRef, error) {
	rows, err := r.q.ScheduleHistory(ctx, db.ScheduleHistoryParams{ScheduleID: id, Lim: int64(limit), Off: int64(offset)})
	if err != nil {
		return nil, infraf("schedule: history: %v", err)
	}
	out := make([]schedule.RunRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, schedule.RunRef{Kind: row.Kind, ID: row.RefID, Name: row.Name, Status: row.Status, Error: row.Error, At: row.At})
	}
	refs := make([]*schedule.RunRef, len(out))
	for i := range out {
		refs[i] = &out[i]
	}
	return out, r.liveStatuses(ctx, refs)
}

func (r *ScheduleRepo) liveLastRuns(ctx context.Context, ss []schedule.Schedule) error {
	refs := make([]*schedule.RunRef, 0, len(ss))
	for _, s := range ss {
		refs = append(refs, s.LastRun)
	}
	return r.liveStatuses(ctx, refs)
}

// liveStatuses replaces the status a fired ref was stored with by the
// current one: the run or suite run owns its status, a schedule only points
// at it. A ref without a run (the fire failed) keeps its stored outcome.
func (r *ScheduleRepo) liveStatuses(ctx context.Context, refs []*schedule.RunRef) error {
	ids := make([]uuid.UUID, 0, len(refs))
	for _, ref := range refs {
		if ref != nil && ref.ID != nil {
			ids = append(ids, *ref.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := r.q.FiredStatuses(ctx, db.FiredStatusesParams{Ids: ids})
	if err != nil {
		return infraf("schedule: fired statuses: %v", err)
	}
	status := make(map[uuid.UUID]string, len(rows))
	for _, row := range rows {
		status[row.ID] = row.Status
	}
	for _, ref := range refs {
		if ref == nil || ref.ID == nil {
			continue
		}
		if st, ok := status[*ref.ID]; ok {
			ref.Status = st
		}
	}
	return nil
}

func scheduleOf(row db.ScheduleByIDRow) schedule.Schedule {
	s := schedule.Schedule{
		ID: row.ID, TenantID: row.TenantID, Name: row.Name, TargetKind: schedule.TargetKind(row.TargetKind), TargetID: row.TargetID, TargetName: row.TargetName,
		Cron: row.Cron, Timezone: row.Timezone, Enabled: row.Enabled, NextRunAt: row.NextRunAt, AuthorID: row.AuthorID, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	_ = json.Unmarshal(row.Overrides, &s.Overrides) //nolint:errcheck // stored by us
	if len(row.LastRun) > 0 && string(row.LastRun) != "null" {
		var last schedule.RunRef
		if json.Unmarshal(row.LastRun, &last) == nil {
			s.LastRun = &last
		}
	}
	return s
}

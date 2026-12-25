package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
)

// ArchiveRepo keeps which runs' telemetry the archive holds.
type ArchiveRepo struct{ q *db.Queries }

var _ archive.Repository = (*ArchiveRepo)(nil)

// NewArchiveRepo builds the repository.
func NewArchiveRepo(database tx.DB) *ArchiveRepo { return &ArchiveRepo{q: db.New(database)} }

// archivedRun addresses a run's telemetry: the id Graphene knows it by, and
// the time from its start (its creation when it has none) to its end.
func archivedRun(
	runID uuid.UUID, namespace, graphene string, created time.Time, started, finished *time.Time, attempts int,
) archive.Run {
	run := archive.Run{
		ID: runID, Namespace: namespace, Graphene: graphene, Start: created, End: created, Attempts: attempts,
	}

	if graphene == "" {
		run.Graphene = runID.String()
	}

	if started != nil {
		run.Start = *started
	}

	if finished != nil {
		run.End = *finished
	}

	return run
}

// Pending are the runs to copy, oldest first.
func (r *ArchiveRepo) Pending(ctx context.Context, settled, now time.Time, limit int) ([]archive.Run, error) {
	rows, err := r.q.ArchivePending(ctx, db.ArchivePendingParams{Settled: &settled, Now: &now, Lim: int64(limit)})
	if err != nil {
		return nil, infraf("archive: runs to copy: %v", err)
	}

	out := make([]archive.Run, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		out = append(out, archivedRun(row.ID, row.GrapheneNamespace, row.GrapheneRunID,
			row.CreatedAt, row.StartedAt, row.FinishedAt, int(row.Attempts)))
	}

	return out, nil
}

// Begin notes that a copy started.
func (r *ArchiveRepo) Begin(ctx context.Context, runID uuid.UUID) error {
	if err := r.q.ArchiveBegin(ctx, runID); err != nil {
		return infraf("archive: begin: %v", err)
	}

	return nil
}

// Done notes a complete copy.
func (r *ArchiveRepo) Done(ctx context.Context, runID uuid.UUID, at time.Time, copied archive.Copied) error {
	if err := r.q.ArchiveDone(ctx, db.ArchiveDoneParams{
		RunID: runID, ArchivedAt: &at, SpansDropped: copied.SpansDropped,
	}); err != nil {
		return infraf("archive: done: %v", err)
	}

	return nil
}

// Failed notes why a copy failed and when it is tried again.
func (r *ArchiveRepo) Failed(ctx context.Context, runID uuid.UUID, retryAt time.Time, cause string) error {
	if err := r.q.ArchiveFailed(ctx, db.ArchiveFailedParams{RunID: runID, RetryAt: &retryAt, Error: cause}); err != nil {
		return infraf("archive: failed: %v", err)
	}

	return nil
}

// Deleted are the deleted runs the archive may still hold something of.
func (r *ArchiveRepo) Deleted(ctx context.Context, limit int) ([]archive.Run, error) {
	rows, err := r.q.ArchiveDeleted(ctx, int64(limit))
	if err != nil {
		return nil, infraf("archive: deleted runs: %v", err)
	}

	out := make([]archive.Run, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		out = append(out, archivedRun(row.ID, row.GrapheneNamespace, row.GrapheneRunID,
			row.CreatedAt, row.StartedAt, row.FinishedAt, int(row.Attempts)))
	}

	return out, nil
}

// Forget drops the note of a run the archive holds nothing of.
func (r *ArchiveRepo) Forget(ctx context.Context, runID uuid.UUID) error {
	if err := r.q.ArchiveForget(ctx, runID); err != nil {
		return infraf("archive: forget: %v", err)
	}

	return nil
}

// Holds tells whether a run's telemetry is read from the archive.
func (r *ArchiveRepo) Holds(ctx context.Context, namespace, graphene string) (bool, error) {
	row, err := r.q.ArchiveHolds(ctx, db.ArchiveHoldsParams{GrapheneNamespace: namespace, GrapheneRunID: graphene})
	if err != nil {
		return false, infraf("archive: holds: %v", err)
	}

	return row.Holds, nil
}

// Counts is how many runs the archive holds and how many wait.
func (r *ArchiveRepo) Counts(ctx context.Context, settled, now time.Time) (archive.Counts, error) {
	row, err := r.q.ArchiveCounts(ctx, db.ArchiveCountsParams{Settled: &settled, Now: &now})
	if err != nil {
		return archive.Counts{}, infraf("archive: counts: %v", err)
	}

	return archive.Counts{Archived: int(row.Archived), Waiting: int(row.Waiting), Failed: int(row.Failed)}, nil
}

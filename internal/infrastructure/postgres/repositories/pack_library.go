package repositories

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/matrices"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packlibrary"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
)

type PackLibraryRepo struct{ q *db.Queries }

func NewPackLibraryRepo(database tx.DB) *PackLibraryRepo {
	return &PackLibraryRepo{q: db.New(database)}
}

func packReadError(what string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errs.New(errs.CodeNotFound, what+" not found")
	}

	if isUnique(err) {
		return errs.Conflict(what + " already exists")
	}

	return fmt.Errorf("pack library %s: %w", what, err)
}

type definitionRow struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	Name        string
	Description string
	Definition  json.RawMessage
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func definitionOf[T any](row definitionRow) (packlibrary.Entry[T], error) {
	entry := packlibrary.Entry[T]{
		ID: row.ID, TenantID: row.TenantID, Name: row.Name,
		Description: row.Description, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	decoder := json.NewDecoder(bytes.NewReader(row.Definition))
	decoder.UseNumber()

	if err := decoder.Decode(&entry.Definition); err != nil {
		return packlibrary.Entry[T]{}, fmt.Errorf("decode definition: %w", err)
	}

	return entry, nil
}

func storeDefinition[T any](entry packlibrary.Entry[T], kind string, store func(json.RawMessage) (
	definitionRow, error),
) (packlibrary.Entry[T], error) {
	raw, err := json.Marshal(entry.Definition)
	if err != nil {
		return packlibrary.Entry[T]{}, fmt.Errorf("encode definition: %w", err)
	}

	saved, err := store(raw)
	if err != nil {
		return packlibrary.Entry[T]{}, packReadError(kind, err)
	}

	return definitionOf[T](saved)
}

func (r *PackLibraryRepo) Preset(ctx context.Context, tenantID, id uuid.UUID) (packlibrary.Preset, error) {
	row, err := r.q.PackPreset(ctx, db.PackPresetParams{TenantID: tenantID, ID: id})
	if err != nil {
		return packlibrary.Preset{}, packReadError("preset", err)
	}

	return definitionOf[packrun.Request](definitionRow(row))
}

func (r *PackLibraryRepo) Presets(ctx context.Context, tenantID uuid.UUID, q packlibrary.Query) (
	[]packlibrary.Preset, error,
) {
	rows, err := r.q.ListPackPresets(ctx, db.ListPackPresetsParams{
		TenantID: tenantID, Search: q.Search, Test: q.Test,
		BeforeTime: q.BeforeTime, BeforeID: q.BeforeID, PageSize: int64(q.Limit),
	})
	if err != nil {
		return nil, packReadError("presets", err)
	}

	out := make([]packlibrary.Preset, 0, len(rows))
	for i := range rows {
		entry, err := definitionOf[packrun.Request](definitionRow(rows[i]))
		if err != nil {
			return nil, err
		}

		out = append(out, entry)
	}

	return out, nil
}

func (r *PackLibraryRepo) WritePreset(ctx context.Context, entry packlibrary.Preset,
	create bool,
) (packlibrary.Preset, error) {
	return storeDefinition(entry, "preset", func(raw json.RawMessage) (definitionRow, error) {
		if create {
			row, err := r.q.PutPreset(ctx, db.PutPresetParams{
				TenantID: entry.TenantID, ID: entry.ID, Name: entry.Name, Description: entry.Description, Definition: raw,
			})

			return definitionRow(row), err
		}

		row, err := r.q.ReplacePackPreset(ctx, db.ReplacePackPresetParams{
			TenantID: entry.TenantID, ID: entry.ID, Name: entry.Name, Description: entry.Description, Definition: raw,
		})

		return definitionRow(row), err
	})
}

func (r *PackLibraryRepo) DeletePreset(ctx context.Context, tenantID, id uuid.UUID) error {
	n, err := r.q.DeletePackPreset(ctx, db.DeletePackPresetParams{TenantID: tenantID, ID: id})
	if err != nil {
		return packReadError("preset", err)
	}

	if n == 0 {
		return packReadError("preset", pgx.ErrNoRows)
	}

	return nil
}

func (r *PackLibraryRepo) Matrix(ctx context.Context, tenantID, id uuid.UUID) (packlibrary.Matrix, error) {
	row, err := r.q.PackMatrix(ctx, db.PackMatrixParams{TenantID: tenantID, ID: id})
	if err != nil {
		return packlibrary.Matrix{}, packReadError("matrix", err)
	}

	return definitionOf[matrices.Definition](definitionRow(row))
}

func (r *PackLibraryRepo) Matrices(ctx context.Context, tenantID uuid.UUID, q packlibrary.Query) (
	[]packlibrary.Matrix, error,
) {
	rows, err := r.q.ListPackMatrices(ctx, db.ListPackMatricesParams{
		TenantID: tenantID, Search: q.Search,
		BeforeTime: q.BeforeTime, BeforeID: q.BeforeID, PageSize: int64(q.Limit),
	})
	if err != nil {
		return nil, packReadError("matrices", err)
	}

	out := make([]packlibrary.Matrix, 0, len(rows))
	for i := range rows {
		entry, err := definitionOf[matrices.Definition](definitionRow(rows[i]))
		if err != nil {
			return nil, err
		}

		out = append(out, entry)
	}

	return out, nil
}

func (r *PackLibraryRepo) WriteMatrix(ctx context.Context, entry packlibrary.Matrix,
	create bool,
) (packlibrary.Matrix, error) {
	return storeDefinition(entry, "matrix", func(raw json.RawMessage) (definitionRow, error) {
		if create {
			row, err := r.q.PutMatrix(ctx, db.PutMatrixParams{
				TenantID: entry.TenantID, ID: entry.ID, Name: entry.Name, Description: entry.Description, Definition: raw,
			})

			return definitionRow(row), err
		}

		row, err := r.q.ReplacePackMatrix(ctx, db.ReplacePackMatrixParams{
			TenantID: entry.TenantID, ID: entry.ID, Name: entry.Name, Description: entry.Description, Definition: raw,
		})

		return definitionRow(row), err
	})
}

func (r *PackLibraryRepo) DeleteMatrix(ctx context.Context, tenantID, id uuid.UUID) error {
	n, err := r.q.DeletePackMatrix(ctx, db.DeletePackMatrixParams{TenantID: tenantID, ID: id})
	if err != nil {
		return packReadError("matrix", err)
	}

	if n == 0 {
		return packReadError("matrix", pgx.ErrNoRows)
	}

	return nil
}

type matrixRunRow struct {
	ID             uuid.UUID
	TenantID       uuid.UUID
	MatrixID       uuid.UUID
	Name           string
	IdempotencyKey string
	Snapshot       json.RawMessage
	CreatedAt      time.Time
}

func (r *PackLibraryRepo) MatrixRun(ctx context.Context, tenantID, id uuid.UUID) (packlibrary.MatrixRun, error) {
	row, err := r.q.PackMatrixRun(ctx, db.PackMatrixRunParams{TenantID: tenantID, ID: id})
	if err != nil {
		return packlibrary.MatrixRun{}, packReadError("matrix run", err)
	}

	return r.loadMatrixRun(ctx, matrixRunRow(row))
}

func (r *PackLibraryRepo) MatrixRuns(ctx context.Context, tenantID uuid.UUID, q packlibrary.Query) (
	[]packlibrary.MatrixRun, error,
) {
	rows, err := r.q.ListPackMatrixRuns(ctx, db.ListPackMatrixRunsParams{
		TenantID: tenantID, Search: q.Search, MatrixID: q.MatrixID,
		BeforeTime: q.BeforeTime, BeforeID: q.BeforeID, PageSize: int64(q.Limit),
	})
	if err != nil {
		return nil, packReadError("matrix runs", err)
	}

	out := make([]packlibrary.MatrixRun, 0, len(rows))
	for i := range rows {
		mr, err := r.loadMatrixRun(ctx, matrixRunRow(rows[i]))
		if err != nil {
			return nil, err
		}

		out = append(out, mr)
	}

	return out, nil
}

func (r *PackLibraryRepo) MatrixRunByKey(ctx context.Context, tenantID, id uuid.UUID,
	key string,
) (packlibrary.MatrixRun, bool, error) {
	row, err := r.q.PackMatrixRunByKey(ctx, db.PackMatrixRunByKeyParams{
		TenantID: tenantID, MatrixID: id,
		IdempotencyKey: key,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return packlibrary.MatrixRun{}, false, nil
	}

	if err != nil {
		return packlibrary.MatrixRun{}, false, packReadError("matrix run", err)
	}

	mr, err := r.loadMatrixRun(ctx, matrixRunRow(row))

	return mr, err == nil, err
}

func (r *PackLibraryRepo) PutMatrixRun(ctx context.Context, submission packlibrary.MatrixRun) (
	packlibrary.MatrixRun, error,
) {
	raw, err := json.Marshal(submission.Plan)
	if err != nil {
		return packlibrary.MatrixRun{}, fmt.Errorf("encode matrix run: %w", err)
	}

	row, err := r.q.PutMatrixRun(ctx, db.PutMatrixRunParams{
		ID: submission.ID, TenantID: submission.TenantID,
		MatrixID: submission.MatrixID, Name: submission.Name, IdempotencyKey: submission.Key, Snapshot: raw,
	})
	if err != nil {
		return packlibrary.MatrixRun{}, packReadError("matrix run", err)
	}

	return r.loadMatrixRun(ctx, matrixRunRow(row))
}

func (r *PackLibraryRepo) RecordCell(ctx context.Context, submission packlibrary.MatrixRun,
	cell packlibrary.Cell,
) error {
	var (
		affected int64
		err      error
	)

	if cell.RunID != nil {
		affected, err = r.q.PutMatrixRunCell(ctx, db.PutMatrixRunCellParams{
			TenantID: submission.TenantID, MatrixRunID: submission.ID,
			CellIndex: cell.Index, RunID: *cell.RunID,
		})
	} else {
		affected, err = r.q.RefuseMatrixRunCell(ctx, db.RefuseMatrixRunCellParams{
			TenantID:    submission.TenantID,
			MatrixRunID: submission.ID, CellIndex: cell.Index, Refusal: cell.Refusal,
		})
	}

	if err != nil {
		return packReadError("matrix run cell", err)
	}

	if affected == 0 {
		return errs.Conflict("matrix run cell already has an outcome")
	}

	return nil
}

// ReplaceCell writes the outcome of a cell again, whatever it was: the
// outcome of a retried cell.
func (r *PackLibraryRepo) ReplaceCell(ctx context.Context, submission packlibrary.MatrixRun, cell packlibrary.Cell,
) error {
	runID := uuid.Nil
	if cell.RunID != nil {
		runID = *cell.RunID
	}

	affected, err := r.q.SetMatrixRunCell(ctx, db.SetMatrixRunCellParams{
		TenantID: submission.TenantID, MatrixRunID: submission.ID,
		CellIndex: cell.Index, RunID: runID, Refusal: cell.Refusal,
	})
	if err != nil {
		return packReadError("matrix run cell", err)
	}

	if affected == 0 {
		return errs.NotFound("matrix run").Because("matrix_run_not_found")
	}

	return nil
}

func (r *PackLibraryRepo) loadMatrixRun(ctx context.Context, row matrixRunRow) (packlibrary.MatrixRun, error) {
	submission := packlibrary.MatrixRun{
		ID: row.ID, TenantID: row.TenantID, MatrixID: row.MatrixID, Name: row.Name,
		Key: row.IdempotencyKey, CreatedAt: row.CreatedAt,
	}
	decoder := json.NewDecoder(bytes.NewReader(row.Snapshot))
	decoder.UseNumber()

	if err := decoder.Decode(&submission.Plan); err != nil {
		return packlibrary.MatrixRun{}, fmt.Errorf("decode matrix run: %w", err)
	}

	rows, err := r.q.PackMatrixRunCells(ctx, db.PackMatrixRunCellsParams{TenantID: row.TenantID, MatrixRunID: row.ID})
	if err != nil {
		return packlibrary.MatrixRun{}, packReadError("matrix run cells", err)
	}

	for _, outcome := range rows {
		if outcome.CellIndex < 0 || int(outcome.CellIndex) >= len(submission.Plan.Cells) {
			return packlibrary.MatrixRun{}, errs.New(errs.CodeInternal, "matrix cell is outside its snapshot")
		}

		cell := &submission.Plan.Cells[outcome.CellIndex]
		cell.RunID, cell.Refusal = outcome.RunID, outcome.Refusal
	}

	return submission, nil
}

package packlibrary

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compare"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

// MatrixRunSummary compares only completed cells with the same frozen request.
type MatrixRunSummary struct {
	PreviousID *uuid.UUID       `json:"previous_id,omitempty"`
	Cells      []CellComparison `json:"cells"`
}

type CellComparison struct {
	Index         int32     `json:"index"`
	RunID         uuid.UUID `json:"run_id"`
	PreviousRunID uuid.UUID `json:"previous_run_id"`
	Better        int       `json:"better"`
	Worse         int       `json:"worse"`
	Same          int       `json:"same"`
	Missing       int       `json:"missing"`
}

func (s *Service) MatrixRunSummary(
	ctx context.Context, actor auth.Actor, tenantID, launchID uuid.UUID,
) (MatrixRunSummary, error) {
	out := MatrixRunSummary{Cells: []CellComparison{}}

	current, err := s.MatrixRun(ctx, actor, tenantID, launchID)
	if err != nil {
		return out, err
	}

	past, err := s.repo.MatrixRuns(ctx, tenantID, Query{
		MatrixID: current.MatrixID, BeforeTime: current.CreatedAt, BeforeID: current.ID, Limit: 1,
	})
	if err != nil || len(past) == 0 {
		return out, err
	}

	previous := &past[0]
	out.PreviousID = &previous.ID

	baseline, err := s.baselineCells(ctx, actor, previous)
	if err != nil {
		return out, err
	}

	observed, err := s.completedCells(ctx, actor, &current)
	if err != nil {
		return out, err
	}

	for i := range current.Plan.Cells {
		cell := &current.Plan.Cells[i]

		key, err := frozenCellKey(cell)
		if err != nil {
			return out, err
		}

		latest := observed[cellRunID(cell)]

		older := baseline[key]
		if latest == nil || len(older) == 0 {
			continue
		}

		baseline[key] = older[1:]
		out.Cells = append(out.Cells, cellComparison(cell.Index, older[0], latest))
	}

	return out, nil
}

func (s *Service) baselineCells(
	ctx context.Context, actor auth.Actor, matrix *MatrixRun,
) (map[[sha256.Size]byte][]*run.Run, error) {
	observed, err := s.completedCells(ctx, actor, matrix)
	if err != nil {
		return nil, err
	}

	byKey := make(map[[sha256.Size]byte][]*run.Run, len(observed))

	for i := range matrix.Plan.Cells {
		cell := &matrix.Plan.Cells[i]

		row := observed[cellRunID(cell)]
		if row == nil {
			continue
		}

		key, err := frozenCellKey(cell)
		if err != nil {
			return nil, err
		}

		byKey[key] = append(byKey[key], row)
	}

	return byKey, nil
}

func (s *Service) completedCells(
	ctx context.Context, actor auth.Actor, matrix *MatrixRun,
) (map[uuid.UUID]*run.Run, error) {
	rows, err := s.runs.List(ctx, actor, matrix.TenantID, run.ListQuery{
		MatrixRunID: matrix.ID.String(), Limit: len(matrix.Plan.Cells),
	})
	if err != nil {
		return nil, err
	}

	byID := make(map[uuid.UUID]*run.Run, len(rows))
	for i := range rows {
		row := &rows[i]
		if row.Status == run.StatusCompleted && row.Snapshot.Pack != nil {
			byID[row.ID] = row
		}
	}

	return byID, nil
}

func cellRunID(cell *Cell) uuid.UUID {
	if cell.RunID == nil {
		return uuid.Nil
	}

	return *cell.RunID
}

// The hash is private and includes the request, not the mutable row index.
func frozenCellKey(cell *Cell) ([sha256.Size]byte, error) {
	payload, err := json.Marshal(struct {
		Preset  uuid.UUID       `json:"preset"`
		Request packrun.Request `json:"request"`
	}{Preset: cell.PresetID, Request: cell.Request})
	if err != nil {
		return [sha256.Size]byte{}, fmt.Errorf("encode frozen matrix cell: %w", err)
	}

	return sha256.Sum256(payload), nil
}

func cellComparison(index int32, previous, current *run.Run) CellComparison {
	result := compare.Build([]run.Run{*previous, *current}, compare.Request{DeadbandPct: compare.DefaultDeadbandPct})
	counts := result.Columns[1].Verdict

	return CellComparison{
		Index: index, RunID: current.ID, PreviousRunID: previous.ID,
		Better: counts.Better, Worse: counts.Worse, Same: counts.Same, Missing: counts.Missing,
	}
}

package share

import (
	"context"
	"maps"
	"slices"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packlibrary"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

// MatrixReads resolves the authorized frozen launch, including refused cells.
type MatrixReads interface {
	MatrixRun(ctx context.Context, actor auth.Actor, tenantID, matrixRunID uuid.UUID) (packlibrary.MatrixRun, error)
}

// SharedMatrixRun is the public allowlist, not the launch plan.
type SharedMatrixRun struct {
	Name  string             `json:"name"`
	Cells []SharedMatrixCell `json:"cells"`
}

type SharedMatrixCell struct {
	Index    int32                 `json:"index"`
	Name     string                `json:"name"`
	Test     string                `json:"test"`
	Status   run.Status            `json:"status,omitempty"`
	Refusal  string                `json:"refusal,omitempty"`
	Measures []SharedMatrixMeasure `json:"measures,omitempty"`
}

type SharedMatrixMeasure struct {
	Key   string  `json:"key"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit,omitempty"`
}

func (s *Service) captureMatrix(
	ctx context.Context, actor auth.Actor, tenantID, matrixRunID uuid.UUID, withMeasures bool,
) (*SharedMatrixRun, error) {
	launch, err := s.matrices.MatrixRun(ctx, actor, tenantID, matrixRunID)
	if err != nil {
		return nil, err
	}

	cells := launch.Plan.Cells

	rows, err := s.runs.List(ctx, tenantID, run.ListQuery{MatrixRunID: matrixRunID.String(), Limit: len(cells)})
	if err != nil {
		return nil, err
	}

	byID := make(map[uuid.UUID]*run.Run, len(rows))
	for i := range rows {
		byID[rows[i].ID] = &rows[i]
	}

	out := &SharedMatrixRun{Name: launch.Name, Cells: make([]SharedMatrixCell, 0, len(cells))}
	for i := range cells {
		cell := &cells[i]

		item := SharedMatrixCell{Index: cell.Index, Name: cell.Name, Test: cell.Pin, Refusal: cell.Refusal}
		if item.Test == "" {
			item.Test = cell.Request.Test
		}

		if cell.RunID != nil {
			if row := byID[*cell.RunID]; row != nil {
				item.Status = row.Status
				if withMeasures {
					item.Measures = sharedMatrixMeasures(row.Summary.PackageMeasures)
				}
			}
		}

		out.Cells = append(out.Cells, item)
	}

	return out, nil
}

func sharedMatrixMeasures(measures map[string]run.PackMeasureResult) []SharedMatrixMeasure {
	out := make([]SharedMatrixMeasure, 0, len(measures))
	for _, key := range slices.Sorted(maps.Keys(measures)) {
		value := measures[key]
		out = append(out, SharedMatrixMeasure{Key: key, Value: value.Value, Unit: value.Unit})
	}

	return out
}

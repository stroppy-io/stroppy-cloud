package api

import (
	"context"
	"maps"
	"slices"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/compare"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

func comparisonOf(c compare.Comparison) oas.Comparison {
	out := oas.Comparison{BaselineRunID: oas.NewOptUUID(c.BaselineID), Columns: make([]oas.ComparisonColumnsItem, 0, len(c.Columns)), Metrics: make([]oas.ComparisonMetricsItem, 0, len(c.Metrics)), SpecDiff: oas.ComparisonSpecDiff{}}
	for _, col := range c.Columns {
		item := oas.ComparisonColumnsItem{
			RunID: col.Run.ID, Name: oas.NewOptString(col.Run.Name),
			Status:  oas.NewOptRunStatus(oas.RunStatus(col.Run.Status)),
			Summary: oas.NewOptRunSummary(summaryOf(col.Run.Summary)),
			Verdict: oas.NewOptComparisonColumnsItemVerdict(oas.ComparisonColumnsItemVerdict{Better: oas.NewOptInt(col.Verdict.Better), Worse: oas.NewOptInt(col.Verdict.Worse), Same: oas.NewOptInt(col.Verdict.Same), Missing: oas.NewOptInt(col.Verdict.Missing)}),
		}
		if pin := col.Run.Snapshot.Pack; pin != nil {
			item.Pack = oas.NewOptPackRunPin(oas.PackRunPin{Test: pin.Test, ClosureSHA256: pin.ClosureSHA256})
		}
		if col.Run.StartedAt != nil {
			item.StartedAt = oas.NewOptDateTime(*col.Run.StartedAt)
		}
		if d := compare.Duration(col.Run); d > 0 {
			item.Duration = oas.NewOptString(d.String())
		}
		out.Columns = append(out.Columns, item)
	}
	for _, row := range c.Metrics {
		item := oas.ComparisonMetricsItem{Key: row.Metric.Key, Title: oas.NewOptString(row.Metric.Title), HigherIsBetter: oas.NewOptBool(row.Metric.HigherIsBetter), Cells: make([]oas.ComparisonMetricsItemCellsItem, 0, len(row.Cells))}
		if row.Metric.Unit != "" {
			item.Unit = oas.NewOptString(row.Metric.Unit)
		}
		if row.Metric.Group != "" {
			item.Group = oas.NewOptString(row.Metric.Group)
		}
		for _, cell := range row.Cells {
			result := oas.ComparisonMetricsItemCellsItem{RunID: cell.RunID, Present: cell.Present}
			if cell.Verdict != "missing" {
				result.Verdict = oas.NewOptComparisonMetricsItemCellsItemVerdict(
					oas.ComparisonMetricsItemCellsItemVerdict(cell.Verdict),
				)
			}
			if cell.Present {
				result.Value = oas.NewOptFloat64(cell.Value)
			}
			if cell.DiffPct != nil {
				result.DiffPct = oas.NewOptFloat64(*cell.DiffPct)
			}

			item.Cells = append(item.Cells, result)
		}
		out.Metrics = append(out.Metrics, item)
	}

	for _, section := range slices.Sorted(maps.Keys(c.SpecDiff)) {
		for runID, changes := range c.SpecDiff[section] {
			key := runID.String()
			diff := out.SpecDiff[key]
			for _, ch := range changes {
				path := section
				if ch.Path != "" {
					path += "." + ch.Path
				}

				diff.Changes = append(diff.Changes, oas.DiffChangesItem{
					Path: path, Op: oas.DiffChangesItemOp(ch.Op),
					A: jx.Raw(ch.A), B: jx.Raw(ch.B),
				})
			}

			if len(diff.Changes) > 0 {
				out.SpecDiff[key] = diff
			}
		}
	}
	return out
}

func compareRequestOf(
	runIDs []uuid.UUID, baseline oas.OptUUID, keys []string, deadband oas.OptFloat64,
) compare.Request {
	req := compare.Request{
		RunIDs: runIDs, MetricKeys: keys, DeadbandPct: deadband.Or(compare.DefaultDeadbandPct),
	}
	if b, ok := baseline.Get(); ok {
		req.BaselineID = &b
	}

	return req
}

// CompareRuns — ad-hoc comparison.
func (h *Handler) CompareRuns(ctx context.Context, req *oas.CompareRequest, params oas.CompareRunsParams) (*oas.Comparison, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	c, err := h.deps.Compare.Compare(ctx, a, t.ID, compareRequestOf(req.RunIds, req.BaselineRunID, req.MetricKeys, req.DeadbandPct))
	if err != nil {
		return nil, err
	}
	out := comparisonOf(c)
	return &out, nil
}

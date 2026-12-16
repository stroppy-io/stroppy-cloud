package repositories

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrating"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

var _ packrating.Repository = (*ResultRepo)(nil)

// Packs lists the versions of the line with the tests that recorded rows in
// the scope.
func (r *ResultRepo) Packs(ctx context.Context, scope packrating.Scope) ([]packrating.Pack, error) {
	rows, err := r.q.PackRatingPacks(ctx, db.PackRatingPacksParams{
		Line: scope.Line, TenantID: scope.TenantID, Since: scope.Since, Test: scope.Test,
	})
	if err != nil {
		return nil, infraf("results: rating packs: %v", err)
	}

	out := make([]packrating.Pack, 0, len(rows))
	for _, row := range rows {
		out = append(out, packrating.Pack{Address: row.Pack, Test: row.Test})
	}

	return out, nil
}

// Lines lists the owner's package lines with globally published results.
func (r *ResultRepo) Lines(ctx context.Context, owner string, since time.Time) ([]packrating.Line, error) {
	rows, err := r.q.PackRatingLines(ctx, db.PackRatingLinesParams{Owner: owner, Since: since})
	if err != nil {
		return nil, infraf("results: rating lines: %v", err)
	}

	out := make([]packrating.Line, 0, len(rows))
	for _, row := range rows {
		// split_part of a non-null address is never null; the generator
		// cannot tell.
		if row.Line == nil {
			continue
		}

		_, name, _ := strings.Cut(*row.Line, "/")
		out = append(out, packrating.Line{Name: name, Runs: int(row.Runs)})
	}

	return out, nil
}

// Rows reads the recorded rows of one rank declaration in the scope.
func (r *ResultRepo) Rows(ctx context.Context, scope packrating.Scope, f packrating.Filter) ([]packrating.Row, error) {
	rows, err := r.q.PackRatingRows(ctx, db.PackRatingRowsParams{
		Packs: f.Packs, Test: f.Test, Measure: f.Measure, TenantID: scope.TenantID, Since: scope.Since, Origin: f.Origin,
	})
	if err != nil {
		return nil, infraf("results: rating rows: %v", err)
	}

	out := make([]packrating.Row, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		if row.FinishedAt == nil {
			return nil, infraf("results: rating rows: run %s of %s is not finished", row.RunID, row.Pack)
		}

		out = append(out, packrating.Row{
			Pack: row.Pack, Test: row.Test, Measure: row.Measure, Unit: row.Unit, Better: row.Better, Value: row.Value,
			Labels: labelsOf(row.Labels),
			Class:  row.Class, Hardware: row.Hardware, Origin: row.Origin, Provider: row.Provider, Region: row.Region,
			RunID: row.RunID, RecordedAt: row.RecordedAt, FinishedAt: *row.FinishedAt, TenantName: row.TenantName,
			Inputs: inputsOf(row.Inputs), Machines: machinesOf(row.Machines),
		})
	}

	return out, nil
}

// machinesOf decodes the readable hardware a run reported; a run without it
// (or with what does not read) has none: the entry shows no machines rather
// than failing the rating.
func machinesOf(raw json.RawMessage) []spec.HardwareGroup {
	var machines []spec.HardwareGroup
	if len(raw) == 0 || json.Unmarshal(raw, &machines) != nil {
		return nil
	}

	return machines
}

// inputsOf decodes the launch inputs a run stored; none is an empty map.
func inputsOf(raw json.RawMessage) map[string]any {
	inputs := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &inputs); err != nil {
			return map[string]any{}
		}
	}

	if inputs == nil {
		return map[string]any{}
	}

	return inputs
}

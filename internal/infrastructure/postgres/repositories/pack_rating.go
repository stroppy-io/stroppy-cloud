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

// Versions lists the versions of the scope's test that recorded rows.
func (r *ResultRepo) Versions(ctx context.Context, scope packrating.Scope) ([]string, error) {
	rows, err := r.q.TestRatingVersions(ctx, db.TestRatingVersionsParams{
		Test: scope.Test, TenantID: scope.TenantID, Since: scope.Since,
	})
	if err != nil {
		return nil, infraf("results: rating versions: %v", err)
	}

	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.Version)
	}

	return out, nil
}

// Rated lists the owner's tests with globally published results.
func (r *ResultRepo) Rated(ctx context.Context, owner string, since time.Time) ([]packrating.Rated, error) {
	rows, err := r.q.RatedTests(ctx, db.RatedTestsParams{Owner: owner, Since: since})
	if err != nil {
		return nil, infraf("results: rated tests: %v", err)
	}

	out := make([]packrating.Rated, 0, len(rows))
	for _, row := range rows {
		_, name, _ := strings.Cut(row.Test, "/")
		out = append(out, packrating.Rated{Name: name, Runs: int(row.Runs)})
	}

	return out, nil
}

// Rows reads the recorded rows of one rank declaration in the scope.
func (r *ResultRepo) Rows(ctx context.Context, scope packrating.Scope, f packrating.Filter) ([]packrating.Row, error) {
	rows, err := r.q.TestRatingRows(ctx, db.TestRatingRowsParams{
		Test: scope.Test, Versions: f.Versions, Measure: f.Measure, TenantID: scope.TenantID,
		Since: scope.Since, Origin: f.Origin,
	})
	if err != nil {
		return nil, infraf("results: rating rows: %v", err)
	}

	out := make([]packrating.Row, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		if row.FinishedAt == nil {
			return nil, infraf("results: rating rows: run %s of %s is not finished", row.RunID, scope.Test)
		}

		out = append(out, packrating.Row{
			Version: row.Version, Measure: row.Measure, Unit: row.Unit, Better: row.Better, Value: row.Value,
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

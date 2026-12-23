package repositories

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/results"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
)

// ResultRepo stores the results of measures (§12.2).
type ResultRepo struct{ q *db.Queries }

var _ results.Repository = (*ResultRepo)(nil)

// NewResultRepo builds the repository.
func NewResultRepo(database tx.DB) *ResultRepo { return &ResultRepo{q: db.New(database)} }

// Record writes a batch; every row is idempotent on (run, measure, labels),
// and a replay never moves a row back in time: a value older than the
// stored one leaves it as it is. A value without its instant is recorded now.
func (r *ResultRepo) Record(
	ctx context.Context, runID uuid.UUID, platform results.Platform, batch []results.Value,
) error {
	calib, err := calibOf(platform.Calib)
	if err != nil {
		return err
	}

	now := time.Now().UTC()

	for _, value := range batch {
		recordedAt := value.RecordedAt
		if recordedAt.IsZero() {
			recordedAt = now
		}

		labels, err := json.Marshal(value.Labels)
		if err != nil {
			return infraf("results: labels: %v", err)
		}

		err = r.q.PutRunResult(ctx, db.PutRunResultParams{
			RunID: runID, Measure: value.Measure, Value: value.Value, Unit: value.Unit, Better: value.Better, Labels: labels,
			Class: platform.Class, Hardware: platform.Hardware, Calib: calib, Origin: platform.Origin,
			Provider: platform.Provider, Region: platform.Region, Test: platform.Test, Version: platform.Version,
			RecordedAt: recordedAt,
		})
		if err != nil {
			return infraf("results: put: %v", err)
		}
	}

	return nil
}

// calibOf encodes the calibration (NULL when none).
func calibOf(calib map[string]float64) ([]byte, error) {
	if calib == nil {
		return nil, nil
	}

	raw, err := json.Marshal(calib)
	if err != nil {
		return nil, infraf("results: calib: %v", err)
	}

	return raw, nil
}

func (r *ResultRepo) OfRun(ctx context.Context, runID uuid.UUID) ([]results.Stored, error) {
	rows, err := r.q.RunResultsOfRun(ctx, runID)
	if err != nil {
		return nil, infraf("results: of run: %v", err)
	}

	out := make([]results.Stored, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		out = append(out, results.Stored{
			Measure: row.Measure, Value: row.Value, Unit: row.Unit, Better: row.Better, Labels: labelsOf(row.Labels),
			Class: row.Class, Hardware: row.Hardware, Origin: row.Origin, Provider: row.Provider, Region: row.Region,
			Test: row.Test, Version: row.Version, RecordedAt: row.RecordedAt,
		})
	}

	return out, nil
}

// labelsOf decodes a row's labels; an undecodable value is an empty set
// (the row was written by the server's own encoder).
func labelsOf(raw json.RawMessage) map[string]string {
	out := map[string]string{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]string{}
	}

	return out
}

package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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
			Provider: platform.Provider, Region: platform.Region, Pack: platform.Pack, Test: platform.Test,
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
			Pack: row.Pack, Test: row.Test, RecordedAt: row.RecordedAt,
		})
	}

	return out, nil
}

// Median is the median of a measure over comparable runs; ok is false
// when there is no such run.
func (r *ResultRepo) Median(ctx context.Context, query results.Comparable) (float64, bool, error) {
	params := db.RunResultMedianParams{
		Measure: query.Measure, Test: query.Test, Pack: query.Pack, Labels: json.RawMessage(query.Labels),
	}

	row, err := r.q.RunResultMedian(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && row.Median == nil) {
		return 0, false, nil
	}

	if err != nil {
		return 0, false, infraf("results: median: %v", err)
	}

	return numeric(row.Median)
}

// Best is the best value over comparable runs by the measure's direction.
func (r *ResultRepo) Best(ctx context.Context, query results.Comparable, better string) (results.Stored, bool, error) {
	params := db.RunResultBestParams{
		Measure: query.Measure, Test: query.Test, Pack: query.Pack,
		Labels: json.RawMessage(query.Labels), Better: better,
	}
	row, err := r.q.RunResultBest(ctx, params)

	return one(err, row.Value, row.Pack, row.RecordedAt)
}

// Latest is the newest value over comparable runs.
func (r *ResultRepo) Latest(ctx context.Context, query results.Comparable) (results.Stored, bool, error) {
	params := db.RunResultLatestParams{
		Measure: query.Measure, Test: query.Test, Pack: query.Pack, Labels: json.RawMessage(query.Labels),
	}
	row, err := r.q.RunResultLatest(ctx, params)

	return one(err, row.Value, row.Pack, row.RecordedAt)
}

// one maps a single-row answer; no row is "none", not an error.
func one(err error, value float64, pack string, recorded time.Time) (results.Stored, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return results.Stored{}, false, nil
	}

	if err != nil {
		return results.Stored{}, false, infraf("results: %v", err)
	}

	return results.Stored{Value: value, Pack: pack, RecordedAt: recorded}, true, nil
}

// numeric reads a percentile as a float; SQL NULL is "none".
func numeric(value any) (float64, bool, error) {
	switch number := value.(type) {
	case float64:
		return number, true, nil
	case nil:
		return 0, false, nil
	}

	return 0, false, nil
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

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

// Record writes a batch; every row is idempotent on (run, measure, labels).
func (r *ResultRepo) Record(ctx context.Context, runID uuid.UUID, platform results.Platform, batch []results.Value) error {
	for _, v := range batch {
		labels, err := json.Marshal(v.Labels)
		if err != nil {
			return infraf("results: labels: %v", err)
		}
		var calib []byte
		if platform.Calib != nil {
			if calib, err = json.Marshal(platform.Calib); err != nil {
				return infraf("results: calib: %v", err)
			}
		}
		err = r.q.PutRunResult(ctx, db.PutRunResultParams{
			RunID: runID, Measure: v.Measure, Value: v.Value, Unit: v.Unit, Better: v.Better, Labels: labels,
			Class: platform.Class, Hardware: platform.Hardware, Calib: calib, Origin: platform.Origin,
			Provider: platform.Provider, Region: platform.Region, Pack: platform.Pack, Test: platform.Test,
		})
		if err != nil {
			return infraf("results: put: %v", err)
		}
	}
	return nil
}

func (r *ResultRepo) OfRun(ctx context.Context, runID uuid.UUID) ([]results.Stored, error) {
	rows, err := r.q.RunResultsOfRun(ctx, runID)
	if err != nil {
		return nil, infraf("results: of run: %v", err)
	}
	out := make([]results.Stored, 0, len(rows))
	for _, row := range rows {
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
func (r *ResultRepo) Median(ctx context.Context, q results.Comparable) (median float64, ok bool, err error) {
	row, err := r.q.RunResultMedian(ctx, db.RunResultMedianParams{Measure: q.Measure, Test: q.Test, Pack: q.Pack, Labels: json.RawMessage(q.Labels)})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && row.Median == nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, infraf("results: median: %v", err)
	}
	return numeric(row.Median)
}

// Best is the best value over comparable runs by the measure's direction.
func (r *ResultRepo) Best(ctx context.Context, q results.Comparable, better string) (results.Stored, bool, error) {
	row, err := r.q.RunResultBest(ctx, db.RunResultBestParams{Measure: q.Measure, Test: q.Test, Pack: q.Pack, Labels: json.RawMessage(q.Labels), Better: better})
	return one(err, row.Value, row.Pack, row.RecordedAt)
}

// Latest is the newest value over comparable runs.
func (r *ResultRepo) Latest(ctx context.Context, q results.Comparable) (results.Stored, bool, error) {
	row, err := r.q.RunResultLatest(ctx, db.RunResultLatestParams{Measure: q.Measure, Test: q.Test, Pack: q.Pack, Labels: json.RawMessage(q.Labels)})
	return one(err, row.Value, row.Pack, row.RecordedAt)
}

func one(err error, value float64, pack string, at time.Time) (results.Stored, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return results.Stored{}, false, nil
	}
	if err != nil {
		return results.Stored{}, false, infraf("results: %v", err)
	}
	return results.Stored{Value: value, Pack: pack, RecordedAt: at}, true, nil
}

func numeric(v any) (median float64, ok bool, err error) {
	switch x := v.(type) {
	case float64:
		return x, true, nil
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

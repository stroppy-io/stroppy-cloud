// Package results is the results of measures (§12.2): a value per (run,
// measure, labels), written in batches, idempotent, with the platform
// labels every row carries; queries over comparable runs feed the ranks.
package results

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Platform is what the run was on; the same on every row of a run.
type Platform struct {
	// Class is the effective class of the loaded roles.
	Class string
	// Hardware is the fingerprint.
	Hardware string
	// Calib is the calibration (cpu_st, cpu_mt, mem_gbps, ...); nil when none.
	Calib map[string]float64
	// Origin is provisioned or brought.
	Origin string
	// Provider and Region name the cloud.
	Provider string
	Region   string
	// Pack is owner/name@version; Test is the test key.
	Pack string
	Test string
}

// Value is one measure's result of a run.
type Value struct {
	Measure    string
	Value      float64
	Unit       string
	Better     string
	Labels     map[string]string
	RecordedAt time.Time
}

// Stored is a stored result.
type Stored struct {
	Measure    string
	Value      float64
	Unit       string
	Better     string
	Labels     map[string]string
	Class      string
	Hardware   string
	Origin     string
	Provider   string
	Region     string
	Pack       string
	Test       string
	RecordedAt time.Time
}

// Comparable selects the runs a value is compared with: the measure of
// one test, the pack line, and the labels that must match.
type Comparable struct {
	Measure string
	Test    string
	// Pack is a LIKE pattern: stroppy/postgres-tpcc@%.
	Pack   string
	Labels string
}

// Repository stores results.
type Repository interface {
	// Record writes a batch, idempotent on (run, measure, labels).
	Record(ctx context.Context, runID uuid.UUID, platform Platform, batch []Value) error
	// OfRun lists a run's results.
	OfRun(ctx context.Context, runID uuid.UUID) ([]Stored, error)
	// Median is the median over comparable runs (brought hardware left out).
	Median(ctx context.Context, q Comparable) (float64, bool, error)
	// Best is the best value by the measure's direction.
	Best(ctx context.Context, q Comparable, better string) (Stored, bool, error)
	// Latest is the newest value.
	Latest(ctx context.Context, q Comparable) (Stored, bool, error)
}

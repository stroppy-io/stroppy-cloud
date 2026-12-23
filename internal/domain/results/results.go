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
	// Test is the test the run ran (owner/name), Version its release.
	Test    string
	Version string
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
	Test       string
	Version    string
	RecordedAt time.Time
}

// Repository stores results.
type Repository interface {
	// Record writes a batch, idempotent on (run, measure, labels).
	Record(ctx context.Context, runID uuid.UUID, platform Platform, batch []Value) error
	// OfRun lists a run's results.
	OfRun(ctx context.Context, runID uuid.UUID) ([]Stored, error)
}

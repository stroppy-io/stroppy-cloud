// Package compare is the ad-hoc comparison of runs (§16.8): metric rows
// against a baseline with verdicts, and a field-by-field diff of pinned
// package tests and visible inputs.
package compare

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/documents"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

const percentScale = 100

// DefaultDeadbandPct is the contract's default of `deadband_pct`: what a
// request that names none gets. A named zero is no tolerance at all.
const DefaultDeadbandPct = 1

// Request is what to compare.
type Request struct {
	RunIDs      []uuid.UUID
	BaselineID  *uuid.UUID
	MetricKeys  []string
	DeadbandPct float64
}

// Column is one compared run.
type Column struct {
	Run     run.Run
	Verdict VerdictCounts
}

// VerdictCounts summarizes a column against the baseline.
type VerdictCounts struct {
	Better, Worse, Same, Missing int
}

// Cell is one run's value of one metric.
type Cell struct {
	RunID   uuid.UUID
	Present bool
	Value   float64
	DiffPct *float64
	Verdict string // better|worse|same|baseline|missing
}

// Metric is a measure as its package declared it at run time.
type Metric struct {
	Key            string
	Title          string
	Unit           string
	HigherIsBetter bool
}

// MetricRow is one metric across the columns.
type MetricRow struct {
	Metric Metric
	Cells  []Cell
}

// Comparison is the result.
type Comparison struct {
	BaselineID uuid.UUID
	Columns    []Column
	Metrics    []MetricRow
	// SpecDiff contains package pin and visible input changes per run.
	SpecDiff map[string]map[uuid.UUID][]documents.Change
}

// Access resolves the caller.
type Access interface {
	RoleIn(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (slug, role string, err error)
}

// Service compares runs of one tenant.
type Service struct {
	runs   run.Repository
	access Access
}

// NewService wires the use case.
func NewService(runs run.Repository, access Access) *Service {
	return &Service{runs: runs, access: access}
}

// Compare loads the runs (all of the tenant) and compares them.
func (s *Service) Compare(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, req Request) (Comparison, error) {
	if _, _, err := s.access.RoleIn(ctx, actor, tenantID); err != nil {
		return Comparison{}, err
	}
	if len(req.RunIDs) < 2 || len(req.RunIDs) > 16 {
		return Comparison{}, errs.Invalid("run_ids: 2 to 16 runs").Because("run_ids_2_to_16_runs")
	}
	list, err := s.runs.ByIDs(ctx, req.RunIDs)
	if err != nil {
		return Comparison{}, err
	}
	byID := map[uuid.UUID]run.Run{}
	for _, r := range list {
		if r.TenantID == tenantID && r.Snapshot.Pack != nil {
			byID[r.ID] = r
		}
	}
	runs := make([]run.Run, 0, len(req.RunIDs))
	for _, id := range req.RunIDs {
		r, ok := byID[id]
		if !ok {
			return Comparison{}, errs.Newf(errs.CodeNotFound, "run %s not found", id).Because("run_not_found")
		}
		runs = append(runs, r)
	}

	return Build(runs, req), nil
}

// Build compares already loaded runs; the first is the baseline unless
// the request names one.
func Build(runs []run.Run, req Request) Comparison {
	// The runs are read through pointers: a run is heavy to copy per row.
	loaded := make([]*run.Run, len(runs))

	for i := range runs {
		loaded[i] = &runs[i]
	}

	baseline := pickBaseline(loaded, req.BaselineID)
	metrics, verdicts := metricRows(loaded, baseline, req)
	out := Comparison{
		BaselineID: baseline.ID, Metrics: metrics, SpecDiff: specDiff(loaded, baseline),
		Columns: make([]Column, 0, len(loaded)),
	}

	for _, row := range loaded {
		out.Columns = append(out.Columns, Column{Run: *row, Verdict: *verdicts[row.ID]})
	}

	return out
}

func pickBaseline(runs []*run.Run, id *uuid.UUID) *run.Run {
	if id != nil {
		for _, row := range runs {
			if row.ID == *id {
				return row
			}
		}
	}

	return runs[0]
}

func comparedKeys(runs []*run.Run, requested []string) []string {
	if len(requested) != 0 {
		return requested
	}

	seen := map[string]bool{}

	for _, row := range runs {
		for key := range maps.Keys(row.Summary.PackageMeasures) {
			seen[key] = true
		}
	}

	return slices.Sorted(maps.Keys(seen))
}

func metricRows(runs []*run.Run, baseline *run.Run, req Request) ([]MetricRow, map[uuid.UUID]*VerdictCounts) {
	keys := comparedKeys(runs, req.MetricKeys)

	counts := make(map[uuid.UUID]*VerdictCounts, len(runs))
	for _, row := range runs {
		counts[row.ID] = &VerdictCounts{}
	}

	rows := make([]MetricRow, 0, len(keys))
	for _, key := range keys {
		metric, ok := comparedMetric(key, baseline, runs)
		if !ok {
			continue
		}

		row := MetricRow{Metric: metric, Cells: make([]Cell, 0, len(runs))}
		baseValue, basePresent := comparedValue(baseline, metric)

		for _, candidate := range runs {
			cell := metricCell(candidate, baseline.ID, metric, baseValue, basePresent, req.DeadbandPct)
			row.Cells = append(row.Cells, cell)

			if cell.RunID != baseline.ID {
				countVerdict(counts[cell.RunID], cell.Verdict)
			}
		}

		rows = append(rows, row)
	}

	return rows, counts
}

func metricCell(
	candidate *run.Run, baselineID uuid.UUID, metric Metric, baseValue float64, basePresent bool, deadband float64,
) Cell {
	value, present := comparedValue(candidate, metric)
	cell := Cell{RunID: candidate.ID, Present: present, Value: value, Verdict: "missing"}

	if !present || !basePresent || (baseValue == 0 && value != 0) {
		return cell
	}

	if candidate.ID == baselineID {
		cell.Verdict = "baseline"

		return cell
	}

	cell.Verdict = verdictOf(metric.HigherIsBetter, value, baseValue, deadband)
	if baseValue != 0 {
		delta := (value - baseValue) / math.Abs(baseValue) * percentScale
		if !math.IsInf(delta, 0) {
			cell.DiffPct = &delta
		}
	}

	return cell
}

func countVerdict(counts *VerdictCounts, verdict string) {
	switch verdict {
	case "better":
		counts.Better++
	case "worse":
		counts.Worse++
	case "missing":
		counts.Missing++
	default:
		counts.Same++
	}
}

func specDiff(runs []*run.Run, baseline *run.Run) map[string]map[uuid.UUID][]documents.Change {
	out := make(map[string]map[uuid.UUID][]documents.Change, len(sections))
	for section, valueOf := range sections {
		baselineValue := valueOf(*baseline)
		diffs := map[uuid.UUID][]documents.Change{}

		for _, candidate := range runs {
			if candidate.ID == baseline.ID {
				continue
			}

			changes, err := documents.Diff(baselineValue, valueOf(*candidate))
			if err == nil {
				diffs[candidate.ID] = changes
			}
		}

		out[section] = diffs
	}

	return out
}

// The baseline's declared metadata defines the row. Do not reuse a
// catalog direction for a package merely because it chose the same key.
// betterHigher is what a package measure declares when a greater value is
// the better one.
const betterHigher = "higher"

func comparedMetric(key string, baseline *run.Run, runs []*run.Run) (Metric, bool) {
	if measure, ok := baseline.Summary.PackageMeasures[key]; ok {
		return packageMetric(key, measure), true
	}

	for _, r := range runs {
		if measure, declared := r.Summary.PackageMeasures[key]; declared {
			return packageMetric(key, measure), true
		}
	}

	return Metric{}, false
}

func packageMetric(key string, measure run.PackMeasureResult) Metric {
	return Metric{Key: key, Title: key, Unit: measure.Unit, HigherIsBetter: measure.Better == betterHigher}
}

func comparedValue(row *run.Run, metric Metric) (float64, bool) {
	if measure, ok := row.Summary.PackageMeasures[metric.Key]; ok {
		if measure.Unit != metric.Unit || (measure.Better == betterHigher) != metric.HigherIsBetter {
			return 0, false
		}

		return measure.Value, true
	}

	return 0, false
}

// sections are the compared parts of the package snapshot.
var sections = map[string]func(run.Run) json.RawMessage{
	"package": func(r run.Run) json.RawMessage {
		if r.Snapshot.Pack == nil {
			return none()
		}

		return encode(map[string]string{"test": r.Snapshot.Pack.Test, "closure_sha256": r.Snapshot.Pack.ClosureSHA256})
	},
	"inputs": func(r run.Run) json.RawMessage {
		if r.Snapshot.Pack == nil {
			return none()
		}

		return encode(r.Snapshot.Pack.VisibleInputs)
	},
}

// none is the section of a run that has none.
func none() json.RawMessage {
	return json.RawMessage(`{}`)
}

// encode is a map of strings as JSON, or nothing should it fail.
func encode[M ~map[string]string](values M) json.RawMessage {
	raw, err := json.Marshal(values)
	if err != nil {
		return nil
	}

	return raw
}

func verdictOf(higherIsBetter bool, value, base, deadbandPct float64) string {
	bound := math.Abs(base) * (deadbandPct / percentScale)
	if value == base || (value >= base-bound && value <= base+bound) {
		return "same"
	}

	if (value > base) == higherIsBetter {
		return "better"
	}

	return "worse"
}

// Duration of a run, for the columns.
func Duration(r run.Run) time.Duration {
	if r.DurationSeconds == nil {
		return 0
	}
	return time.Duration(*r.DurationSeconds * float64(time.Second))
}

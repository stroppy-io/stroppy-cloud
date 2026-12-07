// Package compare is the ad-hoc comparison of runs (§16.8): metric rows
// against a baseline with verdicts, and a field-by-field diff of the
// specs (params, configs, workload, sizes).
package compare

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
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

// MetricRow is one metric across the columns.
type MetricRow struct {
	Metric catalog.Metric
	Cells  []Cell
}

// Comparison is the result.
type Comparison struct {
	BaselineID uuid.UUID
	Columns    []Column
	Metrics    []MetricRow
	// SpecDiff: section (database, workload, sizes, configs.<role>) →
	// changes of each non-baseline run against the baseline, keyed by
	// run id.
	SpecDiff map[string]map[uuid.UUID][]library.Change
}

// Access resolves the caller.
type Access interface {
	RoleIn(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (slug, role string, err error)
}

// Service compares runs of one tenant.
type Service struct {
	runs    run.Repository
	access  Access
	catalog *catalog.Catalog
}

// NewService wires the use case.
func NewService(runs run.Repository, access Access, cat *catalog.Catalog) *Service {
	return &Service{runs: runs, access: access, catalog: cat}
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
		if r.TenantID == tenantID {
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
	return Build(runs, req, s.catalog), nil
}

// Build compares already loaded runs; the first is the baseline unless
// the request names one.
func Build(runs []run.Run, req Request, cat *catalog.Catalog) Comparison {
	// The runs are read through pointers: a run is heavy to copy per row.
	loaded := make([]*run.Run, len(runs))

	for i := range runs {
		loaded[i] = &runs[i]
	}

	baseline := loaded[0]
	if req.BaselineID != nil {
		for _, r := range loaded {
			if r.ID == *req.BaselineID {
				baseline = r
			}
		}
	}
	out := Comparison{BaselineID: baseline.ID, SpecDiff: map[string]map[uuid.UUID][]library.Change{}}
	keys := req.MetricKeys
	if len(keys) == 0 {
		seen := map[string]bool{}

		for _, r := range loaded {
			for key := range maps.Keys(r.Summary.Headline) {
				seen[key] = true
			}

			for key := range maps.Keys(r.Summary.PackageMeasures) {
				seen[key] = true
			}
		}

		keys = slices.Sorted(maps.Keys(seen))
	}
	defs := map[string]catalog.Metric{}
	if cat != nil {
		for _, m := range cat.MetricsFor("") {
			defs[m.Key] = m
		}
	}
	verdicts := map[uuid.UUID]*VerdictCounts{}
	for _, r := range loaded {
		verdicts[r.ID] = &VerdictCounts{}
	}
	for _, k := range keys {
		def, ok := defs[k]
		if !ok {
			def = catalog.Metric{Key: k, Title: k, HigherIsBetter: !lowerIsBetter(k)}
		}

		def = comparedMetric(k, baseline, loaded, def)
		row := MetricRow{Metric: def}

		base, baseOK := comparedValue(baseline, def)
		for _, candidate := range loaded {
			value, present := comparedValue(candidate, def)

			cell := Cell{RunID: candidate.ID, Present: present, Value: value}
			switch {
			case candidate.ID == baseline.ID:
				cell.Verdict = "baseline"
				if !present {
					cell.Verdict = "missing"
				}
			case !present || !baseOK || (base == 0 && value != 0):
				cell.Verdict = "missing"
				verdicts[candidate.ID].Missing++
			default:
				cell.Verdict = verdictOf(def.HigherIsBetter, value, base, req.DeadbandPct)
				if base != 0 {
					d := (value - base) / math.Abs(base) * percentScale
					if !math.IsInf(d, 0) {
						cell.DiffPct = &d
					}
				}

				switch cell.Verdict {
				case "better":
					verdicts[candidate.ID].Better++
				case "worse":
					verdicts[candidate.ID].Worse++
				default:
					verdicts[candidate.ID].Same++
				}
			}

			row.Cells = append(row.Cells, cell)
		}
		out.Metrics = append(out.Metrics, row)
	}

	for _, r := range loaded {
		out.Columns = append(out.Columns, Column{Run: *r, Verdict: *verdicts[r.ID]})
	}
	for section, of := range sections {
		diffs := map[uuid.UUID][]library.Change{}

		baseRaw := of(*baseline)
		for _, other := range loaded {
			if other.ID == baseline.ID {
				continue
			}

			changes, err := library.Diff(baseRaw, of(*other))
			if err != nil {
				continue
			}

			diffs[other.ID] = changes
		}
		out.SpecDiff[section] = diffs
	}
	return out
}

// The baseline's declared metadata defines the row. Do not reuse a
// catalog direction for a package merely because it chose the same key.
// betterHigher is what a package measure declares when a greater value is
// the better one.
const betterHigher = "higher"

func comparedMetric(key string, baseline *run.Run, runs []*run.Run, legacy catalog.Metric) catalog.Metric {
	if measure, ok := baseline.Summary.PackageMeasures[key]; ok {
		return packageMetric(key, measure)
	}

	if _, ok := baseline.Summary.Headline[key]; ok {
		return legacy
	}

	for _, r := range runs {
		if measure, declared := r.Summary.PackageMeasures[key]; declared {
			return packageMetric(key, measure)
		}
	}

	return legacy
}

// packageMetric is the catalog's row of a measure a package recorded.
func packageMetric(key string, measure run.PackMeasureResult) catalog.Metric {
	return catalog.Metric{Key: key, Title: key, Unit: measure.Unit, HigherIsBetter: measure.Better == betterHigher}
}

func comparedValue(row *run.Run, metric catalog.Metric) (float64, bool) {
	if measure, ok := row.Summary.PackageMeasures[metric.Key]; ok {
		if measure.Unit != metric.Unit || (measure.Better == betterHigher) != metric.HigherIsBetter {
			return 0, false
		}

		return measure.Value, true
	}

	value, ok := row.Summary.Headline[metric.Key]

	return value, ok
}

// sections are the compared parts of the snapshot: the old path's database,
// workload, sizes, configs and machines; a package run's pinned test with
// its closure and its launch inputs.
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
	"database": func(r run.Run) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"kind": r.Snapshot.Database.Kind, "version": r.Snapshot.Database.Version, "image": r.Snapshot.Database.Image, "params": r.Snapshot.Database.Params}) //nolint:errcheck // struct
		return b
	},
	"workload": func(r run.Run) json.RawMessage {
		b, _ := json.Marshal(r.Snapshot.Workload) //nolint:errcheck // struct
		return b
	},
	"sizes": func(r run.Run) json.RawMessage {
		b, _ := json.Marshal(r.Snapshot.Sizes) //nolint:errcheck // struct
		return b
	},
	"configs": func(r run.Run) json.RawMessage {
		b, _ := json.Marshal(r.Snapshot.EffectiveConfigs) //nolint:errcheck // struct
		return b
	},
	"machines": func(r run.Run) json.RawMessage {
		b, _ := json.Marshal(r.Snapshot.Machines) //nolint:errcheck // struct
		return b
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

// lowerIsBetter reads a native metric key (optionally "<segment>.<key>"):
// failures and retries are better fewer; counts and totals are volume,
// better more (iteration_duration_count is how many iterations were
// measured, not a latency); latencies and durations are better lower.
func lowerIsBetter(key string) bool {
	if i := strings.LastIndexByte(key, '.'); i >= 0 {
		key = key[i+1:]
	}

	switch {
	case strings.Contains(key, "failed") || strings.Contains(key, "error") || strings.Contains(key, "retry"):
		return true
	case strings.HasSuffix(key, "_count") || strings.HasSuffix(key, "_total"):
		return false
	}
	return strings.Contains(key, "latency") || strings.Contains(key, "duration")
}

// Duration of a run, for the columns.
func Duration(r run.Run) time.Duration {
	if r.DurationSeconds == nil {
		return 0
	}
	return time.Duration(*r.DurationSeconds * float64(time.Second))
}

package compare_test

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/documents"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compare"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

func TestBuild(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		key           string
		base, value   float64
		deadband      float64
		noBase        bool
		noValue       bool
		verdict       string
		percentage    float64
		hasPercentage bool
		counts        compare.VerdictCounts
	}{
		{name: "zero deadband", key: "tps", base: 100, value: 101, verdict: "better", percentage: 1, hasPercentage: true, counts: compare.VerdictCounts{Better: 1}},
		{name: "equal values at zero deadband", key: "tps", base: 100, value: 100, verdict: "same", hasPercentage: true, counts: compare.VerdictCounts{Same: 1}},
		{name: "positive boundary", key: "tps", base: 1000, value: 1100, deadband: 10, verdict: "same", percentage: 10, hasPercentage: true, counts: compare.VerdictCounts{Same: 1}},
		{name: "negative boundary", key: "latency", base: 1000, value: 900, deadband: 10, verdict: "same", percentage: -10, hasPercentage: true, counts: compare.VerdictCounts{Same: 1}},
		{name: "decimal boundary", key: "tps", base: 100, value: 100.1, deadband: 0.1, verdict: "same", percentage: 0.1, hasPercentage: true, counts: compare.VerdictCounts{Same: 1}},
		{name: "lower is better", key: "latency", base: 100, value: 98, deadband: 1, verdict: "better", percentage: -2, hasPercentage: true, counts: compare.VerdictCounts{Better: 1}},
		{name: "signed baseline", key: "tps", base: -100, value: -101, verdict: "worse", percentage: -1, hasPercentage: true, counts: compare.VerdictCounts{Worse: 1}},
		{name: "absent baseline", key: "tps", noBase: true, value: 100, verdict: "missing", counts: compare.VerdictCounts{Missing: 1}},
		{name: "absent candidate", key: "tps", noValue: true, base: 100, verdict: "missing", counts: compare.VerdictCounts{Missing: 1}},
		{name: "zero baseline and candidate", key: "tps", verdict: "same", counts: compare.VerdictCounts{Same: 1}},
		{name: "zero baseline with nonzero candidate", key: "tps", value: 100, verdict: "missing", counts: compare.VerdictCounts{Missing: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := run.Run{ID: uuid.New(), Summary: run.Summary{PackageMeasures: map[string]run.PackMeasureResult{}}}
			candidate := run.Run{ID: uuid.New(), Summary: run.Summary{PackageMeasures: map[string]run.PackMeasureResult{}}}
			better := "higher"
			if tc.key == "latency" {
				better = "lower"
			}

			if !tc.noBase {
				base.Summary.PackageMeasures[tc.key] = run.PackMeasureResult{Value: tc.base, Better: better}
			}
			if !tc.noValue {
				candidate.Summary.PackageMeasures[tc.key] = run.PackMeasureResult{Value: tc.value, Better: better}
			}
			cmp := compare.Build([]run.Run{candidate, base}, compare.Request{
				BaselineID: &base.ID, DeadbandPct: tc.deadband,
			})
			require.Equal(t, base.ID, cmp.BaselineID)
			require.Len(t, cmp.Columns, 2)
			require.Equal(t, candidate.ID, cmp.Columns[0].Run.ID)
			require.Equal(t, tc.counts, cmp.Columns[0].Verdict)
			require.Equal(t, base.ID, cmp.Columns[1].Run.ID)
			require.Equal(t, compare.VerdictCounts{}, cmp.Columns[1].Verdict)
			require.Len(t, cmp.Metrics, 1)
			require.Len(t, cmp.Metrics[0].Cells, 2)
			cell, baseline := cmp.Metrics[0].Cells[0], cmp.Metrics[0].Cells[1]
			require.Equal(t, !tc.noBase, baseline.Present)
			require.Nil(t, baseline.DiffPct)
			require.Equal(t, candidate.ID, cell.RunID)
			require.Equal(t, !tc.noValue, cell.Present)
			require.InDelta(t, tc.value, cell.Value, 0)
			require.Equal(t, tc.verdict, cell.Verdict)
			if tc.hasPercentage {
				require.NotNil(t, cell.DiffPct)
				require.InDelta(t, tc.percentage, *cell.DiffPct, 1e-12)
			} else {
				require.Nil(t, cell.DiffPct)
			}
		})
	}
}

func TestPackageComparisonIgnoresLegacyHeadline(t *testing.T) {
	t.Parallel()

	base := run.Run{ID: uuid.New(), Summary: run.Summary{
		Headline:        map[string]float64{"legacy_only": 90},
		PackageMeasures: map[string]run.PackMeasureResult{"score": {Value: 10, Better: "lower", Unit: "ms"}},
	}}
	other := run.Run{ID: uuid.New(), Summary: run.Summary{Headline: map[string]float64{"score": 5}}}
	out := compare.Build([]run.Run{base, other}, compare.Request{})
	require.Len(t, out.Metrics, 1)
	require.Equal(t, "score", out.Metrics[0].Metric.Key)
	require.False(t, out.Metrics[0].Cells[1].Present)
	require.Equal(t, "missing", out.Metrics[0].Cells[1].Verdict)
	require.ElementsMatch(t, []string{"package", "inputs"}, slices.Collect(maps.Keys(out.SpecDiff)))
}

func TestBuildPackageMeasureUsesDirectionAndUnit(t *testing.T) {
	t.Parallel()

	baseline := run.Run{ID: uuid.New(), Summary: run.Summary{PackageMeasures: map[string]run.PackMeasureResult{
		"score": {Value: 10, Unit: "ms", Better: "lower"},
	}}}
	candidate := run.Run{ID: uuid.New(), Summary: run.Summary{PackageMeasures: map[string]run.PackMeasureResult{
		"score": {Value: 9, Unit: "ms", Better: "lower"},
	}}}
	mismatch := run.Run{ID: uuid.New(), Summary: run.Summary{PackageMeasures: map[string]run.PackMeasureResult{
		"score": {Value: 8, Unit: "s", Better: "lower"},
	}}}

	comparison := compare.Build([]run.Run{baseline, candidate, mismatch}, compare.Request{})
	require.Len(t, comparison.Metrics, 1)
	metric := comparison.Metrics[0]
	require.Equal(t, "ms", metric.Metric.Unit)
	require.False(t, metric.Metric.HigherIsBetter)
	require.Equal(t, "better", metric.Cells[1].Verdict)
	require.Equal(t, "missing", metric.Cells[2].Verdict)
	require.Nil(t, metric.Cells[2].DiffPct)
}

// Package runs are compared by what they pinned and what they were given:
// the test with its closure, and the launch inputs without their secrets.
func TestBuildShowsWhatPackageRunsPinnedAndWereGiven(t *testing.T) {
	t.Parallel()

	packRun := func(test string, inputs map[string]string) run.Run {
		return run.Run{
			ID: uuid.New(), Snapshot: run.Snapshot{Pack: &run.PackSnapshot{
				Test: test, ClosureSHA256: "sha256:fixed", VisibleInputs: inputs,
			}},
		}
	}
	base := packRun("acme/x@v0/1.0.0/a", map[string]string{"warehouses": "7"})
	otherInputs := packRun("acme/x@v0/1.0.0/a", map[string]string{"warehouses": "2"})
	otherTest := packRun("acme/x@v0/1.0.0/b", map[string]string{"warehouses": "7"})

	cmp := compare.Build([]run.Run{base, otherInputs, otherTest}, compare.Request{})

	require.Empty(t, cmp.SpecDiff["inputs"][base.ID], "the baseline differs from nothing")
	require.Equal(t, []documents.Change{{Path: "warehouses", Op: "replace", A: json.RawMessage(`"7"`), B: json.RawMessage(`"2"`)}},
		cmp.SpecDiff["inputs"][otherInputs.ID])
	require.Equal(t, []documents.Change{{Path: "test", Op: "replace", A: json.RawMessage(`"acme/x@v0/1.0.0/a"`), B: json.RawMessage(`"acme/x@v0/1.0.0/b"`)}},
		cmp.SpecDiff["package"][otherTest.ID])
	require.Empty(t, cmp.SpecDiff["package"][otherInputs.ID], "the same test and closure")
}

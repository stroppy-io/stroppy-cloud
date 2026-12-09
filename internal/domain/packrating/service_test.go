package packrating

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

var clock = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

type fakeRepo struct {
	rows    []Row
	scopes  []Scope
	filters []Filter
	lines   []Line
	asked   []linesQuery
}

type linesQuery struct {
	owner string
	since time.Time
}

func (f *fakeRepo) Lines(_ context.Context, owner string, since time.Time) ([]Line, error) {
	f.asked = append(f.asked, linesQuery{owner: owner, since: since})

	return f.lines, nil
}

func (f *fakeRepo) Packs(_ context.Context, scope Scope) ([]Pack, error) {
	f.scopes = append(f.scopes, scope)

	seen := map[Pack]bool{}
	out := []Pack{}
	for _, row := range f.rows {
		if !inScope(row, scope) {
			continue
		}

		pack := Pack{Address: row.Pack, Test: row.Test}
		if !seen[pack] {
			seen[pack] = true
			out = append(out, pack)
		}
	}

	return out, nil
}

func (f *fakeRepo) Rows(_ context.Context, scope Scope, filter Filter) ([]Row, error) {
	f.scopes = append(f.scopes, scope)
	f.filters = append(f.filters, filter)

	out := []Row{}
	for _, row := range f.rows {
		if !inScope(row, scope) || row.Test != filter.Test || row.Measure != filter.Measure {
			continue
		}

		if filter.Origin != "" && row.Origin != filter.Origin {
			continue
		}

		for _, pack := range filter.Packs {
			if pack == row.Pack {
				out = append(out, row)

				break
			}
		}
	}

	return out, nil
}

// inScope keeps the line prefix, the window and the test of a scope; the
// tenant and status guards are SQL and the integration test proves them.
func inScope(row Row, scope Scope) bool {
	if len(row.Pack) < len(scope.Line) || row.Pack[:len(scope.Line)] != scope.Line || row.RecordedAt.Before(scope.Since) {
		return false
	}

	return scope.Test == "" || row.Test == scope.Test
}

type fakeReleases struct {
	releases map[string]packages.Release
	viewers  []*uuid.UUID
	err      error
}

func (f *fakeReleases) ReleaseOf(_ context.Context, tenantID *uuid.UUID, owner, name, ver string,
) (packages.Release, error,
) {
	f.viewers = append(f.viewers, tenantID)
	if f.err != nil {
		return packages.Release{}, f.err
	}

	release, ok := f.releases[owner+"/"+name+"@"+ver]
	if !ok {
		return packages.Release{}, errs.NotFound(owner + "/" + name).Because("pack_not_found")
	}

	return release, nil
}

func manifest() *abi.TestManifest {
	return &abi.TestManifest{
		Key:    "x",
		Schema: json.RawMessage(`{"fields":[{"name":"warehouses","int64":{}},{"name":"boom","bool":{}}]}`),
		Inputs: []abi.InputM{{Key: "warehouses", Default: float64(10)}, {Key: "boom"}},
		Ranks: []abi.RankM{
			{Key: "tps_best", Measure: "tps", Aggregate: "best", CompareBy: []string{"warehouses"}, Partition: []string{"hw_class"}},
			{Key: "lat_latest", Measure: "lat_ms", Aggregate: "latest", CompareBy: []string{"provider"}},
		},
	}
}

func releases() map[string]packages.Release {
	return map[string]packages.Release{
		"acme/x@0.1.0": {Owner: "acme", Name: "x", Version: "0.1.0", Tests: []*abi.TestManifest{manifest()}},
		"acme/x@0.2.0": {Owner: "acme", Name: "x", Version: "0.2.0", Tests: []*abi.TestManifest{manifest()}},
	}
}

var ids = map[string]uuid.UUID{
	"A": uuid.MustParse("00000000-0000-0000-0000-00000000000a"),
	"B": uuid.MustParse("00000000-0000-0000-0000-00000000000b"),
	"C": uuid.MustParse("00000000-0000-0000-0000-00000000000c"),
	"D": uuid.MustParse("00000000-0000-0000-0000-00000000000d"),
	"E": uuid.MustParse("00000000-0000-0000-0000-00000000000e"),
}

func row(id, pack, measure string, at time.Time, value float64, inputs map[string]any, class, origin string) Row {
	better, unit := "higher", "reqps"
	if measure == "lat_ms" {
		better, unit = "lower", "ms"
	}

	hour := at
	return Row{
		Pack: pack, Test: "x", Measure: measure, Unit: unit, Better: better, Value: value, Labels: map[string]string{},
		Class: class, Hardware: "fp-" + class, Origin: origin, Provider: "yandex", Region: "ru-central1",
		RunID: ids[id], RecordedAt: hour, FinishedAt: hour, TenantName: "Acme", Inputs: inputs,
	}
}

func fixture() (*fakeRepo, *fakeReleases) {
	at := func(hours float64) time.Time { return clock.Add(time.Duration(hours * float64(time.Hour))) }

	return &fakeRepo{rows: []Row{
		row("A", "acme/x@0.1.0", "tps", at(10), 20, map[string]any{"warehouses": float64(2)}, "s", OriginProvisioned),
		row("B", "acme/x@0.1.0", "tps", at(10.5), 30, map[string]any{}, "s", OriginProvisioned),
		row("C", "acme/x@0.2.0", "tps", at(11), 50, map[string]any{"warehouses": float64(2)}, "s", OriginProvisioned),
		row("D", "acme/x@0.2.0", "tps", at(11.5), 90, map[string]any{"warehouses": float64(2)}, "xl", OriginProvisioned),
		row("E", "acme/x@0.2.0", "tps", at(12), 70, map[string]any{"warehouses": float64(2)}, "s", OriginBrought),
		row("A", "acme/x@0.1.0", "lat_ms", at(10), 5, map[string]any{"warehouses": float64(2)}, "s", OriginProvisioned),
		row("C", "acme/x@0.2.0", "lat_ms", at(11), 7, map[string]any{"warehouses": float64(2)}, "s", OriginProvisioned),
		row("D", "acme/x@0.2.0", "lat_ms", at(11.5), 3, map[string]any{"warehouses": float64(2)}, "xl", OriginProvisioned),
	}}, &fakeReleases{releases: releases()}
}

type place struct {
	pack  string
	key   string
	rank  int
	value float64
}

func places(entries []Entry) []place {
	out := []place{}
	for _, e := range entries {
		out = append(out, place{e.Pack, e.Key, e.Rank, e.Value})
	}

	return out
}

func TestTenantTables(t *testing.T) {
	t.Parallel()

	tenant := uuid.MustParse("00000000-0000-0000-0000-0000000000aa")
	repo, rel := fixture()
	page, err := NewService(repo, rel, func() time.Time { return clock }).Tenant(context.Background(), tenant, Query{Owner: "acme", Name: "x"})
	require.NoError(t, err)

	require.Equal(t, Scope{Line: "acme/x", TenantID: tenant.String(), Since: clock.AddDate(0, 0, -30)}, repo.scopes[0])
	require.Len(t, repo.scopes, 3)
	require.Len(t, rel.viewers, 2)
	require.Equal(t, &tenant, rel.viewers[0])

	// Places count inside a table: the versions compete where compare_by and
	// the partition match; an unset input takes its declared default.
	require.Equal(t, []place{
		{"acme/x@0.2.0", "lat_latest", 1, 3},
		{"acme/x@0.1.0", "lat_latest", 2, 5},
		{"acme/x@0.1.0", "tps_best", 1, 30},
		{"acme/x@0.2.0", "tps_best", 1, 70},
		{"acme/x@0.1.0", "tps_best", 2, 20},
		{"acme/x@0.2.0", "tps_best", 1, 90},
	}, places(page.Entries))

	top := page.Entries[3]
	require.Equal(t, "x", top.Test)
	require.Equal(t, "tps", top.Measure)
	require.Equal(t, "best", top.Aggregate)
	require.Equal(t, "reqps", top.Unit)
	require.Equal(t, "higher", top.Better)
	require.InDelta(t, 60, top.Median, 1e-9)
	require.Equal(t, 2, top.Runs)
	require.Equal(t, ids["E"], top.RunID)
	require.Equal(t, OriginBrought, top.Origin)
	require.Equal(t, "s", top.Class)
	require.Equal(t, "fp-s", top.Hardware)
	require.Equal(t, map[string]string{"warehouses": "2"}, top.Compare)
	require.Equal(t, map[string]string{}, top.Labels)
	require.Equal(t, "Acme", top.TenantName)
	require.Equal(t, clock.Add(12*time.Hour), top.LastRunAt)

	defaulted := page.Entries[2]
	require.Equal(t, map[string]string{"warehouses": "10"}, defaulted.Compare)
	require.Equal(t, ids["B"], defaulted.RunID)
}

func TestNarrowing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		query  Query
		places []place
		check  func(t *testing.T, repo *fakeRepo)
	}{
		{
			name:   "origin keeps only brought hardware",
			query:  Query{Owner: "acme", Name: "x", Origin: OriginBrought},
			places: []place{{"acme/x@0.2.0", "tps_best", 1, 70}},
		},
		{
			name:   "one rank",
			query:  Query{Owner: "acme", Name: "x", Rank: "lat_latest"},
			places: []place{{"acme/x@0.2.0", "lat_latest", 1, 3}, {"acme/x@0.1.0", "lat_latest", 2, 5}},
			check: func(t *testing.T, repo *fakeRepo) {
				t.Helper()
				require.Len(t, repo.filters, 1)
				require.Equal(t, "lat_ms", repo.filters[0].Measure)
			},
		},
		{
			name:   "page after the first entry",
			query:  Query{Owner: "acme", Name: "x", Offset: 1, Limit: 2},
			places: []place{{"acme/x@0.1.0", "lat_latest", 2, 5}, {"acme/x@0.1.0", "tps_best", 1, 30}, {"acme/x@0.2.0", "tps_best", 1, 70}},
		},
		{
			name:   "page past the end",
			query:  Query{Owner: "acme", Name: "x", Offset: 6},
			places: []place{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, rel := fixture()
			page, err := NewService(repo, rel, func() time.Time { return clock }).Tenant(context.Background(), uuid.New(), tc.query)
			require.NoError(t, err)
			require.Equal(t, tc.places, places(page.Entries))
			if tc.check != nil {
				tc.check(t, repo)
			}
		})
	}
}

func TestPublicScope(t *testing.T) {
	t.Parallel()

	repo, rel := fixture()
	rel.releases["stroppy/x@0.1.0"] = packages.Release{Owner: SystemOwner, Name: "x", Version: "0.1.0", Tests: []*abi.TestManifest{manifest()}}
	for i := range repo.rows {
		if repo.rows[i].Pack == "acme/x@0.2.0" || repo.rows[i].Pack == "acme/x@0.1.0" {
			repo.rows[i].Pack = "stroppy/x@0.1.0"
		}
	}

	// The owner of a public query is ignored: the global rating is the system packages.
	page, err := NewService(repo, rel, func() time.Time { return clock }).Public(context.Background(), Query{Owner: "acme", Name: "x", Period: "all"})
	require.NoError(t, err)
	require.Equal(t, Scope{Line: "stroppy/x", Since: time.Time{}}, repo.scopes[0])
	require.Len(t, rel.viewers, 1)
	require.Nil(t, rel.viewers[0])
	require.Equal(t, []place{
		{"stroppy/x@0.1.0", "lat_latest", 1, 3},
		{"stroppy/x@0.1.0", "tps_best", 1, 30},
		{"stroppy/x@0.1.0", "tps_best", 1, 70},
		{"stroppy/x@0.1.0", "tps_best", 1, 90},
	}, places(page.Entries))
}

func TestPublicRatingDoesNotExposeSecretComparisonInputs(t *testing.T) {
	t.Parallel()
	repo, rel := fixture()
	view := manifest()
	view.Schema = json.RawMessage(`{"fields":[{"name":"warehouses","int64":{},"secret":true}]}`)
	rel.releases["stroppy/x@0.1.0"] = packages.Release{Owner: SystemOwner, Name: "x", Version: "0.1.0", Tests: []*abi.TestManifest{view}}
	for i := range repo.rows {
		repo.rows[i].Pack = "stroppy/x@0.1.0"
		repo.rows[i].Inputs = map[string]any{"warehouses": "synthetic-private-value"}
	}
	page, err := NewService(repo, rel, func() time.Time { return clock }).Public(t.Context(), Query{Name: "x", Period: "all"})
	require.NoError(t, err)
	for _, entry := range page.Entries {
		require.NotEqual(t, "tps_best", entry.Key)
		require.NotContains(t, entry.Compare, "warehouses")
	}
}

func TestRefusalsAndGaps(t *testing.T) {
	t.Parallel()

	tenant := uuid.New()
	tests := []struct {
		name   string
		query  Query
		repo   *fakeRepo
		rel    *fakeReleases
		code   errs.Code
		reason string
		empty  bool
	}{
		{name: "bad owner", query: Query{Owner: "Acme", Name: "x"}, code: errs.CodeInvalid, reason: "pack_inputs_invalid"},
		{name: "bad name", query: Query{Owner: "acme", Name: ""}, code: errs.CodeInvalid, reason: "pack_inputs_invalid"},
		{name: "bad period", query: Query{Owner: "acme", Name: "x", Period: "2h"}, code: errs.CodeInvalid, reason: "pack_inputs_invalid"},
		{name: "no recorded rows", query: Query{Owner: "acme", Name: "y"}, empty: true},
		{
			name: "release the viewer cannot see", query: Query{Owner: "acme", Name: "x"},
			rel: &fakeReleases{releases: map[string]packages.Release{}}, empty: true,
		},
		{
			name: "registry failure", query: Query{Owner: "acme", Name: "x"},
			rel: &fakeReleases{err: errors.New("registry down")},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, rel := fixture()
			if tc.repo != nil {
				repo = tc.repo
			}

			if tc.rel != nil {
				rel = tc.rel
			}

			page, err := NewService(repo, rel, func() time.Time { return clock }).Tenant(context.Background(), tenant, tc.query)
			if tc.code != "" {
				var got *errs.Error
				require.ErrorAs(t, err, &got)
				require.Equal(t, tc.code, got.Code)
				require.Equal(t, tc.reason, got.Reason)

				return
			}

			if tc.reason == "" && tc.rel != nil && tc.rel.err != nil {
				require.ErrorIs(t, err, tc.rel.err)

				return
			}

			require.NoError(t, err)
			require.Empty(t, page.Entries)
		})
	}
}

func TestMedianOf(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		values []float64
		median float64
	}{
		{name: "empty", values: []float64{}, median: 0},
		{name: "one", values: []float64{5}, median: 5},
		{name: "odd", values: []float64{9, 1, 5}, median: 5},
		{name: "even interpolated", values: []float64{900, 1300}, median: 1100},
		{name: "four", values: []float64{4, 1, 3, 2}, median: 2.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.InDelta(t, tc.median, medianOf(tc.values), 1e-9)
		})
	}
}

func TestAggregatePicksTheRun(t *testing.T) {
	t.Parallel()

	at := clock
	base := []Row{
		row("A", "acme/x@0.1.0", "tps", at, 20, nil, "s", OriginProvisioned),
		row("B", "acme/x@0.1.0", "tps", at.Add(time.Hour), 20, nil, "s", OriginProvisioned),
		row("C", "acme/x@0.1.0", "tps", at.Add(2*time.Hour), 10, nil, "s", OriginProvisioned),
	}
	rows := []*Row{&base[0], &base[1], &base[2]}

	// A tie on the best value goes to the later recording.
	require.Equal(t, ids["B"], bestOf(rows, true).RunID)
	require.Equal(t, ids["C"], bestOf(rows, false).RunID)
	require.Equal(t, ids["C"], latestOf(rows).RunID)
	require.Equal(t, ids["B"], nearestOf(rows, 20).RunID)
	agg := aggregateOf(rows, AggregateBest)
	require.InDelta(t, 20, agg.value, 1e-9)
	require.InDelta(t, 20, agg.median, 1e-9)
	require.Equal(t, 3, agg.runs)
	require.Equal(t, at.Add(2*time.Hour), agg.lastRunAt)
}

// The public lines are the system packages with globally published results
// in the period; a bad period is refused before the store is asked.
func TestPublicLines(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		period string
		since  time.Time
		err    bool
	}{
		{"default period", "", clock.AddDate(0, 0, -30), false},
		{"a week", "7d", clock.AddDate(0, 0, -7), false},
		{"all time", "all", time.Time{}, false},
		{"unknown period", "2w", time.Time{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo := &fakeRepo{lines: []Line{{Name: "postgres-tpcc", Runs: 3}, {Name: "ydb", Runs: 1}}}
			lines, err := NewService(repo, &fakeReleases{}, func() time.Time { return clock }).PublicLines(context.Background(), tc.period)
			if tc.err {
				require.Error(t, err)
				require.Empty(t, repo.asked)

				return
			}

			require.NoError(t, err)
			require.Equal(t, repo.lines, lines)
			require.Equal(t, []linesQuery{{owner: SystemOwner, since: tc.since}}, repo.asked)
		})
	}
}

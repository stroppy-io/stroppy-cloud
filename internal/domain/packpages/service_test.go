package packpages

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const (
	fixtureTest = "acme/check@v1/1.2.3/smoke"
	fixturePin  = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
)

type fixtureRuns struct{ run.Run }

func (r fixtureRuns) Get(_ context.Context, _ auth.Actor, tenant, id uuid.UUID) (run.Run, error) {
	if tenant != r.TenantID || id != r.ID {
		return run.Run{}, errs.NotFound("run")
	}

	return r.Run, nil
}

type fixtureRegistry struct {
	packages.Release
	// pinned are the releases of the closure by owner/name@version.
	pinned map[string]packages.Release
	// latest is the newest stable release of the line, when the line has one.
	latest *packages.Release
	// asked collects the versions read, when set.
	asked *[]string
}

func (r fixtureRegistry) LatestVersion(_ context.Context, tenant *uuid.UUID, module version.Module) (string, error) {
	if r.latest == nil || tenant == nil || module.String() != "acme/check@v1" {
		return "", errs.NotFound("package")
	}

	return r.latest.Version, nil
}

func (r fixtureRegistry) Pinned(_ context.Context, owner, name, version string) (packages.Release, error) {
	release, ok := r.pinned[owner+"/"+name+"@"+version]
	if !ok {
		return packages.Release{}, errs.NotFound("package")
	}

	return release, nil
}

func (r fixtureRegistry) ReleaseOf(_ context.Context, tenant *uuid.UUID, owner, name, version string) (packages.Release, error) {
	if r.asked != nil {
		*r.asked = append(*r.asked, version)
	}

	if r.latest != nil && version == r.latest.Version {
		return *r.latest, nil
	}

	if tenant == nil || owner != "acme" || name != "check" || version != "1.2.3" {
		return packages.Release{}, errs.NotFound("package")
	}

	return r.Release, nil
}

func encode(tb testing.TB, value any) json.RawMessage {
	tb.Helper()

	data, err := json.Marshal(value)
	require.NoError(tb, err)

	return data
}

func fixture(tb testing.TB) (run.Run, packages.Release) {
	tb.Helper()

	start := time.Unix(100, 0).UTC()
	end := start.Add(time.Minute)
	r := run.Run{
		ID: uuid.New(), TenantID: uuid.New(), Status: run.StatusCompleted, StartedAt: &start, FinishedAt: &end,
	}
	r.RunSpec = encode(tb, spec.PackRun{
		RunID: r.ID.String(), Tenant: "acme", Test: fixtureTest,
		Closure: spec.ClosureRef{SHA256: fixturePin},
	})
	r.Result = encode(tb, spec.PackResult{
		Test:  fixtureTest,
		Steps: []spec.StepWindow{{Key: "load", StartedAt: start, FinishedAt: end}},
		Rows: []spec.Row{
			{Measure: "rate", Value: 0, Labels: map[string]string{"tx": "write"}, Step: "load", At: end},
			{Measure: "rate", Value: 4, Labels: map[string]string{"tx": "read"}, At: end},
		},
	})
	widget := &abi.Widget{Kind: "tabs", Tabs: []abi.Tab{
		{Key: "primary", Widget: &abi.Widget{Kind: "stat", Sources: []*abi.Source{
			{Kind: abi.SrcMeasureValue, Measure: "rate", Labels: map[string]string{"tx": "write"}},
			{Kind: abi.SrcMeasureValue, Measure: "latency"},
		}}},
		{Key: "other", Widget: &abi.Widget{Kind: "stat", Sources: []*abi.Source{{Kind: abi.SrcCEL, Expr: "1 + 2 == 3"}}}},
	}}

	return r, packages.Release{ClosureSHA256: fixturePin, YankedAt: &end, Tests: []*abi.TestManifest{{
		Key: "smoke", Module: "acme/check@v1", Pages: map[string]*abi.Widget{abi.SurfaceResults: widget},
		Measures: []abi.MeasureM{{Key: "rate", Unit: "ops", Better: "higher"}, {Key: "latency", Unit: "ms", Better: "lower"}},
	}}}
}

func TestReadLiveStep(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	r.Status, r.FinishedAt, r.Result = run.StatusRunning, nil, nil
	r.State.PackSteps = []spec.StepWindow{{Key: "load", StartedAt: *r.StartedAt, ExpectedMS: 2000}}
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	timeline, err := s.Timeline(t.Context(), auth.Actor{}, r.TenantID, r.ID)
	require.NoError(t, err)
	require.Len(t, timeline.Steps, 1)
	require.Equal(t, "load", timeline.Steps[0].Key)
	require.Zero(t, timeline.Steps[0].FinishedAt)
}

func TestReadPinnedRun(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	ctx := t.Context()
	items, err := s.Results(ctx, auth.Actor{}, r.TenantID, r.ID)
	require.NoError(t, err)
	require.Len(t, items.Items, 2)
	require.Equal(t, "ops", items.Items[0].Unit)
	require.Equal(t, "higher", items.Items[0].Better)

	page, err := s.Render(ctx, auth.Actor{}, r.TenantID, r.ID, abi.SurfaceResults, RenderRequest{})
	require.NoError(t, err)
	require.Len(t, page.Frames, 2)
	require.Equal(t, []any{float64(0)}, page.Frames[0].Frames[0].Fields[0].Values)
	require.Empty(t, page.Frames[1].Frames)

	timeline, err := s.Timeline(ctx, auth.Actor{}, r.TenantID, r.ID)
	require.NoError(t, err)
	require.Equal(t, "load", timeline.Steps[0].Key)
}

func TestRenderScopeAndTabs(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	_, err = s.Render(t.Context(), auth.Actor{}, uuid.New(), r.ID, abi.SurfaceResults, RenderRequest{})
	require.Error(t, err)

	page, err := s.Render(t.Context(), auth.Actor{}, r.TenantID, r.ID, abi.SurfaceResults, RenderRequest{
		Tabs: map[string]string{abi.SurfaceResults: "other"},
	})
	require.NoError(t, err)
	require.Len(t, page.Frames, 1)
	require.Equal(t, []any{true}, page.Frames[0].Frames[0].Fields[0].Values)
}

func BenchmarkRender(b *testing.B) {
	r, release := fixture(b)
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(b, err)

	for b.Loop() {
		_, err := s.Render(b.Context(), auth.Actor{}, r.TenantID, r.ID, abi.SurfaceResults, RenderRequest{})
		if err != nil {
			b.Fatal(err)
		}
	}
}

type mapRuns map[uuid.UUID]run.Run

func (r mapRuns) Get(_ context.Context, _ auth.Actor, tenant, id uuid.UUID) (run.Run, error) {
	row, ok := r[id]
	if !ok || tenant != row.TenantID {
		return run.Run{}, errs.NotFound("run")
	}

	return row, nil
}

// A list renders one surface of many runs in one call: the page comes once
// per pinned test, the frames per run; a run that cannot be read is named
// and leaves the rest of the set intact.
func TestRenderSet(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	second, stranger, legacy := r, r, run.Run{ID: uuid.New(), TenantID: r.TenantID}
	second.ID = uuid.New()
	stranger.ID, stranger.TenantID = uuid.New(), uuid.New()
	release.Tests[0].Pages[abi.SurfaceRow] = &abi.Widget{Kind: "stat", Sources: []*abi.Source{
		{Kind: abi.SrcMeasureValue, Measure: "rate", Labels: map[string]string{"tx": "read"}},
	}}

	runs := mapRuns{r.ID: r, second.ID: second, stranger.ID: stranger, legacy.ID: legacy}
	s, err := New(runs, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	ids := []uuid.UUID{r.ID, second.ID, legacy.ID, stranger.ID, uuid.New(), r.ID}
	set, err := s.RenderSet(t.Context(), auth.Actor{}, r.TenantID, ids, abi.SurfaceRow, RenderRequest{Locale: "ru"})
	require.NoError(t, err)

	require.Len(t, set.Pages, 1, "one page per pinned test")
	require.Equal(t, "stat", set.Pages[fixtureTest].Widget.Kind)
	require.NotContains(t, string(encode(t, set.Pages[fixtureTest])), "frames", "a page carries no frames")

	for _, id := range []uuid.UUID{r.ID, second.ID} {
		one := set.Runs[id]
		require.Equal(t, fixtureTest, one.Test)
		require.Len(t, one.Frames, 1)
		require.False(t, one.Unavailable)
		require.Equal(t, []any{float64(4)}, one.Frames[0].Frames[0].Fields[0].Values)
	}

	for _, id := range []uuid.UUID{legacy.ID, stranger.ID, ids[4]} {
		require.True(t, set.Runs[id].Unavailable, "%s is not read", id)
		require.Empty(t, set.Runs[id].Frames)
	}
}

// The platform's run list reads runs of many tenants under one caller who
// authorized them all: every package run is rendered, a run of the old path
// and a deleted one are unavailable, and an empty list is an empty set.
func TestRenderRows(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	second := r
	second.ID, second.TenantID = uuid.New(), uuid.New()
	legacy := run.Run{ID: uuid.New(), TenantID: r.TenantID}
	deleted := r
	deleted.ID, deleted.DeletedAt = uuid.New(), &time.Time{}
	release.Tests[0].Pages[abi.SurfaceRow] = &abi.Widget{Kind: "stat", Sources: []*abi.Source{
		{Kind: abi.SrcMeasureValue, Measure: "rate", Labels: map[string]string{"tx": "read"}},
	}}
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	set, err := s.RenderRows(t.Context(), []run.Run{r, second, legacy, deleted, r}, abi.SurfaceRow, RenderRequest{Locale: "ru"})
	require.NoError(t, err)

	require.Len(t, set.Pages, 1, "one page for both tenants: the same pinned test")
	for _, id := range []uuid.UUID{r.ID, second.ID} {
		one := set.Runs[id]
		require.Equal(t, fixtureTest, one.Test)
		require.Len(t, one.Frames, 1)
		require.False(t, one.Unavailable)
	}
	for _, id := range []uuid.UUID{legacy.ID, deleted.ID} {
		require.True(t, set.Runs[id].Unavailable, "%s is not read", id)
	}
	require.Len(t, set.Runs, 4, "a repeated run is read once")

	empty, err := s.RenderRows(t.Context(), nil, abi.SurfaceRow, RenderRequest{})
	require.NoError(t, err)
	require.Empty(t, empty.Runs)
}

// The picks of a run are its test's, in order, each with its word in the
// language asked. A run that is no package run has none.
func TestPicksOfARun(t *testing.T) {
	t.Parallel()

	blobs := mapBlobs{}
	words := `{"tests.smoke":"Smoke","metrics.tx":"Transactions per second","smoke/metrics.p95":"Latency p95"}`
	sum := sha256.Sum256([]byte(words))
	r, release := fixture(t)
	release.Manifest = &packages.Manifest{Locales: "."}
	release.Files = map[string]packages.FileInfo{"en.json": {SHA256: hex.EncodeToString(sum[:]), Size: int64(len(words))}}
	blobs[hex.EncodeToString(sum[:])] = []byte(words)
	release.Tests[0].Metrics = []abi.PickM{
		{Key: "tx", Name: "stroppy_transactions_total", Fn: "rate", By: []string{"tx_name"}},
		{Key: "p95", Expr: "histogram_quantile(0.95, sum by (le) (rate(stroppy_iteration_duration_bucket[1m])))"},
	}
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, blobs, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	picks, err := s.Picks(t.Context(), auth.Actor{}, r.TenantID, r.ID, "en")
	require.NoError(t, err)
	require.Equal(t, []Pick{
		{Key: "tx", Title: "Transactions per second", Source: release.Tests[0].Metrics[0]},
		{Key: "p95", Title: "Latency p95", Source: release.Tests[0].Metrics[1]},
	}, picks)

	// A run that is no package run pins no test: there is nothing to pick.
	enroll := r
	enroll.RunSpec = encode(t, spec.PackRun{RunID: r.ID.String(), Tenant: "acme"})
	s, err = New(fixtureRuns{enroll}, fixtureRegistry{Release: release}, blobs, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	picks, err = s.Picks(t.Context(), auth.Actor{}, r.TenantID, r.ID, "en")
	require.NoError(t, err)
	require.Empty(t, picks)
}

// A comparison renders the `compare` surface of each run's pinned test: the
// page once, the frames per run. A release published with the bare
// `compare_auto` placeholder shows its results page as the comparison.
func TestRenderComparison(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	second := r
	second.ID = uuid.New()
	release.Tests[0].Pages[abi.SurfaceCompare] = &abi.Widget{Kind: "compare_auto"}
	s, err := New(mapRuns{r.ID: r, second.ID: second}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	ctx := t.Context()
	set, err := s.RenderComparison(ctx, auth.Actor{}, r.TenantID, []uuid.UUID{r.ID, second.ID}, RenderRequest{Locale: "ru"})
	require.NoError(t, err)

	require.Len(t, set.Pages, 1)
	require.Equal(t, "tabs", set.Pages[fixtureTest].Widget.Kind, "the results page stands in")
	for _, id := range []uuid.UUID{r.ID, second.ID} {
		one := set.Runs[id]
		require.Equal(t, fixtureTest, one.Test)
		require.Len(t, one.Frames, 2)
		require.False(t, one.Unavailable)
	}

	// A page the package declares is rendered as it is.
	release.Tests[0].Pages[abi.SurfaceCompare] = &abi.Widget{Kind: "stat", Sources: []*abi.Source{
		{Kind: abi.SrcMeasureValue, Measure: "rate", Labels: map[string]string{"tx": "read"}},
	}}
	set, err = s.RenderComparison(ctx, auth.Actor{}, r.TenantID, []uuid.UUID{r.ID}, RenderRequest{})
	require.NoError(t, err)
	require.Equal(t, "stat", set.Pages[fixtureTest].Widget.Kind)
	require.Equal(t, []any{float64(4)}, set.Runs[r.ID].Frames[0].Frames[0].Fields[0].Values)

	for name, ids := range map[string][]uuid.UUID{
		"no runs":          nil,
		"more than a page": slices.Repeat([]uuid.UUID{r.ID}, maxSet+1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := s.RenderComparison(t.Context(), auth.Actor{}, r.TenantID, ids, RenderRequest{})
			require.Equal(t, errs.CodeLimit, errs.CodeOf(err))
		})
	}
}

// A set is bounded: only the list surfaces, at most one page of runs.
func TestRenderSetLimits(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		ids     []uuid.UUID
		surface string
		code    errs.Code
	}{
		"no runs":          {nil, abi.SurfaceRow, errs.CodeLimit},
		"another surface":  {[]uuid.UUID{r.ID}, abi.SurfaceResults, errs.CodeInvalid},
		"more than a page": {slices.Repeat([]uuid.UUID{r.ID}, maxSet+1), abi.SurfaceRow, errs.CodeLimit},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := s.RenderSet(t.Context(), auth.Actor{}, r.TenantID, tc.ids, tc.surface, RenderRequest{})
			require.Equal(t, tc.code, errs.CodeOf(err))
		})
	}

	set, err := s.RenderSet(t.Context(), auth.Actor{}, r.TenantID, slices.Repeat([]uuid.UUID{r.ID}, maxSet), abi.SurfaceTile, RenderRequest{})
	require.NoError(t, err)
	require.Len(t, set.Runs, 1)
}

// fixtureSources answers every metric source with one series over time.
type fixtureSources struct{}

func (fixtureSources) Read(context.Context, *SourceRequest) ([]Frame, error) {
	return []Frame{{Fields: []Field{
		{Name: "time", Type: "time", Values: []any{int64(1), int64(2)}},
		{Name: "value", Type: "number", Labels: map[string]string{"tx": "read"}, Values: []any{3.0, 4.0}},
	}}}, nil
}

// A measure's live series is read from its metric and named as the measure,
// with the measure's unit: a cell's line says which measure it draws.
func TestRenderMeasureSeriesFromMetric(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	test := release.Tests[0]
	test.Measures[0].Series = &abi.Source{Kind: abi.SrcMetric, Expr: "sum(rate_total)"}
	test.Pages[abi.SurfaceRow] = &abi.Widget{Kind: "sparkline", Sources: []*abi.Source{
		{Kind: abi.SrcMeasureSeries, Measure: "rate"},
	}}
	r.GrapheneNamespace = "t-acme"
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, fixtureSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	set, err := s.RenderRows(t.Context(), []run.Run{r}, abi.SurfaceRow, RenderRequest{Locale: "en"})
	require.NoError(t, err)

	frames := set.Runs[r.ID].Frames
	require.Len(t, frames, 1)
	require.Equal(t, []Frame{{Name: "rate", Fields: []Field{
		{Name: "time", Type: "time", Values: []any{int64(1), int64(2)}},
		{Name: "rate", Type: "number", Unit: "ops", Labels: map[string]string{"tx": "read"}, Values: []any{3.0, 4.0}},
	}}}, frames[0].Frames)
}

// A stand operation pins no test: its timeline is the platform's phases and
// failure alone.
func TestTimelineOfStandOperation(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	r.RunSpec = encode(t, spec.PackRun{RunID: r.ID.String(), Tenant: "acme"})
	r.Result = encode(t, spec.PackResult{Failure: &spec.Failure{
		Type: "platform", Key: "machine_unavailable", Params: map[string]string{"machine": "lab-1"},
	}})
	r.Snapshot.Pack = &run.PackSnapshot{StandOp: &run.StandOpSnapshot{Stand: "lab", Kind: run.StandOpEnroll}}
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	page, err := s.Timeline(t.Context(), auth.Actor{}, r.TenantID, r.ID)
	require.NoError(t, err)
	require.Empty(t, page.Steps)
	require.Equal(t, &Failure{
		Type: "platform", Key: "machine_unavailable", Platform: "machine_unavailable",
		Params: map[string]string{"machine": "lab-1"},
	}, page.Failure)

	_, err = s.Render(t.Context(), auth.Actor{}, r.TenantID, r.ID, abi.SurfaceResults, RenderRequest{})
	require.Error(t, err, "a stand operation has no pages")
}

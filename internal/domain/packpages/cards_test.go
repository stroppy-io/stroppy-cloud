package packpages

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// fixtureHistory answers the earlier runs it holds and remembers what it
// was asked.
type fixtureHistory struct {
	runs  []run.Run
	asked *[]string
}

func (h fixtureHistory) ScoredBefore(_ context.Context, _ uuid.UUID, line, measure string, _ time.Time, _ int) (
	[]run.Run, error,
) {
	*h.asked = append(*h.asked, line+" "+measure)

	return h.runs, nil
}

func TestTestCard(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		test abi.TestManifest
		want TestCard
	}{
		{
			name: "facets in declared order, score and steps",
			test: abi.TestManifest{
				Inputs: []abi.InputM{
					{Key: "storage", Facet: abi.FacetSystem},
					{Key: "tuning"},
					{Key: "scale", Facet: abi.FacetScale},
					{Key: "engine", Facet: abi.FacetSystem},
					{Key: "streams", Facet: abi.FacetWorkload},
				},
				Steps:    []abi.StepM{{Key: "load"}, {Key: "power"}},
				Measures: []abi.MeasureM{{Key: "qph", Unit: "QphDS", Better: "higher"}},
				Score:    "qph",
			},
			want: TestCard{
				Facets: []CardFacet{
					{Input: "storage", Facet: abi.FacetSystem},
					{Input: "scale", Facet: abi.FacetScale},
					{Input: "engine", Facet: abi.FacetSystem},
					{Input: "streams", Facet: abi.FacetWorkload},
				},
				Score: &CardScore{Measure: "qph", Unit: "QphDS", Better: "higher"},
				Steps: []string{"load", "power"},
			},
		},
		{
			name: "no facets, no score, no steps",
			test: abi.TestManifest{Inputs: []abi.InputM{{Key: "tuning"}}},
			want: TestCard{Facets: []CardFacet{}, Steps: []string{}},
		},
		{
			name: "a score that is no measure of the test is none",
			test: abi.TestManifest{Score: "gone"},
			want: TestCard{Facets: []CardFacet{}, Steps: []string{}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := testCard(&tc.test, map[string]string{}, declarationsIn(&tc.test))
			got.Texts = nil
			require.Equal(t, tc.want, got)
		})
	}
}

// The card carries only the words the list shows, a test's own form of a
// word included.
func TestTestCardKeepsTheWordsTheListShows(t *testing.T) {
	t.Parallel()

	test := abi.TestManifest{
		Key:      "smoke",
		Inputs:   []abi.InputM{{Key: "engine", Facet: abi.FacetSystem}, {Key: "tuning"}},
		Measures: []abi.MeasureM{{Key: "rate"}, {Key: "latency"}},
		Score:    "rate",
	}
	texts := map[string]string{
		"tests.smoke": "Smoke", "tests.other": "Other",
		"inputs.engine": "Engine", "inputs.engine.pg": "PostgreSQL", "smoke/inputs.engine": "Database",
		"inputs.tuning": "Tuning", "inputs.engines": "Engines",
		"steps.load": "Load", "failures.broken": "Broken",
		"measures.rate": "Rate", "measures.latency": "Latency", "hints.engine": "Pick one",
	}

	got := testCard(&test, texts, declarationsIn(&test)).Texts
	require.Equal(t, map[string]string{
		"tests.smoke": "Smoke", "inputs.engine": "Engine", "inputs.engine.pg": "PostgreSQL",
		"smoke/inputs.engine": "Database", "steps.load": "Load", "failures.broken": "Broken",
		"measures.rate": "Rate",
	}, got)
}

// A release published before its package declared facets and a score takes
// them from the newest release of its line, for what the pinned test has.
func TestRenderCardsReadsTheDeclarationsOfTheNewestRelease(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	release.Tests[0].Inputs = []abi.InputM{{Key: "engine"}, {Key: "tuning"}}

	newest := *release.Tests[0]
	newest.Inputs = []abi.InputM{
		{Key: "engine", Facet: abi.FacetSystem}, {Key: "tuning"}, {Key: "added", Facet: abi.FacetScale},
	}
	newest.Score = "rate"
	latest := packages.Release{Tests: []*abi.TestManifest{&newest}}

	var asked []string

	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release, latest: &latest}, NoBlobs{}, NoSources{},
		fixtureHistory{asked: &asked}, time.Now)
	require.NoError(t, err)

	cards, err := s.RenderCards(t.Context(), auth.Actor{}, r.TenantID, []uuid.UUID{r.ID}, "en")
	require.NoError(t, err)

	card := cards.Tests[fixtureTest]
	require.Equal(t, []CardFacet{{Input: "engine", Facet: abi.FacetSystem}}, card.Facets)
	require.Equal(t, &CardScore{Measure: "rate", Unit: "ops", Better: "higher"}, card.Score)
	require.Equal(t, []string{"acme/check@v1/smoke rate"}, asked)
}

// The newest release of a line is read once a minute, not on every page.
func TestRenderCardsKeepsTheNewestDeclarationsForAMinute(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	newest := *release.Tests[0]
	newest.Score = "rate"
	latest := packages.Release{Tests: []*abi.TestManifest{&newest}}

	now := time.Unix(1_800_000_000, 0)
	asked := 0

	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release, latest: &latest, asked: &asked}, NoBlobs{},
		NoSources{}, NoHistory{}, func() time.Time { return now })
	require.NoError(t, err)

	read := func() {
		cards, err := s.RenderCards(t.Context(), auth.Actor{}, r.TenantID, []uuid.UUID{r.ID}, "en")
		require.NoError(t, err)
		require.NotNil(t, cards.Tests[fixtureTest].Score)
	}

	read()
	read()
	require.Equal(t, 1, asked)

	now = now.Add(newestFor)
	read()
	require.Equal(t, 2, asked)
}

// A line without a readable newest release leaves the card as its release
// declares it.
func TestRenderCardsWithoutANewestReleaseKeepsThePinnedDeclarations(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	cards, err := s.RenderCards(t.Context(), auth.Actor{}, r.TenantID, []uuid.UUID{r.ID}, "en")
	require.NoError(t, err)
	require.False(t, cards.Runs[r.ID].Unavailable)
	require.Empty(t, cards.Tests[fixtureTest].Facets)
	require.Nil(t, cards.Tests[fixtureTest].Score)
}

func TestTestLineDropsTheExactVersion(t *testing.T) {
	t.Parallel()

	address, err := (&spec.PackRun{Test: fixtureTest}).Address()
	require.NoError(t, err)
	require.Equal(t, "acme/check@v1/smoke", testLine(address))
}

func TestSameValuesComparesOnlyTheNamedInputs(t *testing.T) {
	t.Parallel()

	mine := map[string]any{"engine": "pg", "scale": int64(10), "streams": int64(1)}

	cases := []struct {
		name   string
		theirs map[string]any
		same   bool
	}{
		{"same system and scale, other load", map[string]any{"engine": "pg", "scale": int64(10), "streams": int64(4)}, true},
		{"other scale", map[string]any{"engine": "pg", "scale": int64(100), "streams": int64(1)}, false},
		{"other system", map[string]any{"engine": "mysql", "scale": int64(10)}, false},
		{"a missing value", map[string]any{"engine": "pg"}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.same, sameValues(mine, tc.theirs, []string{"engine", "scale"}))
		})
	}
}

func TestRenderCards(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	release.Tests[0].Score = "rate"
	release.Tests[0].Steps = []abi.StepM{{Key: "load"}}

	// The newest earlier run without the measure's value is passed over by
	// the store already; the first candidate the store answers wins.
	earlier := run.Run{ID: uuid.New(), TenantID: r.TenantID, RunSpec: r.RunSpec, Status: run.StatusCompleted}
	earlier.Summary.PackageMeasures = map[string]run.PackMeasureResult{"rate": {Value: 3}}

	var asked []string

	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{},
		fixtureHistory{runs: []run.Run{earlier}, asked: &asked}, time.Now)
	require.NoError(t, err)

	missing := uuid.New()
	cards, err := s.RenderCards(t.Context(), auth.Actor{}, r.TenantID, []uuid.UUID{r.ID, missing}, "en")
	require.NoError(t, err)

	require.Equal(t, []string{"acme/check@v1/smoke rate"}, asked)
	require.True(t, cards.Runs[missing].Unavailable)

	mine := cards.Runs[r.ID]
	require.False(t, mine.Unavailable)
	require.Equal(t, fixtureTest, mine.Test)
	require.Equal(t, PreviousRun{RunID: earlier.ID, Value: 3}, mine.Previous)
	// A score without a live series has no trend.
	require.Empty(t, mine.Series)

	card := cards.Tests[fixtureTest]
	require.Equal(t, &CardScore{Measure: "rate", Unit: "ops", Better: "higher"}, card.Score)
	require.Equal(t, []string{"load"}, card.Steps)
}

func TestRenderCardsWithoutAScoreAsksNoHistory(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)

	var asked []string

	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{},
		fixtureHistory{asked: &asked}, time.Now)
	require.NoError(t, err)

	cards, err := s.RenderCards(t.Context(), auth.Actor{}, r.TenantID, []uuid.UUID{r.ID}, "en")
	require.NoError(t, err)
	require.Empty(t, asked)
	require.Nil(t, cards.Tests[fixtureTest].Score)
	require.True(t, cards.Runs[r.ID].Previous.IsZero())
	require.Empty(t, cards.Runs[r.ID].Series)
}

func TestRenderCardsRefusesAnEmptyOrOversizedList(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	_, err = s.RenderCards(t.Context(), auth.Actor{}, r.TenantID, nil, "en")
	require.Error(t, err)

	_, err = s.RenderCards(t.Context(), auth.Actor{}, r.TenantID, make([]uuid.UUID, maxSet+1), "en")
	require.Error(t, err)
}

// A score with a live series brings that series, named as the score.
func TestRenderCardsReadsTheScoresLiveSeries(t *testing.T) {
	t.Parallel()

	r, release := fixture(t)
	release.Tests[0].Score = "rate"
	release.Tests[0].Measures[0].Series = &abi.Source{Kind: abi.SrcMetric, Expr: "sum(rate_total)"}
	r.GrapheneNamespace = "t-acme"

	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, fixtureSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	cards, err := s.RenderCards(t.Context(), auth.Actor{}, r.TenantID, []uuid.UUID{r.ID}, "en")
	require.NoError(t, err)
	require.Equal(t, []Frame{{Name: "rate", Fields: []Field{
		{Name: "time", Type: "time", Values: []any{int64(1), int64(2)}},
		{Name: "rate", Type: "number", Unit: "ops", Labels: map[string]string{"tx": "read"}, Values: []any{3.0, 4.0}},
	}}}, cards.Runs[r.ID].Series)
}

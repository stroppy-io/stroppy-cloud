package packpages

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const (
	pinnedSmoke = "acme/check@1.2.3"
	smokeName   = "acme/check"
)

// fixtureHistory answers the earlier runs it holds and remembers the tests
// it was asked for.
type fixtureHistory struct {
	runs  []ScoredRun
	asked *[][]string
}

func (h fixtureHistory) ScoredBefore(_ context.Context, _ uuid.UUID, tests []string, _ time.Time, _ int) (
	[]ScoredRun, error,
) {
	*h.asked = append(*h.asked, tests)

	return h.runs, nil
}

// countedSources answers one series and counts the reads.
type countedSources struct{ reads *int }

func (c countedSources) Read(context.Context, *SourceRequest) ([]Frame, error) {
	*c.reads++

	return []Frame{{Fields: []Field{
		{Name: "time", Type: "time", Values: []any{1.0, 2.0}}, {Name: "value", Type: "number", Values: []any{3.0, 4.0}},
	}}}, nil
}

// smoke is the fixture's run as the list reads it, with its release.
func smoke(t *testing.T, inputs map[string]string) (run.Run, packages.Release) {
	t.Helper()

	r, release := fixture(t)
	r.Snapshot.Pack = &run.PackSnapshot{Test: pinnedSmoke, VisibleInputs: inputs}

	return r, release
}

func TestFaceCard(t *testing.T) {
	t.Parallel()

	shown := face{
		test: &abi.TestManifest{
			Pack: &abi.Manifest{Name: smokeName}, System: "PostgreSQL", Score: "tps",
			Inputs: []abi.InputM{
				{Key: "version", Facet: abi.FacetSystem},
				{Key: "ha", Facet: abi.FacetOption, Default: "none"},
				{Key: "pooler", Kind: kindSwitch, Facet: abi.FacetOption, Default: false},
				{Key: "sync", Kind: "int", Facet: abi.FacetOption, Default: 1},
				{Key: "replicas", Facet: abi.FacetTopology, Default: 0},
				{Key: "tuning"},
				{Key: "warehouses", Facet: abi.FacetScale},
				{Key: "streams", Facet: abi.FacetWorkload},
				{Key: "length", Kind: abi.TDuration, Facet: abi.FacetWorkload},
			},
			Steps: []abi.StepM{{Key: "load"}, {Key: "measure"}},
			Measures: []abi.MeasureM{
				{Key: "tps", Unit: "reqps", Better: "higher"},
				{Key: "qps", Unit: "reqps", Better: "higher", Series: &abi.Source{Kind: abi.SrcMetric, Expr: "sum(qps)"}},
			},
		},
		words: map[string]string{
			"title": "Smoke on PostgreSQL", "inputs.version": "PostgreSQL version", "inputs.ha": "High availability",
			"inputs.ha.patroni": "Patroni", "inputs.warehouses": "Warehouses", "steps.load": "Load", "measures.tps": "Rate", "needs.tps": "one clean pass", "measures.qps": "Queries",
		},
	}

	cases := []struct {
		name   string
		inputs map[string]string
		system []CardChip
	}{
		{
			"the system's name heads its version; untouched switches and counts are left out",
			map[string]string{"version": "17", "ha": "none", "pooler": "false", "replicas": "2"},
			[]CardChip{{"version", "PostgreSQL", "17"}, {"ha", "High availability", "none"}},
		},
		{
			"an option the launch turned on is a part of the configuration",
			map[string]string{"version": "17", "ha": "patroni", "pooler": "true"},
			[]CardChip{{"version", "PostgreSQL", "17"}, {"ha", "High availability", "Patroni"}, {"pooler", "pooler", "true"}},
		},
		{
			"a number is told at its default too",
			map[string]string{"version": "17", "sync": "1"},
			[]CardChip{{"version", "PostgreSQL", "17"}, {"sync", "sync", "1"}},
		},
		{"a run without the input has no chip", map[string]string{}, []CardChip{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.system, shown.card(tc.inputs, nil, "").System)
		})
	}

	card := shown.card(map[string]string{"warehouses": "100", "streams": "4", "length": "5400s", "tuning": "auto"}, nil, "tps")
	require.Equal(t, "Smoke on PostgreSQL", card.Title)
	require.Equal(t, []CardChip{{"warehouses", "Warehouses", "100"}}, card.Scale)
	require.Equal(t, []CardChip{{"streams", "streams", "4"}, {"length", "length", "1h30m"}}, card.Workload)
	require.Equal(t, []CardStep{{"load", "Load"}, {"measure", "measure"}}, card.Steps)
	require.Equal(t, &CardScore{Measure: "tps", Label: "Rate", Unit: "reqps", Better: "higher", Needs: "one clean pass"}, card.Score)
	require.Equal(t, &CardScore{Measure: "qps", Label: "Queries", Unit: "reqps", Better: "higher"}, card.Live,
		"the score has no series: the first measure that has one stands for it")
	require.Equal(t, []string{"version", "ha", "pooler", "sync", "replicas", "warehouses"}, shown.compared(),
		"runs of other topologies are not compared")
}

func TestTheScoreIsTheFirstTheRunRecorded(t *testing.T) {
	t.Parallel()

	shown := face{test: &abi.TestManifest{
		Pack: &abi.Manifest{Name: smokeName}, Score: "qphh", OtherScores: []string{"power", "pass"},
		Measures: []abi.MeasureM{{Key: "qphh"}, {Key: "power"}, {Key: "pass"}},
	}}

	recorded := func(keys ...string) *run.Run {
		row := &run.Run{}
		row.Summary.PackageMeasures = map[string]run.PackMeasureResult{}

		for _, key := range keys {
			row.Summary.PackageMeasures[key] = run.PackMeasureResult{Value: 1}
		}

		return row
	}

	require.Equal(t, "qphh", shown.score(recorded("pass", "power", "qphh")))
	require.Equal(t, "power", shown.score(recorded("pass", "power")))
	require.Equal(t, "pass", shown.score(recorded("pass", "loaded")))
	require.Equal(t, "qphh", shown.score(recorded("loaded")), "the main one is told as missing")
}

func TestFaceCardWithoutASystemNameNamesTheInput(t *testing.T) {
	t.Parallel()

	shown := face{test: &abi.TestManifest{Pack: &abi.Manifest{Name: "acme/x"}, Inputs: []abi.InputM{{Key: "storage", Facet: abi.FacetSystem}}}}
	card := shown.card(map[string]string{"storage": "minio"}, nil, "")
	require.Equal(t, []CardChip{{"storage", "storage", "minio"}}, card.System)
	require.Equal(t, "acme/x", card.Title, "a test without a title goes by its name")
	require.Nil(t, card.Score)
	require.Nil(t, card.Live)
}

// The runs of every release of a line are shown by its newest release, read
// once; a run that is no package run has no card.
func TestListCardsShowsALineByItsNewestRelease(t *testing.T) {
	t.Parallel()

	r, release := smoke(t, map[string]string{"engine": "pg"})
	newest := *release.Test
	newest.System, newest.Inputs = "PostgreSQL", []abi.InputM{{Key: "engine", Facet: abi.FacetSystem}}
	latest := packages.Release{Version: "1.9.0", Test: &newest}

	var asked []string

	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release, latest: &latest, asked: &asked}, NoBlobs{},
		NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	other := run.Run{ID: uuid.New(), TenantID: r.TenantID}

	for range 2 {
		cards := s.ListCards(t.Context(), r.TenantID, []run.Run{r, other}, "en")
		require.Len(t, cards, 1)
		require.Equal(t, []CardChip{{"engine", "PostgreSQL", "pg"}}, cards[r.ID].System)
	}

	require.Equal(t, []string{"1.9.0"}, asked)
}

func TestListCardsFallsBackToThePinnedRelease(t *testing.T) {
	t.Parallel()

	gone := packages.Release{Version: "1.9.0"}

	for name, latest := range map[string]*packages.Release{"no stable release": nil, "no test in it": &gone} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r, release := smoke(t, nil)
			s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release, latest: latest}, NoBlobs{}, NoSources{},
				NoHistory{}, time.Now)
			require.NoError(t, err)
			require.Contains(t, s.ListCards(t.Context(), r.TenantID, []run.Run{r}, "en"), r.ID)
		})
	}
}

func TestListCardsFindsThePreviousComparableRun(t *testing.T) {
	t.Parallel()

	r, release := smoke(t, map[string]string{"scale": "10", "streams": "1"})
	r.CreatedAt = time.Unix(1000, 0)
	r.Summary.PackageMeasures = map[string]run.PackMeasureResult{"rate": {Value: 5}}
	release.Test.Score = "rate"
	release.Test.Inputs = []abi.InputM{{Key: "scale", Facet: abi.FacetScale}, {Key: "streams", Facet: abi.FacetWorkload}}

	earlier := func(at int64, test, scale, measure string) ScoredRun {
		return ScoredRun{
			ID: uuid.New(), CreatedAt: time.Unix(at, 0), Test: test, Inputs: map[string]string{"scale": scale, "streams": "4"},
			Measures: map[string]run.PackMeasureResult{measure: {Value: 3}},
		}
	}
	match := earlier(500, smokeName, "10", "rate")

	var asked [][]string

	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, fixtureHistory{
		asked: &asked, runs: []ScoredRun{
			earlier(2000, smokeName, "10", "rate"),   // later than the run
			earlier(900, "acme/other", "10", "rate"), // another test
			earlier(800, smokeName, "100", "rate"),   // another scale
			earlier(700, smokeName, "10", "latency"), // no such score
			match, earlier(400, smokeName, "10", "rate"),
		},
	}, time.Now)
	require.NoError(t, err)

	cards := s.ListCards(t.Context(), r.TenantID, []run.Run{r}, "en")
	require.Equal(t, PreviousRun{RunID: match.ID, Value: 3}, cards[r.ID].Previous)
	require.Equal(t, [][]string{{smokeName}}, asked, "one read for the page")
}

// What the test named at the launch is the system line; a run of another
// version of it is no previous run.
func TestListCardsShowsWhatTheTestNamed(t *testing.T) {
	t.Parallel()

	r, release := smoke(t, map[string]string{"engine": "pg", "copies": "group", "audit": "false"})
	r.CreatedAt = time.Unix(1000, 0)
	r.Summary.PackageMeasures = map[string]run.PackMeasureResult{"rate": {Value: 5}}
	r.Snapshot.Pack.Topology = &bind.Plan{System: []decl.SystemPart{{Name: "Trino", Version: "484"}, {Name: "Ranger", Version: "2.9.0"}}}
	release.Test.Score = "rate"
	release.Test.Inputs = []abi.InputM{
		{Key: "engine", Facet: abi.FacetSystem},
		{Key: "copies", Facet: abi.FacetOption, Default: "none"},
		{Key: "audit", Kind: kindSwitch, Facet: abi.FacetOption, Default: false},
	}

	earlier := func(at int64, version string) ScoredRun {
		return ScoredRun{
			ID: uuid.New(), CreatedAt: time.Unix(at, 0), Test: smokeName,
			Inputs:   map[string]string{"engine": "pg", "copies": "group", "audit": "false"},
			System:   []decl.SystemPart{{Name: "Trino", Version: version}, {Name: "Ranger", Version: "2.9.0"}},
			Measures: map[string]run.PackMeasureResult{"rate": {Value: 3}},
		}
	}
	match := earlier(500, "484")

	var asked [][]string

	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{},
		fixtureHistory{asked: &asked, runs: []ScoredRun{earlier(900, "480"), match}}, time.Now)
	require.NoError(t, err)

	card := s.ListCards(t.Context(), r.TenantID, []run.Run{r}, "en")[r.ID]
	require.Equal(t, []CardChip{
		{Label: "Trino", Value: "484"}, {Label: "Ranger", Value: "2.9.0"}, {Input: "copies", Label: "copies", Value: "group"},
	}, card.System, "the parts, then the options, without an untouched switch")
	require.Equal(t, match.ID, card.Previous.RunID)
}

func TestListCardsWithoutAScoreAsksNoHistory(t *testing.T) {
	t.Parallel()

	r, release := smoke(t, nil)

	var asked [][]string

	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, fixtureHistory{asked: &asked}, time.Now)
	require.NoError(t, err)

	card := s.ListCards(t.Context(), r.TenantID, []run.Run{r}, "en")[r.ID]
	require.Empty(t, asked)
	require.True(t, card.Previous.IsZero())
	require.Nil(t, card.Trend)
}

// The trend of a run that is over is read once; a run whose series may
// still grow is read every time.
func TestListCardsReadsAFinishedTrendOnce(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		sinceEnd time.Duration
		reads    int
	}{
		"settled":       {trendSettled, 1},
		"just finished": {time.Second, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r, release := smoke(t, nil)
			r.GrapheneNamespace = "t-acme"
			release.Test.Score = "rate"
			release.Test.Measures[0].Series = &abi.Source{Kind: abi.SrcMetric, Expr: "sum(rate_total)"}

			finished := r.StartedAt.Add(time.Minute)
			r.FinishedAt = &finished
			reads := 0

			s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, countedSources{&reads}, NoHistory{},
				func() time.Time { return finished.Add(tc.sinceEnd) })
			require.NoError(t, err)

			for range 2 {
				card := s.ListCards(t.Context(), r.TenantID, []run.Run{r}, "en")[r.ID]
				require.Equal(t, &Trend{Times: []int64{1, 2}, Values: []float64{3, 4}}, card.Trend)
			}

			require.Equal(t, tc.reads, reads)
		})
	}
}

func TestTrendIn(t *testing.T) {
	t.Parallel()

	line := func(times, values []any) Frame {
		return Frame{Fields: []Field{{Type: "time", Values: times}, {Type: "number", Values: values}}}
	}

	require.Nil(t, trendIn(nil))
	require.Nil(t, trendIn([]Frame{line([]any{1.0}, []any{5.0})}), "one point is no line")
	require.Equal(t, &Trend{Times: []int64{1, 2}, Values: []float64{11, 2}},
		trendIn([]Frame{line([]any{2.0, 1.0}, []any{2.0, 1.0}), line([]any{1.0, 2.0}, []any{10.0, nil})}),
		"the lines of a split series add up")

	times, values := make([]any, 0, 1000), make([]any, 0, 1000)
	for i := range 1000 {
		times, values = append(times, float64(i)), append(values, 7.0)
	}

	thinned := trendIn([]Frame{line(times, values)})
	require.Len(t, thinned.Times, trendPoints)
	require.Equal(t, int64(999), thinned.Times[trendPoints-1], "the last moment stays")
}

func TestListCardsNamesTheFailure(t *testing.T) {
	t.Parallel()

	r, release := smoke(t, nil)
	raw, err := json.Marshal(spec.PackResult{Failure: &spec.Failure{Type: "test", Key: "broken", Step: "load"}})
	require.NoError(t, err)

	r.Status, r.Result = run.StatusFailed, raw
	s, err := New(fixtureRuns{r}, fixtureRegistry{Release: release}, NoBlobs{}, NoSources{}, NoHistory{}, time.Now)
	require.NoError(t, err)

	failure := s.ListCards(t.Context(), r.TenantID, []run.Run{r}, "en")[r.ID].Failure
	require.NotNil(t, failure)
	require.Equal(t, "broken", failure.Key)
	require.Equal(t, "load", failure.Step)
}

func TestBriefParams(t *testing.T) {
	t.Parallel()

	require.Equal(t, map[string]string{
		"machine": "engine-1", "error": "no such file", "long": strings.Repeat("я", briefRunes) + "…",
	}, briefParams(map[string]string{
		"machine": "engine-1", "error": "no such file\nat /ws/out", "long": strings.Repeat("я", briefRunes+1),
		"tail": strings.Repeat("log line\n", 500),
	}))
}

func BenchmarkTrendIn(b *testing.B) {
	times, values := make([]any, 0, 10_000), make([]any, 0, 10_000)
	for i := range 10_000 {
		times, values = append(times, float64(i)), append(values, float64(i%100))
	}

	frames := []Frame{{Fields: []Field{{Type: "time", Values: times}, {Type: "number", Values: values}}}}

	for b.Loop() {
		trendIn(frames)
	}
}

func TestDurationText(t *testing.T) {
	t.Parallel()

	for given, want := range map[string]string{
		"600s": "10m", "10m0s": "10m", "1h0m0s": "1h", "5400s": "1h30m", "90s": "1m30s", "1h0m5s": "1h0m5s", "0s": "0s", "soon": "soon",
	} {
		require.Equal(t, want, durationText(given), given)
	}
}

package packpages

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The run list shows every package run the same way, whatever the package:
// the test, the system under test and the load, and the test's score with
// its trend. The package says which of its inputs is which (`facet`), what
// the system is called (`system`) and which measure is the score (`score`);
// the platform draws the rest. The list answers with the cards complete:
// the page asks for nothing after it.

const (
	// scoredRuns bounds the earlier runs a page's scores are compared with.
	scoredRuns = 1000
	// cardReads is how many runs of a page read their series or their test
	// at once.
	cardReads = 16
	// trendTimeout bounds the reading of one page's trends: a slow metrics
	// store costs the list its lines, never the list.
	trendTimeout = 2 * time.Second
	// trendPoints is how many points a trend is drawn with.
	trendPoints = 100
	// linePoints is the fewest points that make a line.
	linePoints = 2
	// trendSettled is how long after its end a run's series may still grow.
	trendSettled = 2 * time.Minute
	// paramOutput is the failure parameter with a container's last output.
	paramOutput = "tail"
	// kindSwitch is an option that is on or off: the list tells only a
	// switched one. A number or a choice is part of the configuration at its
	// default too.
	kindSwitch = "bool"
	// briefRunes is how much of a failure's parameter the list tells.
	briefRunes = 120
	// maxCached bounds each of the card caches.
	maxCached = 4096
)

// ScoredRun is an earlier completed run as the comparison reads it.
type ScoredRun struct {
	ID        uuid.UUID
	CreatedAt time.Time
	// Test is the test it ran, owner/name.
	Test     string
	Inputs   map[string]string
	System   []decl.SystemPart
	Measures map[string]run.PackMeasureResult
}

// History reads the earlier runs the scores of a page are compared with.
type History interface {
	// ScoredBefore is the tenant's completed runs of the tests (owner/name)
	// that recorded measures, created before a moment, newest first.
	ScoredBefore(ctx context.Context, tenantID uuid.UUID, tests []string, before time.Time, limit int) (
		[]ScoredRun, error)
}

// NoHistory is for installations without run history: no score has a
// previous run.
type NoHistory struct{}

// ScoredBefore finds no earlier run.
func (NoHistory) ScoredBefore(context.Context, uuid.UUID, []string, time.Time, int) ([]ScoredRun, error) {
	return nil, nil
}

// Card is what the run list shows of a package run.
type Card struct {
	// Title is the test's title.
	Title    string     `json:"title"`
	System   []CardChip `json:"system"`
	Scale    []CardChip `json:"scale"`
	Workload []CardChip `json:"workload"`
	// Steps are the test's steps in the order the run takes them.
	Steps []CardStep `json:"steps"`
	Score *CardScore `json:"score,omitempty"`
	// Live is the measure the trend and the current result show while the
	// run goes: the score when it is measured over time, otherwise the first
	// measure of the test that is.
	Live     *CardScore  `json:"live,omitempty"`
	Trend    *Trend      `json:"trend,omitempty"`
	Previous PreviousRun `json:"previous,omitzero"`
	Failure  *Failure    `json:"failure,omitempty"`
	// FailureText is the package's text of its own failure, with its
	// placeholders.
	FailureText string `json:"failure_text,omitempty"`
}

// CardChip is an input of the run in the package's words.
type CardChip struct {
	Input string `json:"input"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// CardStep is a step and its word.
type CardStep struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// CardScore is a measure a card shows: the test's score, or what stands for
// it while the run goes.
type CardScore struct {
	Measure string `json:"measure"`
	Label   string `json:"label"`
	Unit    string `json:"unit"`
	Better  string `json:"better"`
	// Needs is what a run must do to get the score, in the package's words:
	// a finished run without it is told why. Empty when every run gets it.
	Needs string `json:"needs,omitempty"`
}

// Trend is the live measure's series over the run: the total of its lines at each
// moment, thinned to what a small chart shows.
type Trend struct {
	Times  []int64   `json:"times"`
	Values []float64 `json:"values"`
}

// PreviousRun is the earlier run a score is compared with and its score.
type PreviousRun struct {
	RunID uuid.UUID `json:"run_id"`
	Value float64   `json:"value"`
}

// IsZero is true when the run has no earlier run to compare with.
func (p PreviousRun) IsZero() bool { return p.RunID == uuid.Nil }

// cardCaches keep what never changes: a published release's words and
// declarations, and the trend of a run that is over.
type cardCaches struct {
	faces  *boundedCache[face]
	trends *boundedCache[*Trend]
}

func newCardCaches() *cardCaches {
	return &cardCaches{faces: newBoundedCache[face](), trends: newBoundedCache[*Trend]()}
}

// boundedCache is a map that starts over when it is full.
type boundedCache[T any] struct {
	mu    sync.Mutex
	items map[string]T
}

func newBoundedCache[T any]() *boundedCache[T] { return &boundedCache[T]{items: map[string]T{}} }

// read copies the kept item into the given place, if there is one.
func (c *boundedCache[T]) read(key string, into *T) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	item, ok := c.items[key]
	if ok {
		*into = item
	}

	return ok
}

func (c *boundedCache[T]) put(key string, item T) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.items) >= maxCached {
		clear(c.items)
	}

	c.items[key] = item
}

// face is how the list shows the runs of a test: its declarations and its
// words in one language.
type face struct {
	test  *abi.TestManifest
	words map[string]string
}

// ListCards are the cards of a page of a tenant's runs, which the caller has
// authorized, by run id. A run without a card — not a package run, or one
// whose test cannot be read — is missing, never an error of the list.
func (s *Service) ListCards(ctx context.Context, tenantID uuid.UUID, rows []run.Run, locale string) map[uuid.UUID]Card {
	faces := s.facesOf(ctx, tenantID, rows, locale)
	previous := s.previousOf(ctx, tenantID, rows, faces)
	trends := s.trendsOf(ctx, rows, faces)
	cards := make(map[uuid.UUID]Card, len(rows))

	for i := range rows {
		row := &rows[i]

		shown, ok := faces[pinnedTest(row)]
		if !ok {
			continue
		}

		card := shown.card(row.Snapshot.Pack.VisibleInputs, systemParts(row), shown.score(row))
		card.Previous, card.Trend = previous[row.ID], trends[row.ID]
		card.Failure, card.FailureText = shown.failure(row)
		cards[row.ID] = card
	}

	return cards
}

// systemParts is what the run had under test, as its test named it at the
// launch.
func systemParts(row *run.Run) []decl.SystemPart {
	if row.Snapshot.Pack.Topology == nil {
		return nil
	}

	return row.Snapshot.Pack.Topology.System
}

// partChips are the parts under test as chips: they are no inputs, the test
// names them itself.
func partChips(parts []decl.SystemPart) []CardChip {
	chips := make([]CardChip, 0, len(parts))
	for _, part := range parts {
		chips = append(chips, CardChip{Label: part.Name, Value: part.Version})
	}

	return chips
}

// pinnedTest is the address of the run's test (owner/name@X.Y.Z); empty
// for a run that runs no package test.
func pinnedTest(row *run.Run) string {
	if row.Snapshot.Pack == nil || standOp(row) {
		return ""
	}

	return row.Snapshot.Pack.Test
}

// facesOf are the faces of the tests of a page, by pinned address.
func (s *Service) facesOf(ctx context.Context, tenantID uuid.UUID, rows []run.Run, locale string) map[string]face {
	addresses := map[string]bool{}

	for i := range rows {
		if address := pinnedTest(&rows[i]); address != "" {
			addresses[address] = true
		}
	}

	var (
		guard sync.Mutex
		group errgroup.Group
	)

	faces := make(map[string]face, len(addresses))

	group.SetLimit(cardReads)

	for address := range addresses {
		group.Go(func() error {
			if shown, ok := s.faceOf(ctx, tenantID, address, locale); ok {
				guard.Lock()
				defer guard.Unlock()

				faces[address] = shown
			}

			return nil
		})
	}

	_ = group.Wait() // no reader fails: a test that cannot be read has no face

	return faces
}

// faceOf is the face of a pinned test: the newest stable release of its
// line shows every run of the line, so the runs of all its releases read the
// same; the pinned release shows a test whose newest one is not readable.
func (s *Service) faceOf(ctx context.Context, tenantID uuid.UUID, address, locale string) (face, bool) {
	pinned, ver, err := version.ParseRelease(address)
	if err != nil {
		return face{}, false
	}

	newest, err := s.registry.LatestVersion(ctx, &tenantID, pinned)
	if err == nil {
		if shown, ok := s.releaseFace(ctx, tenantID, pinned, newest, locale); ok {
			return shown, true
		}
	}

	return s.releaseFace(ctx, tenantID, pinned, ver.String(), locale)
}

// releaseFace reads the test of one release. A release never changes, so
// its face is read once.
func (s *Service) releaseFace(ctx context.Context, tenantID uuid.UUID, test version.Module, ver, locale string) (
	face, bool,
) {
	key := strings.Join([]string{tenantID.String(), test.Path(), ver, locale}, " ")

	var shown face
	if s.cards.faces.read(key, &shown) {
		return shown, true
	}

	release, err := s.registry.ReleaseOf(ctx, &tenantID, test.Owner, test.Name, ver)
	if err != nil || release.Test == nil {
		return face{}, false
	}

	texts, err := s.texts(ctx, &release, locale)
	if err != nil {
		return face{}, false
	}

	shown = face{test: release.Test, words: texts}
	s.cards.faces.put(key, shown)

	return shown, true
}

// durationText is a duration as people write it: without the zero units Go
// prints after the last one that counts. Anything else stays as given.
func durationText(value string) string {
	length, err := time.ParseDuration(value)
	if err != nil {
		return value
	}

	text := length.String()
	if short, cut := strings.CutSuffix(text, "m0s"); cut {
		text = short + "m"
	}

	if short, cut := strings.CutSuffix(text, "h0m"); cut {
		text = short + "h"
	}

	return text
}

func (f face) word(key, fallback string) string { return cmp.Or(f.words[key], fallback) }

// score is the measure that is the run's score: the first of the test's that
// the run recorded, the main one while it recorded none.
func (f face) score(row *run.Run) string {
	for _, key := range append([]string{f.test.Score}, f.test.OtherScores...) {
		if _, has := row.Summary.PackageMeasures[key]; has {
			return key
		}
	}

	return f.test.Score
}

// card is the run's card out of its test's declarations, its inputs and the
// measure that is its score.
func (f face) card(inputs map[string]string, parts []decl.SystemPart, score string) Card {
	card := Card{
		Title: f.word(check.TextTitle, f.test.Pack.Name), System: partChips(parts), Scale: []CardChip{},
		Workload: []CardChip{}, Steps: make([]CardStep, 0, len(f.test.Steps)),
		Score: f.measure(score), Live: f.measure(f.live()),
	}

	for _, input := range f.test.Inputs {
		value, given := inputs[input.Key]
		if !given || value == "" {
			continue
		}

		if input.Kind == abi.TDuration {
			value = durationText(value)
		}

		chip := CardChip{
			Input: input.Key, Label: f.word("inputs."+input.Key, input.Key),
			Value: f.word("inputs."+input.Key+"."+value, value),
		}

		switch input.Facet {
		case abi.FacetSystem:
			if len(parts) > 0 {
				continue // the test named the parts itself
			}

			// The system under test heads its line: its name over the value of
			// the first input that is a part of it, its version most often.
			if len(card.System) == 0 && f.test.System != "" {
				chip.Label = f.test.System
			}

			card.System = append(card.System, chip)
		case abi.FacetOption:
			if usual, _ := packrun.ScalarText(input.Default); input.Kind != kindSwitch || usual != value {
				card.System = append(card.System, chip)
			}
		case abi.FacetScale:
			card.Scale = append(card.Scale, chip)
		case abi.FacetWorkload:
			card.Workload = append(card.Workload, chip)
		}
	}

	for _, step := range f.test.Steps {
		card.Steps = append(card.Steps, CardStep{Key: step.Key, Label: f.word("steps."+step.Key, step.Key)})
	}

	return card
}

// live is the measure a run shows while it goes: the score when it has a
// series, otherwise the first measure of the test that has one; empty when
// nothing is measured over time.
func (f face) live() string {
	if measuresOf(f.test)[f.test.Score].Series != nil {
		return f.test.Score
	}

	for _, measure := range f.test.Measures {
		if measure.Series != nil {
			return measure.Key
		}
	}

	return ""
}

// measure is a measure as the card shows it; nil when the test has none of
// the key.
func (f face) measure(key string) *CardScore {
	measure, ok := measuresOf(f.test)[key]
	if !ok {
		return nil
	}

	return &CardScore{
		Measure: measure.Key, Label: f.word("measures."+measure.Key, measure.Key),
		Unit: measure.Unit, Better: measure.Better, Needs: f.words["needs."+measure.Key],
	}
}

// failure is why the run failed, as its timeline says it, and the package's
// text of a failure of its own.
func (f face) failure(row *run.Run) (*Failure, string) {
	if row.Status != run.StatusFailed || !hasResult(row.Result) || len(row.Result) > maxRunJSON {
		return nil, ""
	}

	var output spec.PackResult
	if err := json.Unmarshal(row.Result, &output); err != nil {
		return nil, ""
	}

	failure := timelineOf(&output, f.test, nil).Failure
	if failure == nil {
		return nil, ""
	}

	failure.Params = briefParams(failure.Params)

	return failure, f.words["failures."+failure.Key]
}

// briefParams are a failure's parameters as one line of the list tells them:
// what a machine printed stays on the run's page, and a value is its first
// line, cut.
func briefParams(params map[string]string) map[string]string {
	brief := make(map[string]string, len(params))

	for name, value := range params {
		if name == paramOutput {
			continue
		}

		first, _, _ := strings.Cut(strings.TrimSpace(value), "\n")
		if runes := []rune(first); len(runes) > briefRunes {
			first = string(runes[:briefRunes]) + "…"
		}

		brief[name] = first
	}

	return brief
}

// compared are the inputs two runs must share to compare their scores: the
// system under test, its options and its topology, and the scale.
func (f face) compared() []string {
	var keys []string

	for _, input := range f.test.Inputs {
		switch input.Facet {
		case abi.FacetSystem, abi.FacetOption, abi.FacetTopology, abi.FacetScale:
			keys = append(keys, input.Key)
		}
	}

	return keys
}

// previousOf finds, for each scored run of a page, the newest earlier run of
// the same test on the same system and scale. The page's candidates are
// read at once.
func (s *Service) previousOf(ctx context.Context, tenantID uuid.UUID, rows []run.Run, faces map[string]face,
) map[uuid.UUID]PreviousRun {
	type scored struct {
		row  *run.Run
		face face
	}

	var (
		wanted []scored
		tests  []string
		before time.Time
	)

	for i := range rows {
		row := &rows[i]

		shown, ok := faces[pinnedTest(row)]
		if !ok {
			continue
		}

		if _, has := row.Summary.PackageMeasures[shown.score(row)]; !has {
			continue
		}

		wanted = append(wanted, scored{row: row, face: shown})
		if !slices.Contains(tests, row.TestName()) {
			tests = append(tests, row.TestName())
		}

		if row.CreatedAt.After(before) {
			before = row.CreatedAt
		}
	}

	if len(wanted) == 0 {
		return nil
	}

	candidates, err := s.history.ScoredBefore(ctx, tenantID, tests, before, scoredRuns)
	if err != nil {
		return nil // a score without a comparison, not a list without scores
	}

	out := make(map[uuid.UUID]PreviousRun, len(wanted))

	for _, one := range wanted {
		if found, ok := newestComparable(candidates, one.row, one.face); ok {
			out[one.row.ID] = found
		}
	}

	return out
}

// newestComparable is the newest candidate a run's score is compared with:
// earlier, of the same test, with a score, and with the same under test at
// the same scale.
func newestComparable(candidates []ScoredRun, row *run.Run, shown face) (PreviousRun, bool) {
	keys, score := shown.compared(), shown.score(row)

	index := slices.IndexFunc(candidates, func(earlier ScoredRun) bool {
		_, has := earlier.Measures[score]

		return has && earlier.Test == row.TestName() && earlier.CreatedAt.Before(row.CreatedAt) &&
			sameValues(row.Snapshot.Pack.VisibleInputs, earlier.Inputs, keys) &&
			slices.Equal(systemParts(row), earlier.System)
	})
	if index < 0 {
		return PreviousRun{}, false
	}

	return PreviousRun{RunID: candidates[index].ID, Value: candidates[index].Measures[score].Value}, true
}

func sameValues(a, b map[string]string, keys []string) bool {
	return !slices.ContainsFunc(keys, func(key string) bool { return a[key] != b[key] })
}

// trendsOf reads the trends of a page's runs side by side.
func (s *Service) trendsOf(ctx context.Context, rows []run.Run, faces map[string]face) map[uuid.UUID]*Trend {
	ctx, cancel := context.WithTimeout(ctx, trendTimeout)
	defer cancel()

	var (
		guard sync.Mutex
		group errgroup.Group
	)

	out := make(map[uuid.UUID]*Trend, len(rows))

	group.SetLimit(cardReads)

	for i := range rows {
		row := &rows[i]

		shown, ok := faces[pinnedTest(row)]
		if !ok {
			continue
		}

		// A test with nothing measured over time has no trend: one recorded
		// value draws no line.
		series := measuresOf(shown.test)[shown.live()].Series
		if series == nil {
			continue
		}

		group.Go(func() error {
			if trend := s.trendOf(ctx, row, series); trend != nil {
				guard.Lock()
				defer guard.Unlock()

				out[row.ID] = trend
			}

			return nil
		})
	}

	_ = group.Wait() // no reader fails: a series that cannot be read draws no line

	return out
}

// trendOf reads the series of one run; the trend of a run that is over is
// read once.
func (s *Service) trendOf(ctx context.Context, row *run.Run, series *abi.Source) *Trend {
	key := row.ID.String() + " " + series.Expr

	var trend *Trend
	if s.cards.trends.read(key, &trend) {
		return trend
	}

	snap := snapshot{run: *row}
	window := snap.window(RenderRequest{}, s.clock())
	scope := observe.ScopeOf(*row)

	if window == nil || scope.Namespace == "" || scope.Run == "" {
		return nil
	}

	frames, err := s.sources.Read(ctx, &SourceRequest{Source: *series, Scope: scope, Range: *window})
	if err != nil {
		return nil
	}

	trend = trendIn(frames)
	if row.FinishedAt != nil && s.clock().Sub(*row.FinishedAt) >= trendSettled {
		s.cards.trends.put(key, trend)
	}

	return trend
}

// trendIn adds up the lines of a series at each moment — a series split by a
// label is drawn as its total — and thins it by averaging neighbors; none
// when there is no line to draw.
func trendIn(frames []Frame) *Trend {
	byTime := map[int64]float64{}

	for _, frame := range frames {
		times, values := columnOf(frame, "time"), columnOf(frame, "number")
		for i := range min(len(times), len(values)) {
			if !math.IsNaN(values[i]) && !math.IsInf(values[i], 0) {
				byTime[int64(times[i])] += values[i]
			}
		}
	}

	if len(byTime) < linePoints {
		return nil
	}

	times := make([]int64, 0, len(byTime))
	for at := range byTime {
		times = append(times, at)
	}

	slices.Sort(times)

	trend := &Trend{}

	for group := range slices.Chunk(times, (len(times)+trendPoints-1)/trendPoints) {
		sum := 0.0
		for _, at := range group {
			sum += byTime[at]
		}

		trend.Times = append(trend.Times, group[len(group)-1])
		trend.Values = append(trend.Values, sum/float64(len(group)))
	}

	return trend
}

// columnOf is the frame's first column of a type as numbers.
func columnOf(frame Frame, kind string) []float64 {
	index := slices.IndexFunc(frame.Fields, func(field Field) bool { return field.Type == kind })
	if index < 0 {
		return nil
	}

	out := make([]float64, 0, len(frame.Fields[index].Values))

	for _, value := range frame.Fields[index].Values {
		switch number := value.(type) {
		case float64:
			out = append(out, number)
		case int64:
			out = append(out, float64(number))
		default:
			out = append(out, math.NaN())
		}
	}

	return out
}

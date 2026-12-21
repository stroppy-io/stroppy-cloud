package packpages

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The run list shows every package run the same way, whatever the package:
// what the test is, the system under test and the load, and the test's
// score with the series it stands on. The package says which of its inputs
// is which (`facet`) and which measure is the score (`score`); the platform
// draws the rest.

// previousCandidates bounds how many earlier runs of a test are read to find
// the previous run of the same system and scale.
const previousCandidates = 50

// History reads the earlier runs a run's score is compared with.
type History interface {
	// ScoredBefore is the tenant's completed runs of a test line, created
	// before a moment, that recorded the measure, newest first.
	ScoredBefore(ctx context.Context, tenantID uuid.UUID, line, measure string, before time.Time, limit int) (
		[]run.Run, error)
}

// NoHistory is for installations without run history: no score has a
// previous run.
type NoHistory struct{}

// ScoredBefore finds no earlier run.
func (NoHistory) ScoredBefore(context.Context, uuid.UUID, string, string, time.Time, int) ([]run.Run, error) {
	return nil, nil
}

// TestCard is what the run list shows of a pinned test: its words, its
// inputs by facet in the order the test declares them, its score and its
// steps in order.
type TestCard struct {
	Texts  map[string]string `json:"texts"`
	Facets []CardFacet       `json:"facets"`
	Score  *CardScore        `json:"score,omitempty"`
	Steps  []string          `json:"steps"`
}

// CardFacet is an input the list shows and what it is.
type CardFacet struct {
	Input string `json:"input"`
	Facet string `json:"facet"`
}

// CardScore is the measure that is the test's score.
type CardScore struct {
	Measure string `json:"measure"`
	Unit    string `json:"unit"`
	Better  string `json:"better"`
}

// RunCard is what one run brings to the list: the score's series over the
// run, the previous run of the same test, system and scale that has a
// score, and why the run failed, as its timeline says it. Unavailable
// names a run that is no package run of this caller or whose card could
// not be read.
type RunCard struct {
	Test        string      `json:"test,omitempty"`
	Series      []Frame     `json:"series,omitempty"`
	Previous    PreviousRun `json:"previous,omitzero"`
	Failure     *Failure    `json:"failure,omitempty"`
	Unavailable bool        `json:"unavailable,omitempty"`
}

// PreviousRun is the earlier run a score is compared with and its score.
type PreviousRun struct {
	RunID uuid.UUID `json:"run_id"`
	Value float64   `json:"value"`
}

// IsZero is true when the run has no earlier run to compare with.
func (p PreviousRun) IsZero() bool { return p.RunID == uuid.Nil }

// Cards are the list's cards: the tests by address, the runs by id, every
// requested id among them.
type Cards struct {
	Tests map[string]TestCard   `json:"tests"`
	Runs  map[uuid.UUID]RunCard `json:"runs"`
}

// Facets are what an input can be in the run list, in the order the list
// shows them.
func Facets() []string {
	return []string{abi.FacetSystem, abi.FacetScale, abi.FacetWorkload}
}

// RenderCards reads the list cards of many runs of a tenant. A run that
// cannot be read is unavailable in the set, never an error of the whole list.
func (s *Service) RenderCards(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, ids []uuid.UUID,
	locale string,
) (Cards, error) {
	req := RenderRequest{Locale: locale}
	if err := req.validateSet(abi.SurfaceRow, len(ids), ListSurfaces()); err != nil {
		return Cards{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, setReadTimeout)
	defer cancel()

	cards := Cards{Tests: map[string]TestCard{}, Runs: make(map[uuid.UUID]RunCard, len(ids))}
	texts := map[string]map[string]string{}

	for _, runID := range ids {
		if _, done := cards.Runs[runID]; done {
			continue
		}

		if ctx.Err() != nil {
			// The budget is spent: the rest of the list could not be read in time.
			cards.Runs[runID] = RunCard{Unavailable: true}

			continue
		}

		one, test := s.cardOf(ctx, actor, tenantID, runID, req, texts)
		cards.Runs[runID] = one

		if test != nil {
			if _, known := cards.Tests[one.Test]; !known {
				cards.Tests[one.Test] = *test
			}
		}
	}

	return cards, nil
}

// cardOf reads one run's card and its test's.
func (s *Service) cardOf(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, req RenderRequest,
	texts map[string]map[string]string,
) (RunCard, *TestCard) {
	snap, err := s.load(ctx, actor, tenantID, runID)
	if err != nil {
		return RunCard{Unavailable: true}, nil
	}

	state, err := s.renderer(ctx, &snap, abi.SurfaceRow, req, texts)
	if err != nil {
		return RunCard{Unavailable: true, Test: snap.input.Test}, nil
	}

	test := testCard(snap.test, state.page.Texts)
	one := RunCard{Test: snap.input.Test, Failure: timelineOf(&snap.output, snap.test, nil).Failure}

	if test.Score == nil {
		return one, &test
	}

	// A score without a live series has no trend: one recorded value draws
	// no line.
	if measure := state.measures[test.Score.Measure]; measure.Series != nil {
		one.Series, err = state.measureFrames(ctx, abi.Source{Kind: abi.SrcMeasureSeries, Measure: measure.Key})
		if err != nil && errs.CodeOf(err) != errs.CodeUnavailable {
			return RunCard{Unavailable: true, Test: snap.input.Test}, nil
		}
	}

	if one.Previous, err = s.previous(ctx, &snap, test.Score.Measure); err != nil {
		return RunCard{Unavailable: true, Test: snap.input.Test}, nil
	}

	return one, &test
}

// testCard projects a test's manifest to its card.
func testCard(test *abi.TestManifest, texts map[string]string) TestCard {
	card := TestCard{Texts: texts, Facets: []CardFacet{}, Steps: make([]string, 0, len(test.Steps))}

	for _, input := range test.Inputs {
		if input.Facet != "" {
			card.Facets = append(card.Facets, CardFacet{Input: input.Key, Facet: input.Facet})
		}
	}

	for _, step := range test.Steps {
		card.Steps = append(card.Steps, step.Key)
	}

	if measure, ok := measuresOf(test)[test.Score]; ok && test.Score != "" {
		card.Score = &CardScore{Measure: measure.Key, Unit: measure.Unit, Better: measure.Better}
	}

	return card
}

// testLine is a test address without its exact version (owner/name@vN/key):
// runs of one major line of a package run the same test.
func testLine(address spec.TestAddress) string {
	return address.Module + "/" + address.Key
}

// previous is the newest earlier completed run of the same test line whose
// system and scale inputs match the run's, with its score; none when there
// is no such run. A candidate's inputs are read with the run's own form, so
// a default the line changed counts as the run's.
func (s *Service) previous(ctx context.Context, snap *snapshot, measure string) (PreviousRun, error) {
	keys := comparedInputs(snap.test)

	mine, err := packrun.VisibleInputs(snap.test, snap.input.Inputs)
	if err != nil {
		return PreviousRun{}, err
	}

	address, err := snap.input.Address()
	if err != nil {
		return PreviousRun{}, errs.Wrap(errs.CodeInternal, "invalid pinned test", err)
	}

	candidates, err := s.history.ScoredBefore(ctx, snap.run.TenantID, testLine(address), measure,
		snap.run.CreatedAt, previousCandidates)
	if err != nil {
		return PreviousRun{}, err
	}

	for i := range candidates {
		candidate := &candidates[i]

		theirs, err := decodeRun(candidate)
		if err != nil {
			continue
		}

		values, err := packrun.VisibleInputs(snap.test, theirs.input.Inputs)
		if err != nil || !sameValues(mine, values, keys) {
			continue
		}

		if score, ok := candidate.Summary.PackageMeasures[measure]; ok {
			return PreviousRun{RunID: candidate.ID, Value: score.Value}, nil
		}
	}

	return PreviousRun{}, nil
}

// comparedInputs are the inputs two runs must share to compare their
// scores: the system under test and the scale.
func comparedInputs(test *abi.TestManifest) []string {
	var keys []string

	for _, input := range test.Inputs {
		if input.Facet == abi.FacetSystem || input.Facet == abi.FacetScale {
			keys = append(keys, input.Key)
		}
	}

	return keys
}

func sameValues(a, b map[string]any, keys []string) bool {
	return !slices.ContainsFunc(keys, func(key string) bool {
		left, _ := packrun.ScalarText(a[key])
		right, _ := packrun.ScalarText(b[key])

		return left != right
	})
}

package run_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// values is a metrics store: what it answers a query, how often it was
// asked, and what it was asked with.
type values struct {
	mu     sync.Mutex
	answer map[string]float64
	asks   int
	last   map[string]string
	gate   chan struct{}
}

func (v *values) Value(_ context.Context, _, query string, labels map[string]string) (float64, bool) {
	v.mu.Lock()
	v.asks++
	v.last = labels
	gate := v.gate
	v.mu.Unlock()

	if gate != nil {
		<-gate
	}

	value, found := v.answer[query]

	return value, found
}

func (v *values) asked() int {
	v.mu.Lock()
	defer v.mu.Unlock()

	return v.asks
}

func (v *values) askedWith() map[string]string {
	v.mu.Lock()
	defer v.mu.Unlock()

	return v.last
}

// liveRun is a run with these windows in its state.
func liveRun(status run.Status, windows ...spec.StepWindow) *run.Run {
	return &run.Run{ID: uuid.New(), Status: status, State: run.State{PackSteps: windows}}
}

func openStep(ratio, activities string) spec.StepWindow {
	return spec.StepWindow{Key: "load", StartedAt: time.Unix(10, 0), Ratio: ratio, Activities: activities}
}

const (
	readEvery = 5 * time.Second
	metricsAt = "http://victoria.example"
)

func newProgress(store run.MetricValues, now *time.Time) *run.Progress {
	return run.NewProgress(store, metricsAt, readEvery, func() time.Time { return *now })
}

func ratioOf(live run.StepLive) float64 {
	if live.Ratio == nil {
		return -1
	}

	return *live.Ratio
}

// A live step's progress is read from the metrics store by the expressions
// the step named when it opened, scoped to the run.
func TestProgressReadsTheOpenStep(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)
	store := &values{answer: map[string]float64{"share": 0.4, "acts": 7}}
	progress := newProgress(store, &now)

	r := liveRun(run.StatusRunning, openStep("share", "acts"))
	live := progress.Of(t.Context(), r)

	require.NotNil(t, live.Ratio)
	require.InDelta(t, 0.4, *live.Ratio, 1e-9)
	require.NotNil(t, live.Activities)
	require.InDelta(t, 7, *live.Activities, 1e-9)
	require.Equal(t, 2, store.asked())
	require.Equal(t, map[string]string{spec.LabelRunID: r.ID.String()}, store.askedWith())
}

// Nothing is asked for a run that shows no live progress.
func TestProgressAsksNothingWithoutAStepToRead(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)

	closed := spec.StepWindow{Key: "load", StartedAt: time.Unix(1, 0), FinishedAt: time.Unix(2, 0)}

	for name, r := range map[string]*run.Run{
		"finished run":   liveRun(run.StatusCompleted, openStep("share", "")),
		"failed run":     liveRun(run.StatusFailed, openStep("", "acts")),
		"canceled run":   liveRun(run.StatusCancelled, openStep("share", "acts")),
		"no open step":   liveRun(run.StatusRunning, closed),
		"no step at all": {ID: uuid.New(), Status: run.StatusRunning},
		"step not read":  liveRun(run.StatusRunning, openStep("", "")),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := &values{answer: map[string]float64{"share": 0.4, "acts": 7}}
			require.Equal(t, run.StepLive{}, newProgress(store, &now).Of(t.Context(), r), name)
			require.Zero(t, store.asked(), name)
		})
	}
}

// A step that names one expression asks one.
func TestProgressReadsWhatTheStepNames(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)
	store := &values{answer: map[string]float64{"share": 0.25, "acts": 7}}

	live := newProgress(store, &now).Of(t.Context(), liveRun(run.StatusRunning, openStep("share", "")))

	require.InDelta(t, 0.25, ratioOf(live), 1e-9)
	require.Nil(t, live.Activities)
	require.Equal(t, 1, store.asked())
}

// A value the store does not have, or one that cannot be a share of work,
// is no value.
func TestProgressRefusesWhatCannotBeProgress(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)

	for query, value := range map[string]float64{"above one": 1.2, "below zero": -0.1} {
		t.Run(query, func(t *testing.T) {
			t.Parallel()

			store := &values{answer: map[string]float64{query: value}}

			live := newProgress(store, &now).Of(t.Context(), liveRun(run.StatusRunning, openStep(query, "absent")))

			require.Nil(t, live.Ratio)
			require.Nil(t, live.Activities, "a series the store does not have")
		})
	}
}

// A sample is read once an interval per run: the console polls far more
// often than the store should be asked.
func TestProgressIsReadOnceAnInterval(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)
	store := &values{answer: map[string]float64{"share": 0.1}}
	progress := newProgress(store, &now)
	r := liveRun(run.StatusRunning, openStep("share", ""))

	first := progress.Of(t.Context(), r)
	second := progress.Of(t.Context(), r)
	require.Equal(t, 1, store.asked())
	require.Equal(t, first, second)

	store.answer["share"] = 0.9
	now = now.Add(readEvery - time.Second)
	progress.Of(t.Context(), r)
	require.Equal(t, 1, store.asked(), "inside the interval the sample stands")

	now = now.Add(2 * time.Second)
	require.InDelta(t, 0.9, ratioOf(progress.Of(t.Context(), r)), 1e-9)
	require.Equal(t, 2, store.asked())

	other := liveRun(run.StatusRunning, openStep("share", ""))
	progress.Of(t.Context(), other)
	require.Equal(t, 3, store.asked(), "a sample belongs to one run")
}

// Readers that come together ask the store once.
func TestProgressReadersAskOnce(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)
	store := &values{answer: map[string]float64{"share": 0.6}, gate: make(chan struct{})}
	progress := newProgress(store, &now)
	r := liveRun(run.StatusRunning, openStep("share", ""))

	const readers = 8

	var (
		wg     sync.WaitGroup
		seen   sync.Mutex
		ratios []float64
	)
	for range readers {
		wg.Add(1)

		go func() {
			defer wg.Done()

			live := progress.Of(context.Background(), r)
			seen.Lock()
			ratios = append(ratios, ratioOf(live))
			seen.Unlock()
		}()
	}

	require.Eventually(t, func() bool { return store.asked() > 0 }, time.Second, 5*time.Millisecond)
	close(store.gate)
	wg.Wait()

	require.Equal(t, []float64{0.6, 0.6, 0.6, 0.6, 0.6, 0.6, 0.6, 0.6}, ratios)
	require.Equal(t, 1, store.asked())
}

// A console without a metrics store asks nothing and shows no progress.
func TestProgressWithoutAMetricsStore(t *testing.T) {
	t.Parallel()

	now := time.Unix(100, 0)
	store := &values{answer: map[string]float64{"share": 0.6}}

	progress := run.NewProgress(store, "", readEvery, func() time.Time { return now })
	require.Equal(t, run.StepLive{}, progress.Of(t.Context(), liveRun(run.StatusRunning, openStep("share", ""))))
	require.Zero(t, store.asked())

	require.Equal(t, run.StepLive{}, run.NoProgress{}.Of(t.Context(), liveRun(run.StatusRunning, openStep("share", ""))))
}

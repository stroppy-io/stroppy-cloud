package run_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

// note is a milestone as Graphene delivers it: kind "note", the
// milestone's name as the subject, its payload as the input.
func note(id int64, name string, payload map[string]any) run.RawEvent {
	raw, _ := json.Marshal(payload)
	return run.RawEvent{ID: id, At: time.Unix(id, 0), Kind: "note", Subject: name, Input: raw}
}

func TestPackStepProjection(t *testing.T) {
	t.Parallel()

	var st run.State
	start, end := time.Unix(1, 0).UTC(), time.Unix(3, 0).UTC()
	st.Apply(run.StatusRunning, note(1, "step.started", map[string]any{"key": "load", "expected_ms": 2000}))
	if len(st.PackSteps) != 1 || !st.PackSteps[0].StartedAt.Equal(start) || !st.PackSteps[0].FinishedAt.IsZero() || st.PackSteps[0].ExpectedMS != 2000 {
		t.Fatalf("open step: %+v", st.PackSteps)
	}
	st.Apply(run.StatusRunning, note(2, "step.finished", map[string]any{
		"key": "load", "started_at": start, "finished_at": end, "expected_ms": 2000, "timed_out": true,
	}))
	if len(st.PackSteps) != 1 || !st.PackSteps[0].FinishedAt.Equal(end) || !st.PackSteps[0].TimedOut {
		t.Fatalf("closed step: %+v", st.PackSteps)
	}
	st.Apply(run.StatusRunning, note(3, "step.finished", map[string]any{"key": "bad", "started_at": end, "finished_at": start}))
	if len(st.PackSteps) != 1 {
		t.Fatalf("invalid milestone changed timeline: %+v", st.PackSteps)
	}
}

func TestPackStepProjectionKeepsRepeatedWindows(t *testing.T) {
	t.Parallel()
	var st run.State
	first, second := time.Unix(1, 0).UTC(), time.Unix(3, 0).UTC()
	st.Apply(run.StatusRunning, note(1, "step.started", map[string]any{"key": "load"}))
	st.Apply(run.StatusRunning, note(2, "step.finished", map[string]any{"key": "load", "started_at": first, "finished_at": time.Unix(2, 0).UTC()}))
	st.Apply(run.StatusRunning, note(3, "step.started", map[string]any{"key": "load"}))
	st.Apply(run.StatusRunning, note(4, "step.finished", map[string]any{"key": "load", "started_at": second, "finished_at": time.Unix(4, 0).UTC()}))
	if len(st.PackSteps) != 2 || !st.PackSteps[0].StartedAt.Equal(first) || !st.PackSteps[1].StartedAt.Equal(second) {
		t.Fatalf("repeated step lost its first window: %+v", st.PackSteps)
	}
}

func TestProjectionKeepsObservedAttemptOnCompletion(t *testing.T) {
	t.Parallel()

	st := run.NewState()
	st.Apply(run.StatusRunning, note(1, "phase.started", map[string]any{"phase": "workload"}))
	st.Apply(run.StatusRunning, run.RawEvent{
		ID: 2, At: time.Unix(2, 0), Kind: "activity-scheduled", Subject: "qa.activity.retry", ActivityID: "5",
	})
	started := st.Apply(run.StatusRunning, run.RawEvent{
		ID: 3, At: time.Unix(3, 0), Kind: "activity-started", Subject: "qa.activity.retry", ActivityID: "5",
		Attempt: 2, Error: "intentional first-attempt failure",
	})
	if started.Timeline == nil || started.Timeline.Attempt != 2 || started.Timeline.Error != "intentional first-attempt failure" {
		t.Fatalf("retry event: %+v", started.Timeline)
	}

	st.Apply(run.StatusRunning, run.RawEvent{
		ID: 4, At: time.Unix(4, 0), Kind: "activity-completed", Subject: "qa.activity.retry", ActivityID: "5",
	})

	for _, phase := range st.Phases {
		if phase.ID != run.PhaseWorkload {
			continue
		}

		if len(phase.Steps) != 1 || phase.Steps[0].Attempt != 2 || phase.Steps[0].Status != "completed" {
			t.Fatalf("workload activities: %+v", phase.Steps)
		}

		return
	}

	t.Fatal("no workload phase")
}

func TestProjectionHappyPath(t *testing.T) {
	st := run.NewState()
	status := run.StatusPending
	apply := func(e run.RawEvent) run.Outcome {
		o := st.Apply(status, e)
		if o.Status != "" {
			status = o.Status
		}
		return o
	}
	apply(run.RawEvent{ID: 1, At: time.Unix(1, 0), Kind: "run-started"})
	if status != run.StatusRunning {
		t.Fatalf("status %s", status)
	}
	apply(note(2, "phase.started", map[string]any{"phase": "provisioning"}))
	apply(run.RawEvent{ID: 3, At: time.Unix(3, 0), Kind: "activity-started", Subject: "stroppy.provider.ensure-config", ActivityID: "a1"})
	apply(run.RawEvent{ID: 4, At: time.Unix(4, 0), Kind: "activity-completed", Subject: "stroppy.provider.ensure-config", ActivityID: "a1"})
	apply(note(5, "machine.ready", map[string]any{"machine": "db-1", "role": "db", "id": "fhm1", "private_ip": "10.0.0.5", "public_ip": "1.2.3.4"}))
	apply(note(6, "phase.finished", map[string]any{"phase": "provisioning"}))
	apply(note(7, "phase.started", map[string]any{"phase": "deploying"}))
	apply(note(8, "container.ready", map[string]any{"container": "postgres", "role": "db", "machine": "db-1", "id": "abc"}))
	apply(note(9, "phase.finished", map[string]any{"phase": "deploying"}))
	apply(note(10, "phase.started", map[string]any{"phase": "workload"}))
	if st.Progress(run.PhaseWorkload) != 40 {
		t.Fatalf("progress %v", st.Progress(run.PhaseWorkload))
	}
	apply(note(13, "phase.finished", map[string]any{"phase": "workload"}))
	o := apply(note(14, "result.published", map[string]any{"segments": 1}))
	if !o.ResultReady {
		t.Fatal("result not flagged")
	}
	o = apply(run.RawEvent{ID: 15, At: time.Unix(15, 0), Kind: "run-completed"})
	if !o.Finished || status != run.StatusCompleted || o.Phase != run.PhaseDone {
		t.Fatalf("outcome %+v status %s", o, status)
	}
	if st.Machines["db-1"].PrivateIP != "10.0.0.5" || st.Machines["db-1"].Status != "ready" || st.Containers["postgres"].Status != "ready" {
		t.Fatalf("state %+v", st)
	}
	if len(st.Phases[0].Steps) != 1 || st.Phases[0].Steps[0].Status != "completed" || st.Phases[0].Steps[0].Title != "ensure-config" {
		t.Fatalf("steps %+v", st.Phases[0].Steps)
	}
	for _, p := range st.Phases {
		if p.Status == "pending" || p.Status == "running" {
			t.Fatalf("phase %s left %s", p.ID, p.Status)
		}
	}
}

func TestProjectionFailureSettlesPhases(t *testing.T) {
	st := run.NewState()
	st.Apply(run.StatusRunning, note(1, "phase.started", map[string]any{"phase": "workload"}))
	o := st.Apply(run.StatusRunning, run.RawEvent{ID: 3, At: time.Unix(3, 0), Kind: "run-failed", Error: "boom"})
	if o.Status != run.StatusFailed || o.Reason != "boom" {
		t.Fatalf("outcome %+v", o)
	}
	for _, p := range st.Phases {
		want := "skipped"
		if p.ID == run.PhaseWorkload {
			want = "failed"
		}
		if p.Status != want {
			t.Fatalf("phase %s is %s, want %s", p.ID, p.Status, want)
		}
	}
}

func TestPackStepProgressIgnoresPreviousStep(t *testing.T) {
	t.Parallel()

	var st run.State
	st.Apply(run.StatusRunning, note(1, "step.started", map[string]any{"key": "load", "expected_ms": 2000}))
	st.Apply(run.StatusRunning, note(2, "run.progress", map[string]any{"step": "load", "ratio": 0.5, "activities": 2}))
	load, ok := st.CurrentPackStep()
	if !ok || load.Key != "load" || load.Ratio == nil || *load.Ratio != 0.5 || load.Activities == nil || *load.Activities != 2 {
		t.Fatalf("load progress = %+v", load)
	}

	st.Apply(run.StatusRunning, note(3, "step.started", map[string]any{"key": "measure"}))
	st.Apply(run.StatusRunning, note(4, "run.progress", map[string]any{"step": "load", "ratio": 1}))
	st.Apply(run.StatusRunning, note(5, "run.progress", map[string]any{"step": "measure", "ratio": 1.2}))
	measure, ok := st.CurrentPackStep()
	if !ok || measure.Key != "measure" || measure.Ratio != nil || measure.Activities != nil {
		t.Fatalf("new step inherited a stale or invalid sample: %+v", measure)
	}
}

// A kept stand's event names its keep time when the pipeline reports one,
// and nothing dangling when it does not.
func TestStandKeptTitle(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		payload map[string]any
		want    string
	}{
		{"with a keep time", map[string]any{"keep": "2h0m0s"}, "Stand kept for 2h0m0s"},
		{"without one", map[string]any{}, "Stand kept"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var st run.State
			out := st.Apply(run.StatusRunning, note(1, "stand.kept", tc.payload))
			if out.Timeline == nil || out.Timeline.Title != tc.want {
				t.Fatalf("title: %+v", out.Timeline)
			}
		})
	}
}

// Windows of a run overlap: a background job's measure window stays open
// while a host command's window opens and closes; the current step is the
// window opened last among the open ones, and progress follows its name.
func TestCurrentPackStepAmongOverlappingWindows(t *testing.T) {
	t.Parallel()
	var st run.State
	st.Apply(run.StatusRunning, note(1, "step.started", map[string]any{"key": "measure", "name": "vus64"}))
	st.Apply(run.StatusRunning, note(2, "step.started", map[string]any{"key": "failover", "name": "kill"}))
	current, ok := st.CurrentPackStep()
	if !ok || current.Key != "failover" || current.Name != "kill" {
		t.Fatalf("current while both open: %+v", current)
	}
	st.Apply(run.StatusRunning, note(3, "step.finished", map[string]any{
		"key": "failover", "name": "kill", "started_at": time.Unix(2, 0).UTC(), "finished_at": time.Unix(3, 0).UTC(),
	}))
	st.Apply(run.StatusRunning, note(4, "run.progress", map[string]any{"step": "measure", "name": "vus64", "ratio": 0.5}))
	current, ok = st.CurrentPackStep()
	if !ok || current.Key != "measure" || current.Name != "vus64" || current.Ratio == nil || *current.Ratio != 0.5 {
		t.Fatalf("current after the command ended: %+v", current)
	}
	st.Apply(run.StatusRunning, note(5, "run.progress", map[string]any{"step": "measure", "name": "other", "ratio": 0.9}))
	if current, _ = st.CurrentPackStep(); *current.Ratio != 0.5 {
		t.Fatalf("a sample of another window moved the current one: %+v", current)
	}
}

//go:build integration

package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"github.com/graphene-ci/library/docker/dockertest"
	"github.com/graphene-ci/library/k8s/k8stest"
	"github.com/graphene-ci/pipeline/pkg/id"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/graphene-ci/pipeline/pkg/ref"
	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/workflows"
)

/*
SIMULATION: the REAL pipeline bodies (pipelines/workflows) executed on
Graphene's pipelinetest in virtual time. Only the cloud and the agents are
answered here: every Crossplane object turns Ready shortly after it is
declared, every agent connects after its declaration, agent activities
answer by scenario. What the run does in between — phases, milestones,
docker, artifacts, stand handover, cleanup — is the pipeline's own code.

The recording is shaped as Graphene's observe API translates a Temporal
history (graphene internal/services/observe.go): run-* and activity-*
kinds, the activity id is the scheduled event's id, the agent comes from
the "agent/<id>/run/<run>" queue, a milestone is `signal-received` with
subject `entity-note` and the note as a one-element JSON array.
*/

// simScenario is what goes wrong (or is held) in one simulated run.
type simScenario struct {
	// FailSegment ends that segment with a nonzero stroppy exit.
	FailSegment string
	// LoseSegment fails the segment activity itself (worker died).
	LoseSegment string
	// FailBaseline makes the baseline activity fail (never fatal).
	FailBaseline bool
	// FailHealthcheck is the spec name of a container that never turns healthy.
	FailHealthcheck string
	// FailDockerInstall breaks the package repository.
	FailDockerInstall bool
	// FailProviderConfig rejects the provider credentials.
	FailProviderConfig bool
	// FailMachine is a machine whose VM never converges.
	FailMachine string
	// AgentsNeverConnect leaves every agent offline.
	AgentsNeverConnect bool
	// FailArtifacts breaks every artifact upload (a warning, not a failure).
	FailArtifacts bool
	// TPS is the throughput the segments measure (0 = about 1180).
	TPS float64
	// Hold pauses the replay right after the first milestone of that name
	// until the test releases or cancels the run.
	Hold string
}

// simEvent is one recorded observe event at its virtual offset.
type simEvent struct {
	At time.Duration
	Ev *managementv1.Event
}

// simResource is a resource record with its lifecycle offsets (-1 = never).
type simResource struct {
	pipelinetest.Resource
	Declared, Ready, Deleted, Transferred time.Duration
	// Origin is the owner before a handover to the stand.
	Origin ref.OwnerRef
}

// simSegment is one workload segment as the runner lived it.
type simSegment struct {
	Name       string
	Index      int
	Agent      string
	Start, End time.Duration
	Status     spec.SegmentStatus
	Metrics    map[string]spec.MetricValue
}

// simChild is a child run a suite started, at its virtual offset.
type simChild struct {
	RunID string
	At    time.Duration
	Rec   *simRecord
}

// simRecord is everything one simulated run produced.
type simRecord struct {
	RunID     string
	Pipeline  string
	Params    json.RawMessage
	Scenario  simScenario
	Start     time.Time
	Duration  time.Duration
	Events    []simEvent
	Resources []simResource
	// Blobs are artifact bytes by blob location.
	Blobs map[string][]byte
	// Status is the terminal status Graphene reports.
	Status   string
	Result   json.RawMessage
	Error    string
	Segments []simSegment
	Children []simChild
	// CancelAt is the offset of the cancellation this record was made with.
	CancelAt time.Duration
}

// simRegistry is how a simulated run reaches the registry.
type simRegistry struct {
	URL string
	// Stands are the named stands Graphene holds in the run's namespace.
	Stands []string
	secret func(name string) string
}

// simT is the TestingT of a simulation outside a test goroutine: a fatal
// harness error aborts the simulation, not the test binary.
type simT struct {
	mu   sync.Mutex
	errs []string
}

type simAbort struct{}

func (s *simT) Helper() {}
func (s *simT) Errorf(f string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.errs = append(s.errs, fmt.Sprintf(f, a...))
}
func (s *simT) Fatalf(f string, a ...any) { s.Errorf(f, a...); panic(simAbort{}) }

// simDeadlock is the wall time a workflow task of a simulation may take
// before Temporal's deadlock detector fires. The production default is one
// second; a virtual-time run under a loaded race runner takes longer per
// turn, and a real blocking call still fails, at the environment's own test
// timeout.
const simDeadlock = 10 * time.Second

// simulate runs one pipeline to its end in virtual time starting at start.
// cancelAt > 0 cancels the run at that offset (a re-simulation of a run
// the operator cancelled: the history is identical up to that instant).
func simulate(
	runID, pipelineID string, params json.RawMessage, start time.Time, sc simScenario, cancelAt time.Duration,
	reg simRegistry,
) (rec *simRecord, err error) {
	st := &simT{}
	defer func() {
		if p := recover(); p != nil {
			if _, ok := p.(simAbort); !ok {
				panic(p)
			}
			err = fmt.Errorf("simulation of %s aborted: %s", runID, strings.Join(st.errs, "; "))
		}
	}()
	rec = &simRecord{RunID: runID, Pipeline: pipelineID, Params: params, Scenario: sc, Start: start, Blobs: map[string][]byte{}, CancelAt: cancelAt}
	rr := &simRecorder{rec: rec}
	var ts testsuite.WorkflowTestSuite
	ts.SetLogger(tlog.NewStructuredLogger(slog.New(slog.DiscardHandler)))
	env := ts.NewTestWorkflowEnvironment()
	w := pipelinetest.Install(st, env, worker.Options{DeadlockDetectionTimeout: simDeadlock})
	rr.w = w
	env.SetTestTimeout(2 * time.Minute)
	env.SetStartTime(start)
	// Milestones are read back from the emit dispatches (see history).
	w.Handle(workflows.ActivityEmit, func(workflow.Context, []any) (any, error) { return nil, nil })

	var wf any
	var input any
	switch pipelineID {
	case workflows.PackRunPipelineID:
		// A pack run's cloud is the same simulated one; its own activities —
		// the registry door included, reached at the real server with the
		// run's token — are packruntest's.
		var in spec.PackRun
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, fmt.Errorf("pack run: %w", err)
		}

		simCloud(w, sc)
		for _, stand := range reg.Stands {
			w.Stand(id.StandId(stand))
		}
		packruntest.Install(w, packruntest.Options{
			Tenant: in.Tenant, Token: reg.secret(in.Registry.TokenSecret), RegistryURL: reg.URL,
		})
		wf, input = pipelinetest.Workflow(w, workflows.PackRunPipelineID, workflows.PackRun), &in
	default:
		return nil, fmt.Errorf("pipeline %s is not simulated", pipelineID)
	}
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: "run/" + runID, TaskQueue: "run/" + runID})
	rawIn, _ := json.Marshal([]any{input}) //nolint:errcheck // spec types
	rr.edge(start, false, &managementv1.Event{Kind: "run-started", Input: rawIn})
	if cancelAt > 0 {
		env.RegisterDelayedCallback(env.CancelWorkflow, cancelAt)
	}
	env.ExecuteWorkflow(wf, input)
	end := env.Now()
	rec.Duration = end.Sub(start)

	werr := env.GetWorkflowError()
	var canceled *temporal.CanceledError
	switch {
	case werr == nil:
		var out json.RawMessage
		if err := env.GetWorkflowResult(&out); err != nil {
			return nil, err
		}
		rec.Status, rec.Result = "completed", out
		result, _ := json.Marshal([]json.RawMessage{out}) //nolint:errcheck // raw json
		rr.edge(end, true, &managementv1.Event{Kind: "run-completed", Status: "completed", Result: result})
	case errors.As(werr, &canceled) || (cancelAt > 0 && strings.Contains(werr.Error(), "canceled")):
		rec.Status = "canceled"
		rr.edge(end, true, &managementv1.Event{Kind: "run-canceled", Status: "canceled"})
	default:
		// A failed run closes with the partial result in the failure's
		// details (pipeline.FailureType), the way Graphene reads it back.
		rec.Status, rec.Error = "failed", rootCause(werr)
		rec.Result = partialResult(pipelineID, werr)
		rr.edge(end, true, &managementv1.Event{Kind: "run-failed", Status: "failed", Error: rec.Error})
	}
	rec.Resources = simResources(w, start)
	rr.history(start)
	for _, r := range rec.Resources {
		if !strings.HasPrefix(string(r.Ref), "artifact/") {
			continue
		}
		var state pipeline.ArtifactState
		if json.Unmarshal(r.State, &state) == nil {
			if data, ok := w.Blob(state.Blob); ok {
				rec.Blobs[state.Blob.Location] = data
			}
		}
	}
	return rec, nil
}

// partialResult is what a failed run collected before it ended: the
// pipeline closes with the result in the failure's details. (In the test
// environment a detail is the Go value itself, so it is read into the
// pipeline's own result type and marshalled here; over the wire Graphene
// reads the same payload as JSON.)
func partialResult(pipelineID string, err error) json.RawMessage {
	var app *temporal.ApplicationError
	if !errors.As(err, &app) || !app.HasDetails() {
		return nil
	}
	var out any
	switch pipelineID {
	case workflows.PackRunPipelineID:
		out = &spec.PackResult{}
	default:
		return nil
	}
	if app.Details(out) != nil {
		return nil
	}
	raw, marshalErr := json.Marshal(out)
	if marshalErr != nil || string(raw) == "null" {
		return nil
	}
	return raw
}

// rootCause strips Temporal's wrapping down to the pipeline's message.
func rootCause(err error) string {
	var app *temporal.ApplicationError
	if errors.As(err, &app) {
		return app.Error()
	}
	return err.Error()
}

// simResources folds the world's records with their lifecycle offsets.
func simResources(w *pipelinetest.World, start time.Time) []simResource {
	byRef := map[ref.OwnerRef]*simResource{}
	var order []ref.OwnerRef
	for _, live := range w.Resources() {
		r := &simResource{Resource: live, Declared: -1, Ready: -1, Deleted: -1, Transferred: -1, Origin: live.Owner}
		if live.From != "" {
			r.Origin = live.From
		}
		byRef[live.Ref] = r
		order = append(order, live.Ref)
	}
	for _, e := range w.Events() {
		r := byRef[e.Resource]
		if r == nil {
			continue
		}
		at := e.Time.Sub(start)
		switch e.Action {
		case "declare":
			r.Declared = at
		case "ready":
			r.Ready = at
		case "delete":
			r.Deleted = at
		case "transfer":
			r.Transferred = at
		}
	}
	out := make([]simResource, 0, len(order))
	for _, name := range order {
		out = append(out, *byRef[name])
	}
	return out
}

// --- recording ---------------------------------------------------------------

/*
The history is assembled from World.Calls after the run: every activity
dispatch with its queue, payload and outcome, ordered by one counter over
dispatches and completions (virtual time stands still inside a workflow
task). A milestone is the signal the emit activity sends: it lands between
the emit's dispatch and its completion.
*/

type simRecorder struct {
	mu  sync.Mutex
	w   *pipelinetest.World
	rec *simRecord
	// start/end are the run's first and last events.
	first, last *managementv1.Event
	end         time.Time
}

// edge records the run's first or last event.
func (r *simRecorder) edge(at time.Time, last bool, ev *managementv1.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if last {
		r.last, r.end = ev, at
		return
	}
	r.first = ev
}

// history turns the dispatches into the observe event list.
func (r *simRecorder) history(start time.Time) {
	type item struct {
		at    time.Time
		order float64
		ev    *managementv1.Event
		call  int
	}
	items := []item{{at: start, order: -1, ev: r.first, call: -1}}
	calls := r.w.Calls()
	for i, c := range calls {
		agent := agentOfQueue(c.TaskQueue)
		seq := float64(c.Seq)
		items = append(items,
			item{at: c.Time, order: seq, ev: &managementv1.Event{Kind: "activity-scheduled", Subject: c.Name, Agent: agent, Input: c.Args}, call: i},
			item{at: c.Time, order: seq + 0.1, ev: &managementv1.Event{Kind: "activity-started", Subject: c.Name, Agent: agent, Attempt: 1}, call: i})
		if c.Name == workflows.ActivityEmit {
			// The milestone the emit carries is an event of its own: kind
			// note, the milestone's name as the subject, its payload as
			// the input.
			var args []struct {
				Name    string          `json:"name"`
				Payload json.RawMessage `json:"payload,omitempty"`
			}
			if json.Unmarshal(c.Args, &args) == nil && len(args) == 1 && args[0].Name != "" {
				items = append(items, item{at: c.Time, order: seq + 0.2, ev: &managementv1.Event{Kind: "note", Subject: args[0].Name, Input: args[0].Payload}, call: -1})
			}
		}
		if c.Done.IsZero() || c.Canceled {
			continue
		}
		ev := &managementv1.Event{Kind: "activity-completed", Subject: c.Name, Agent: agent}
		switch {
		case c.Err != "" && strings.Contains(strings.ToLower(c.Err), "timeout"):
			ev.Kind, ev.Error = "activity-timed-out", c.Err
		case c.Err != "":
			ev.Kind, ev.Error = "activity-failed", c.Err
		case len(c.Result) > 0:
			ev.Result, _ = json.Marshal([]json.RawMessage{c.Result}) //nolint:errcheck // raw json
		}
		items = append(items, item{at: c.Done, order: float64(c.DoneSeq), ev: ev, call: i})
	}
	if r.last != nil {
		items = append(items, item{at: r.end, order: math.Inf(1), ev: r.last, call: -1})
	}
	sort.SliceStable(items, func(a, b int) bool {
		if !items[a].at.Equal(items[b].at) {
			return items[a].at.Before(items[b].at)
		}
		return items[a].order < items[b].order
	})
	ids := map[int]string{}
	for n, it := range items {
		it.ev.EventId = int64(n + 1)
		it.ev.TimeUnixNano = it.at.UnixNano()
		if it.call >= 0 {
			if it.ev.Kind == "activity-scheduled" {
				ids[it.call] = strconv.FormatInt(it.ev.EventId, 10)
			}
			it.ev.ActivityId = ids[it.call]
		}
		r.rec.Events = append(r.rec.Events, simEvent{At: it.at.Sub(start), Ev: it.ev})
	}
}

// agentOfQueue extracts the agent from an "agent/<id>/run/<run>" queue.
func agentOfQueue(queue string) string {
	if rest, ok := strings.CutPrefix(queue, "agent/"); ok {
		if agent, _, ok := strings.Cut(rest, "/run/"); ok {
			return agent
		}
	}
	return ""
}

// --- the cloud ---------------------------------------------------------------

// simCloud converges every declared Crossplane object and connects every
// declared agent. Nothing here knows the names a RunSpec will produce: the
// world reports each record as it is declared. One observed object
// satisfies every kind's readiness predicate (typed decoding ignores the
// fields a kind does not have).
func simCloud(w *pipelinetest.World, sc simScenario) {
	objects := k8stest.Install(w)
	dockertest.Install(w, "28.5.2")
	if sc.FailDockerInstall {
		w.Handle("docker.install", func(workflow.Context, []any) (any, error) {
			return nil, errors.New("E: Unable to locate package docker-ce: package repository unavailable")
		})
	}
	machines := 0
	w.OnDeclare(func(r pipelinetest.Resource) {
		name := string(r.Ref)
		switch {
		case strings.HasPrefix(name, "agent/"):
			if sc.AgentsNeverConnect {
				return
			}
			agent := id.AgentId(strings.TrimPrefix(name, "agent/"))
			w.Env.RegisterDelayedCallback(func() { w.Connect(agent) }, agentConnects)
		case strings.HasPrefix(name, "k8s."):
			kind, _, _ := strings.Cut(name, "/")
			delay, ip, public := 3*time.Second, "", ""
			switch {
			case strings.HasSuffix(kind, ".Instance"):
				machines++
				delay = 40 * time.Second
				ip, public = fmt.Sprintf("10.130.0.%d", 9+machines), fmt.Sprintf("84.201.%d.%d", 140+machines/250, 10+machines%250)
				if sc.FailMachine != "" && strings.HasSuffix(name, "-"+sc.FailMachine) {
					w.FailResource(r.Ref, errors.New("Quota limit vpc.externalAddresses.count exceeded"))
					return
				}
			case strings.HasSuffix(kind, ".Disk"):
				delay = 8 * time.Second
			case strings.Contains(kind, ".ydb."):
				delay = 4 * time.Minute
			}
			live := simReadyObject(name, ip, public)
			w.Env.RegisterDelayedCallback(func() { _ = objects.Set(r.Ref, live) }, delay) //nolint:errcheck // static fixture
		}
	})
}

// agentConnects is how long a machine takes to boot and its agent to reach
// the server after the VM runs.
const agentConnects = 75 * time.Second

func simReadyObject(name, ip, public string) map[string]any {
	short := name[strings.LastIndexByte(name, '/')+1:]
	at := map[string]any{
		"id": "sim-" + short, "status": "running", "instanceState": "running",
		"ydbFullEndpoint": "grpcs://ydb.serverless.yandexcloud.net:2135/?database=/ru-central1/b1gsim/" + short,
	}
	if ip != "" {
		at["networkInterface"] = []any{map[string]any{"ipAddress": ip, "natIpAddress": public}}
		at["privateIp"], at["publicIp"] = ip, public
	}
	return map[string]any{"status": map[string]any{
		"conditions": []any{map[string]any{"type": "Ready", "status": "True", "reason": "Available"}},
		"atProvider": at,
	}}
}

// --- the agents --------------------------------------------------------------

// --- suites ------------------------------------------------------------------

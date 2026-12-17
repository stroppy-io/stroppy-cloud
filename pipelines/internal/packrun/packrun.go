package packrun

import (
	"errors"
	"fmt"
	"sync"
	"time"

	dockerlib "github.com/graphene-ci/library/docker"
	k8slib "github.com/graphene-ci/library/k8s"
	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/artifact"
	"github.com/graphene-ci/pipeline/pkg/id"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/graphene-ci/pipeline/pkg/wire"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/provision"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// PipelineID is the Graphene pipeline id of the pack run.
const PipelineID = "stroppy-pack-run"

// Timeouts of the run-queue activities (bounded, retried by the SDK). The
// closure comes from the registry, which is the server itself: a run
// launched into the server's restart (a release, an evicted pod) keeps
// asking for the whole retry policy.
const (
	fetchTimeout     = 4 * time.Minute
	providerTimeout  = 5 * time.Minute
	imagesTimeout    = 3 * time.Minute
	agentConnectWait = 15 * time.Minute
)

// Phase names — the server's RunPhase enum, as the old run's.
const (
	PhaseProvisioning = "provisioning"
	PhaseDeploying    = "deploying"
	PhaseWorkload     = "workload"
	PhaseCollecting   = "collecting"
	PhaseTeardown     = "teardown"
)

// run is one execution: the input, what it provisioned and collected.
type run struct {
	ctx     pipeline.Context
	in      *spec.PackRun
	st      *state
	infra   *provision.Infra
	loaded  *loadedPack
	bound   *bound
	refusal *spec.Refusal
	kept    bool
	failure *FailureError
	// reverts are each machine's steps that undo the stand's host settings.
	reverts []hostRevert
	// hostValues are the sysctl values a setting's function of the machine
	// answered, by setting and machine, resolved once after binding.
	hostValues map[*abi.HostSetting]map[string]map[string]string
	// metrics is the Victoria the run queries ("" = none).
	metrics string
	// collectors are each machine's OTLP collector as its executor answered
	// once in this run.
	collectors map[id.AgentId]collector
	// nextJob distinguishes invocations, even when they share a machine and image.
	nextJob int
	// reports are the stand's machines as the run sees them; steals are the
	// noise poller's samples per machine; links the measured bandwidths.
	reports map[string]*spec.MachineReport
	steals  map[string][]float64
	stealMu sync.Mutex
	links   []spec.LinkSpeed
	// noiseCancel stops the noise pollers when the test ends.
	noiseCancel func()
	// agents are every machine's agent as activities target them — declared
	// or brought; brought are the stand's machines the run attached to; dirty
	// the arbitrary commands run on them.
	sshGroups map[string]map[string]sshPeer
	// tlsCAs are the TLS groups' authorities by group; tlsCerts the issued
	// material by group, machine and name.
	tlsCAs   map[string]string
	tlsCerts map[string]tlsIssued
	agents   map[string]pipeline.Agent
	brought  map[string]pipeline.AttachedAgent
	dirty    []spec.Dirty
}

func newRun(ctx pipeline.Context, input *spec.PackRun) *run {
	return &run{
		ctx:        ctx,
		in:         input,
		st:         newState(func() time.Time { return workflow.Now(ctx.Context) }, input.Limits.MaxRecords),
		metrics:    input.MetricsURL,
		collectors: map[id.AgentId]collector{},
		steals:     map[string][]float64{},
		agents:     map[string]pipeline.Agent{},
		tlsCAs:     map[string]string{},
		tlsCerts:   map[string]tlsIssued{},
		brought:    map[string]pipeline.AttachedAgent{},
	}
}

// Run is the pipeline body: PackRun in, PackResult out. Phases:
// provisioning (the closure, the binding, the machines), deploying (the
// platform's lines: host settings, services, jobs, netcheck), workload
// (run(ctx, i, st) under the run's bound), collecting (the rows), keep or
// teardown. A failure is typed and ends the run with its partial result.
func Run(ctx pipeline.Context, input *spec.PackRun) (spec.PackResult, error) {
	if ctx.Recording() {
		recordWalk(ctx)

		return spec.PackResult{}, nil
	}

	if err := input.Validate(); err != nil {
		return failed(&spec.PackResult{Test: input.Test}, platform(spec.FailRefused, err, "", nil))
	}

	state := newRun(ctx, input)
	defer state.cleanup()

	result, err := state.execute()
	state.keep(ctx)

	if err == nil {
		state.handOver()
	}

	return failed(&result, err)
}

// cancellation is the run's own cancellation as an error to return, or nil
// when the error is not one: a canceled activity, or any end while the run
// is canceled.
func (r *run) cancellation(err error) error {
	var canceled *temporal.CanceledError
	if errors.As(err, &canceled) {
		return canceled
	}

	if r.ctx.Err() != nil {
		return fmt.Errorf("run canceled: %w", temporal.NewCanceledError())
	}

	return nil
}

// failed ends the run: a typed failure is returned as it is, with the
// failure repeated in the partial result (the SDK carries the result in the
// failure's details, the only thing Temporal keeps of a failed workflow);
// a cancellation is returned raw, so the run ends canceled, not failed.
func failed(result *spec.PackResult, err error) (spec.PackResult, error) {
	if err == nil {
		return *result, nil
	}

	var typed *FailureError
	if errors.As(err, &typed) {
		result.Failure = typed.Failure

		return *result, typed
	}

	return *result, err
}

// execute runs the phases under the run's bound: past the run timeout the
// run ends in a `timeout` failure at the open step; a cancellation is the
// SDK's (the CanceledError it raises at the next timer or activity).
func (r *run) execute() (spec.PackResult, error) {
	// Buffered: the phases end their own way after the bound canceled them.
	done := workflow.NewBufferedChannel(r.ctx.Context, 1)
	pctx, stopPhases := workflow.WithCancel(r.ctx.Context)

	var out outcome

	workflow.Go(pctx, func(gctx workflow.Context) {
		result, err := r.phases(pipeline.Context{Context: gctx})
		done.Send(gctx, outcome{result: result, err: err})
	})

	timer := workflow.NewTimer(r.ctx.Context, r.in.Limits.RunTimeout())
	selector := workflow.NewSelector(r.ctx.Context)
	timedOut := false

	selector.AddFuture(timer, func(workflow.Future) { timedOut = true })
	selector.AddReceive(done, func(channel workflow.ReceiveChannel, _ bool) { channel.ReceiveAsync(&out) })
	selector.Select(r.ctx.Context)

	// Temporal also marks the timer ready when it is canceled.
	if canceled := r.cancellation(out.err); canceled != nil {
		return r.result(), canceled
	}

	if timedOut {
		step := r.st.currentStep()
		r.st.timeOutAll()
		// The open actions stop now, not when Graphene removes their
		// machines: canceling the phases cancels the actions' activities,
		// and the agent removes a canceled job's container.
		stopPhases()
		done.Receive(r.ctx.Context, nil)

		return r.result(), &FailureError{
			Failure: failure(spec.FailureTimeout, spec.FailRunTimeout, ErrRunTimeout, nil, step),
		}
	}

	stopPhases()

	return out.result, out.err
}

// outcome is a phase set's end.
type outcome struct {
	result spec.PackResult
	err    error
}

// phases is the run proper, in order; the first failure ends it.
func (r *run) phases(ctx pipeline.Context) (spec.PackResult, error) {
	if r.in.Stand != nil && r.in.Stand.Deploy {
		return r.deployOnly(ctx)
	}

	if r.in.Stand != nil {
		return r.enrollOnly(ctx)
	}

	if err := r.provision(ctx); err != nil {
		return r.endWith(ctx, err)
	}

	if err := r.deploy(ctx); err != nil {
		r.snapshots(ctx)
		r.abandon(ctx)

		return r.endWith(ctx, err)
	}

	if err := r.workload(ctx); err != nil {
		r.snapshots(ctx)
		r.abandon(ctx)

		return r.endWith(ctx, err)
	}

	if err := r.collect(ctx); err != nil {
		r.abandon(ctx)

		return r.endWith(ctx, err)
	}

	if err := r.teardown(ctx, true); err != nil {
		return r.endWith(ctx, err)
	}

	return r.result(), nil
}

// keep hands the saved files to the stand for the artifact retention, as
// the legacy pipeline hands its reports: without it the run's own records
// go with the run when the body returns. A file whose upload failed is a
// warning, not a failure — the benchmark happened. Not under cancellation:
// the transfers could not answer, and a canceled run keeps nothing.
func (r *run) keep(ctx pipeline.Context) {
	if r.ctx.Err() != nil {
		return
	}

	for _, handle := range r.st.saved() {
		if _, err := handle.TryReady(ctx); err != nil {
			ctx.Logger().Warn("saved file upload failed", wordError, err.Error())

			continue
		}

		pipeline.ToStand(ctx, handle, pipeline.KeepFor(spec.ArtifactRetention))
	}
}

// abandon tears the stand down after a failure, without a keep: the
// failure is the run's end, the teardown is the platform's own business
// and never covers it.
func (r *run) abandon(ctx pipeline.Context) {
	if err := r.teardown(ctx, false); err != nil {
		r.ctx.Logger().Warn("teardown after a failure", wordError, err.Error())
	}
}

// endWith returns the result with the failure on it.
func (r *run) endWith(ctx pipeline.Context, err error) (spec.PackResult, error) {
	if err == nil {
		return r.result(), nil
	}

	// A cancellation of the run closes it canceled, not failed: it goes back
	// as it came, and Temporal keeps the run's status.
	if canceled := r.cancellation(err); canceled != nil {
		return r.result(), canceled
	}

	typed := failureOf(err, spec.FailProvision)
	r.failure = typed
	result := r.result()
	result.Failure = typed.Failure

	events.Emit(ctx, RunFailed, events.Payload{
		"type": typed.Failure.Type, "key": typed.Failure.Key, "step": typed.Failure.Step, "error": typed.Failure.Error,
	})

	return result, typed
}

// result is the collected result so far, with the test's address.
func (r *run) result() spec.PackResult {
	result := r.st.result()
	result.Test = r.in.Test
	result.Refusal = r.refusal
	result.Dirty = r.dirty

	if r.bound != nil {
		machines := r.machineReports()
		result.Machines, result.Links, result.Noise = machines, r.links, r.noise()
		result.Hardware = spec.HardwareKey(machines, r.isLoaded)
		result.HardwareGroups = spec.HardwareGroups(machines, r.isLoaded)
		result.Class = spec.EffectiveClass(machines, r.isLoaded)
	}

	return result
}

// snapshots takes every machine's network state after a failure: the
// evidence the operator needs.
func (r *run) snapshots(ctx pipeline.Context) {
	if r.infra == nil {
		return
	}

	names := make([]string, 0, len(r.infra.Order))
	fns := make([]func(pipeline.Context) error, 0, len(r.infra.Order))

	for _, name := range r.infra.Order {
		machine := r.infra.Machines[name]
		names = append(names, name)
		fns = append(fns, func(gctx pipeline.Context) error {
			_, err := activity.Activity(gctx, machine.Agent,
				activity.Fn(activities.NameNetSnapshot, activities.NetSnapshot, activities.NetSnapshotRequest{
					Label: "failure-" + name, Machine: name, Context: []string{"run failed"},
				}), activity.WithTimeout(snapshotTimeout))

			return fmt.Errorf("%w: %w", ErrActivity, err)
		})
	}

	// The snapshots are evidence; their loss is logged, never fatal.
	_ = parallel(ctx, names, fns)
}

// cleanup announces the teardown phase unless the stand was kept: the SDK's
// cleanup cascade runs after the body returns.
func (r *run) cleanup() {
	if r.loaded != nil {
		r.loaded.release()
	}

	if r.kept || r.ctx.Err() != nil || r.infra == nil {
		return
	}

	events.Emit(r.ctx, events.PhaseStarted, events.Payload{phaseKey: PhaseTeardown, "platform": true})
}

// recordWalk declares every activity and kind the run may use, once and
// unconditionally: the SDK's zero path.
func recordWalk(ctx pipeline.Context) {
	activities.Register(ctx)
	events.Register(ctx)

	for _, provider := range provision.Default() {
		k8s := k8slib.NewClientInCluster(provider.Scheme())
		provider.Record(ctx, k8s)
	}

	agent := pipeline.NewAgent(
		ctx,
		"record-agent",
		pipeline.WithLabels(map[string]string{"role": "record", "machine": "record"}),
	)
	if _, err := activity.Activity(ctx, agent, dockerlib.Install()); err != nil {
		// A kind that could not be declared is missing from the manifest:
		// the publish refuses on it; here it is logged, never fatal.
		ctx.Logger().Error("recording pass: docker install", "error", err)
	}

	dockerlib.Container(ctx, agent, dockerlib.Spec{Name: "record-container"})

	// A job is a call, not a resource: the pass sees it only through the
	// call the run makes.
	_, _ = activity.Activity(ctx, agent, dockerlib.Job(dockerlib.JobSpec{Name: "record-job"}))
	_, _ = activity.Activity(ctx, agent, activity.Fn(activities.NameNoiseSample, activities.NoiseSample,
		activities.NoiseSampleRequest{Interval: time.Minute, Span: time.Minute}))

	pipeline.NewArtifact(ctx, "record-artifact", artifact.FromBytes([]byte("record")))
	pipeline.NewArtifact(ctx, "record-machines-artifact", artifact.FromAgentFile(agent, "record-path"))
	pipeline.ToStand(ctx, agent)
	pipeline.AttachAgent(ctx, "record-kept-agent")
}

// parallel runs fns concurrently as workflow goroutines and joins their
// errors, naming each failed unit. Deterministic: results are collected in
// input order. Temporal walks parent contexts by concrete type: the
// embedded workflow.Context is handed over, never the pipeline wrapper.
func parallel(ctx pipeline.Context, names []string, fns []func(pipeline.Context) error) error {
	if len(names) != len(fns) {
		return ErrParallelShape
	}

	errs := make([]error, len(fns))
	group := workflow.NewWaitGroup(ctx.Context)

	for i := range fns {
		group.Add(1)

		workflow.Go(ctx.Context, func(gctx workflow.Context) {
			defer group.Done()
			defer func() {
				if recovered := recover(); recovered != nil {
					if e, ok := recovered.(error); ok {
						errs[i] = e

						return
					}

					errs[i] = fmt.Errorf("%w: %v", ErrPanicked, recovered)
				}
			}()

			errs[i] = fns[i](pipeline.Context{Context: gctx})
		})
	}

	group.Wait(ctx.Context)

	var joined []error

	for i, err := range errs {
		if err != nil {
			joined = append(joined, fmt.Errorf("%s: %w", names[i], err))
		}
	}

	return errors.Join(joined...)
}

// The run-queue activities' retry policy: transient failures only, a
// bounded attempt count. Eight attempts wait two minutes between them: a
// server restart takes one.
const (
	retryInitial     = 2 * time.Second
	retryBackoff     = 2
	retryMaxInterval = 30 * time.Second
	retryAttempts    = 8
)

// runQueue is the run queue's activity options for a run-queue call.
func runQueue(ctx pipeline.Context, timeout time.Duration) workflow.ActivityOptions {
	return workflow.ActivityOptions{
		TaskQueue:           wire.RunQueue(ctx.RunId()),
		StartToCloseTimeout: timeout,
		RetryPolicy:         retryPolicy(),
	}
}

// retryPolicy is the policy of every run-queue activity.
func retryPolicy() *temporal.RetryPolicy {
	return &temporal.RetryPolicy{
		InitialInterval: retryInitial, BackoffCoefficient: retryBackoff,
		MaximumInterval: retryMaxInterval, MaximumAttempts: retryAttempts,
	}
}

// retryWaits is how long the policy waits between its attempts: a failure
// the policy outlives is one shorter than its attempts.
func retryWaits() time.Duration {
	wait, interval := time.Duration(0), retryInitial

	for range retryAttempts - 1 {
		wait += min(interval, retryMaxInterval)
		interval = time.Duration(float64(interval) * retryBackoff)
	}

	return wait
}

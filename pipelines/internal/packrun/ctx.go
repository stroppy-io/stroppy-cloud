package packrun

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/artifact"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	starlarkjson "go.starlark.net/lib/json"
	"go.starlark.net/starlark"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Timeouts of the ctx primitives' activities.
const (
	containerTimeout = 24 * time.Hour
	commandTimeout   = 30 * time.Minute
	filesTimeout     = 5 * time.Minute
	probeTimeout     = 2 * time.Minute
	untilInterval    = 5 * time.Second
)

// frameKey is the thread local holding the frame a primitive runs in.
const frameKey = "packrun.frame"

// continueSignal is the signal that ends a pause (§25.4 :continue).
const continueSignal = "continue"

// frame is one Starlark thread's view of the run: the run and the workflow
// context its activities are scheduled from (a parallel child has its own).
type threadFrame struct {
	run *run
	ctx pipeline.Context
}

// frameOf reads the thread's frame.
func frameOf(thread *starlark.Thread) *threadFrame {
	if frame, ok := thread.Local(frameKey).(*threadFrame); ok {
		return frame
	}

	return nil
}

// impls are the acting bodies of @ctx for this run: every call is one
// activity or resource, every outcome a result value.
func (r *run) impls() builtins.Impls {
	return builtins.Impls{
		abi.ModCtx + ".ctx.step":        r.step(),
		abi.ModCtx + ".ctx.container":   r.container(),
		abi.ModCtx + ".ctx.start":       r.start(),
		abi.ModCtx + ".ctx.command":     r.command(),
		abi.ModCtx + ".ctx.file.read":   r.fileRead(),
		abi.ModCtx + ".ctx.files.write": r.filesWrite(),
		abi.ModCtx + ".ctx.wait.tcp":    r.waitTCP(),
		abi.ModCtx + ".ctx.wait.ready":  r.waitReady(),
		abi.ModCtx + ".ctx.wait.until":  r.waitUntil(),
		abi.ModCtx + ".ctx.wait.done":   r.waitDone(),
		abi.ModCtx + ".ctx.net.probe":   r.probe(),
		abi.ModCtx + ".ctx.sleep":       r.sleep(),
		abi.ModCtx + ".ctx.parallel":    r.parallel(),
		abi.ModCtx + ".ctx.record":      r.record(),
		abi.ModCtx + ".ctx.save":        r.save(),
		abi.ModCtx + ".ctx.fail":        r.fail(),
		abi.ModCtx + ".ctx.log.debug":   r.log("debug"),
		abi.ModCtx + ".ctx.log.info":    r.log("info"),
		abi.ModCtx + ".ctx.log.warn":    r.log("warn"),
		abi.ModCtx + ".ctx.log.error":   r.log(wordError),
		abi.ModCtx + ".ctx.snapshot":    r.snapshot(),
		abi.ModCtx + ".ctx.pause":       r.pause(),
	}
}

// agentOf is the agent of the machine an argument names.
func (frame *threadFrame) agentOf(value starlark.Value) (machineAgent, *decl.Machine, error) {
	machine, ok := decl.MachineOf(value)
	if !ok {
		return machineAgent{}, nil, ErrWantMachine
	}

	// A brought machine is the run's while the run works on it.
	if attached, brought := frame.run.brought[machine.Name]; brought {
		return machineAgent{attached}, machine, nil
	}

	provisioned := frame.run.infra.Machines[machine.Name]
	if provisioned == nil {
		return machineAgent{}, nil, fmt.Errorf("%w: %q", ErrForeignMachine, machine.Name)
	}

	return machineAgent{provisioned.Agent}, machine, nil
}

// step arms the step: the state's window, the milestone, the step's own
// time limit and its progress.
func (r *run) step() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		step, ok := builtins.AsObject(args["s"], abi.TStep)
		if !ok {
			return nil, ErrWantStep
		}

		key := step.Key()

		expected, err := r.expectedOf(thread, step)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		window, fresh := r.st.step(key, expected)
		r.stepFinished(frame.ctx)

		if !fresh {
			return starlark.None, nil
		}

		events.Emit(frame.ctx, StepStarted, events.Payload{wordKey: key, "expected_ms": window.ExpectedMS})

		r.stepObject = step
		r.armStepLimit(frame, key, expected)
		r.armProgress(frame, step, key)

		return starlark.None, nil
	}
}

// expectedOf is a step's planned duration: a duration, or a function of
// the inputs evaluated on the thread.
func (r *run) expectedOf(thread *starlark.Thread, step *builtins.Object) (time.Duration, error) {
	declared, ok := builtins.AsPayload[*abi.Step](step)
	if !ok || declared.Expected == nil {
		return 0, nil
	}

	if d, isDuration := builtins.AsDuration(declared.Expected); isDuration {
		return d, nil
	}

	value, err := starlark.Call(thread, declared.Expected, starlark.Tuple{r.loaded.test.Inputs}, nil)
	if err != nil {
		return 0, fmt.Errorf("step %q: expected: %w", declared.Key, err)
	}

	d, isDuration := builtins.AsDuration(value)
	if !isDuration {
		return 0, fmt.Errorf("step %q: expected: got %s, %w", declared.Key, value.Type(), ErrWantDuration)
	}

	return d, nil
}

// stepCancel stops the open step's clock and progress; nil when none.
func (r *run) stepClockStop() {
	if r.cancelStep != nil {
		r.stepRemaining = max(0, r.stepDeadline.Sub(workflow.Now(r.ctx.Context)))
		r.cancelStep()
		r.cancelStep = nil
	}

	if r.progressCancel != nil {
		r.progressCancel()
		r.progressCancel = nil
	}
}

// armStepLimit starts the step's clock: past its limit the thread is
// canceled and the run ends in a timeout failure at that step. A step
// without an expected duration is bounded by the run alone.
func (r *run) armStepLimit(frame *threadFrame, key string, expected time.Duration) {
	r.stepClockStop()

	limit := r.in.Limits.StepLimit(expected)
	if limit <= 0 {
		return
	}

	r.armLimit(frame, key, limit)
}

// armLimit starts the open step's clock for a duration: the thread is
// canceled past it. A pause stops the clock and restarts it with what is
// left (resumeStepLimit).
func (r *run) armLimit(frame *threadFrame, key string, limit time.Duration) {
	r.stepDeadline = workflow.Now(frame.ctx.Context).Add(limit)
	r.stepRemaining = limit

	tctx, cancel := workflow.WithCancel(frame.ctx.Context)
	r.cancelStep = cancel

	workflow.Go(tctx, func(gctx workflow.Context) {
		if workflow.Sleep(gctx, limit) != nil {
			return
		}

		r.timedOut = key
		r.st.timedOut()
		r.loaded.test.Thread.Cancel("step timeout")
	})
}

// armProgress polls the step's share and activities from Victoria while
// the step runs; a step without progress, or a run without Victoria, has none.
func (r *run) armProgress(frame *threadFrame, step *builtins.Object, key string) {
	declared, ok := builtins.AsPayload[*abi.Step](step)
	if !ok || declared.Progress == nil || r.metrics == "" {
		return
	}

	ratio, activityQuery := sourceOf(declared.Progress.Ratio), sourceOf(declared.Progress.Activities)
	if ratio == "" && activityQuery == "" {
		return
	}

	tctx, cancel := workflow.WithCancel(frame.ctx.Context)
	r.progressCancel = cancel

	workflow.Go(tctx, func(gctx workflow.Context) {
		for {
			if workflow.Sleep(gctx, r.in.Limits.ProgressInterval()) != nil {
				return
			}

			progress := map[string]any{wordStep: key}

			if value, found := r.metric(gctx, ratio); found {
				progress["ratio"] = value
			}

			if value, found := r.metric(gctx, activityQuery); found {
				progress["activities"] = value
			}

			events.Emit(pipeline.Context{Context: gctx}, RunProgress, events.Payload(progress))
		}
	})
}

// sourceOf is a source's expression ("" when none).
func sourceOf(value starlark.Value) string {
	if source, ok := builtins.AsObject(value, abi.TSource); ok {
		if expr, isSource := builtins.AsPayload[*abi.Source](source); isSource {
			return expr.Expr
		}
	}

	return ""
}

// metric asks Victoria for a source's current value (false when absent).
func (r *run) metric(ctx workflow.Context, query string) (float64, bool) {
	if query == "" {
		return 0, false
	}

	actx := workflow.WithActivityOptions(ctx, runQueue(pipeline.Context{Context: ctx}, probeTimeout))

	var result activities.MetricQueryResult

	err := workflow.ExecuteActivity(actx, activities.NameMetricQuery, activities.MetricQueryRequest{
		URL: r.metrics, Query: query, Labels: r.runLabels(),
	}).Get(ctx, &result)
	if err != nil || len(result.Samples) == 0 {
		return 0, false
	}

	return result.Samples[0].Value, true
}

// runLabels scope a query to this run: the labels every series of the run carries.
func (r *run) runLabels() map[string]string {
	labels := make(map[string]string, len(r.in.Observability.Labels)+1)
	for key, value := range r.in.Observability.Labels {
		labels[key] = value
	}

	labels["stroppy_run_id"] = r.in.RunID

	return labels
}

// container runs a container to its end on the machine; the exit code is data.
func (r *run) container() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		agent, machine, err := frame.agentOf(args["m"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		jobspec, out, err := r.jobSpec(thread, agent, machine, args)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		r.markDirty(machine.Name, command(jobspec.Config.Cmd))

		if err := r.pull(frame.ctx, agent, jobspec.Config.Image, machine.Name); err != nil {
			return nil, err
		}

		var report dockerlib.JobReport

		managed, _ := starlark.AsString(args["managed_ydb"])

		report, err = r.runContainerJob(frame.ctx, agent, jobspec, managed, activitySource(positionOf(thread)))
		if err != nil {
			if r.timedOut != "" {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return nil, platform(spec.FailDeploy, err, r.st.currentStep(), map[string]string{wordMachine: machine.Name})
		}

		return resultValue(report.ExitCode == 0, report.ExitCode, report.Tail, out), nil
	}
}

// jobSpec is the container(...) and start(...) spec on a machine.
func (r *run) jobSpec(
	thread *starlark.Thread,
	agent pipeline.Agent,
	machine *decl.Machine,
	args map[string]starlark.Value,
) (dockerlib.JobSpec, string, error) {
	r.nextJob++
	name := spec.ContainerName(r.in.RunID, fmt.Sprintf("%s-ctx-%d", machine.Name, r.nextJob))
	image, _ := starlark.AsString(args["image"])
	cfg := &container.Config{Image: image, Cmd: strListOr(args["args"])}
	host := &container.HostConfig{NetworkMode: "host"}

	if err := r.fillEnv(thread, machine.Name, args["m"], cfg, args["env"]); err != nil {
		return dockerlib.JobSpec{}, "", err
	}

	output, _ := starlark.AsString(args["out"])

	mounts, out, err := containerFiles(frameOf(thread).ctx, agent, name, args["files"], output)
	if err != nil {
		return dockerlib.JobSpec{}, "", err
	}

	host.Mounts = mounts

	return dockerlib.JobSpec{Name: name, Config: cfg, Host: host}, out, nil
}

// fillEnv sets the container's environment: the given env (a dict or a
// function of the machine) over the run's identity.
func (r *run) fillEnv(
	thread *starlark.Thread,
	name string,
	machine starlark.Value,
	cfg *container.Config,
	value starlark.Value,
) error {
	env, err := valueForMachine(thread, value, machine)
	if err != nil {
		return err
	}

	lines := r.identityEnv("", name)

	if dict, ok := env.(*starlark.Dict); ok {
		for _, item := range dict.Items() {
			key, _ := starlark.AsString(item[0])

			lines = append(lines, key+"="+decl.Text(item[1]))
		}
	}

	cfg.Env = lines

	return nil
}

// valueForMachine evaluates an argument that may be a function of the machine.
func valueForMachine(thread *starlark.Thread, value, machine starlark.Value) (any, error) {
	if value == nil || builtins.IsNone(value) {
		return starlark.None, nil
	}

	switch value.(type) {
	case *starlark.Dict, *starlark.List:
		return value, nil
	}

	if callable, isCallable := value.(starlark.Callable); isCallable {
		called, err := starlark.Call(thread, callable, starlark.Tuple{machine}, nil)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrStarlark, err)
		}

		return called, nil
	}

	return value, nil
}

// identityEnv is the environment every container of the run gets: the
// OTEL_RESOURCE_ATTRIBUTES the platform's series are labeled by (§14.1)
// and the collector's address when the profile has one.
func (r *run) identityEnv(step, machine string) []string {
	attrs := []string{
		"stroppy.run_id=" + r.in.RunID, "stroppy.tenant=" + r.in.Tenant,
		"stroppy.machine=" + machine, "stroppy.step=" + step,
	}

	lines := []string{"OTEL_RESOURCE_ATTRIBUTES=" + joinAttrs(attrs)}

	if r.in.Observability.OTLPEndpoint != "" {
		lines = append(lines, "OTEL_EXPORTER_OTLP_ENDPOINT="+r.in.Observability.OTLPEndpoint)
	}

	return lines
}

// joinAttrs is a resource attribute list on one line.
func joinAttrs(attrs []string) string { return strings.Join(attrs, ",") }

// strListOr reads a list argument of strings ("" entries dropped).
func strListOr(value any) []string {
	list, isList := value.(*starlark.List)
	if !isList {
		return nil
	}

	out := make([]string, 0, list.Len())
	for i := range list.Len() {
		s, _ := starlark.AsString(list.Index(i))
		out = append(out, s)
	}

	return out
}

// start starts a container in the background; wait.done collects it.
func (r *run) start() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		agent, machine, err := frame.agentOf(args["m"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		jobspec, out, err := r.jobSpec(thread, agent, machine, args)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		managed, _ := starlark.AsString(args["managed_ydb"])

		job := &job{agent: agent, spec: jobspec, out: out}
		if err := r.pull(frame.ctx, agent, jobspec.Config.Image, machine.Name); err != nil {
			return nil, err
		}

		job.begin(frame.ctx, r, managed, activitySource(positionOf(thread)))

		return builtins.NewObject(
			abi.TJobHandle,
			"",
			nil,
			nil,
			job,
			positionOf(thread),
		), nil
	}
}

// job is a started container: its report once it ended.
type job struct {
	agent  pipeline.Agent
	spec   dockerlib.JobSpec
	out    string
	done   bool
	report dockerlib.JobReport
	err    error
}

// begin runs the job's activity in the background of the workflow.
func (j *job) begin(ctx pipeline.Context, owner *run, managed string, source activity.SourcePosition) {
	jctx, cancel := workflow.WithCancel(ctx.Context)

	workflow.Go(jctx, func(gctx workflow.Context) {
		defer cancel()

		report, err := owner.runContainerJob(pipeline.Context{Context: gctx}, j.agent, j.spec, managed, source)
		j.report, j.err, j.done = report, err, true
	})
}

// waitDone waits for a started container and returns its result.
func (r *run) waitDone() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		job, ok := builtins.AsPayload[*job](args[kindJob])
		if !ok {
			return nil, ErrWantJob
		}

		if workflow.Await(frame.ctx.Context, func() bool { return job.done }) != nil {
			return nil, ErrCancelled
		}

		if job.err != nil {
			if r.timedOut != "" {
				return nil, job.err
			}

			return nil, platform(spec.FailDeploy, job.err, r.st.currentStep(), nil)
		}

		return resultValue(job.report.ExitCode == 0, job.report.ExitCode, job.report.Tail, job.out), nil
	}
}

// command runs a command on the machine's host.
func (r *run) command() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		agent, machine, err := frame.agentOf(args["m"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		r.markDirty(machine.Name, command(strListOr(args["argv"])))

		var result activities.HostCommandResult

		result, err = activity.Activity(frame.ctx, agent, activity.Fn(activities.NameHostCommand, activities.HostCommand,
			activities.HostCommandRequest{Argv: strListOr(args["argv"])}),
			atSource(activitySource(positionOf(thread)), agentOptions()...)...)
		if err != nil {
			if r.timedOut != "" {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return nil, platform(spec.FailDeploy, err, r.st.currentStep(), map[string]string{wordMachine: machine.Name})
		}

		return resultValue(result.ExitCode == 0, result.ExitCode, result.Tail, ""), nil
	}
}

// fileRead reads a file of the machine.
func (r *run) fileRead() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		agent, _, err := frame.agentOf(args["m"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		path, _ := starlark.AsString(args["path"])

		var result activities.FileReadResult

		result, err = activity.Activity(frame.ctx, agent, activity.Fn(activities.NameFileRead, activities.HostFS{}.ReadFile,
			activities.FileReadRequest{Path: path, MissingOK: true}),
			atSource(activitySource(positionOf(thread)), agentOptions()...)...)
		if err != nil {
			if r.timedOut != "" {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return nil, platform(spec.FailDeploy, err, r.st.currentStep(), map[string]string{"path": path})
		}

		if result.Missing {
			return fileResult(false, "", "not_found"), nil
		}

		return fileResult(true, result.Content, ""), nil
	}
}

// filesWrite writes files on the machine.
func (r *run) filesWrite() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		agent, _, err := frame.agentOf(args["m"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		files := map[string]string{}

		if dict, ok := args["files"].(*starlark.Dict); ok {
			for _, item := range dict.Items() {
				key, _ := starlark.AsString(item[0])
				files[key], _ = starlark.AsString(item[1])
			}
		}

		_, err = activity.Activity(frame.ctx, agent, activity.Fn(activities.NameFileWrite, activities.HostFS{}.WriteFiles,
			activities.HostWriteRequest{Files: files}),
			atSource(activitySource(positionOf(thread)), agentOptions()...)...)
		if err != nil {
			if r.timedOut != "" {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return nil, platform(spec.FailDeploy, err, r.st.currentStep(), nil)
		}

		return fileResult(true, "", ""), nil
	}
}

// waitTCP waits for a port to answer from one machine to another.
func (r *run) waitTCP() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		agent, _, err := frame.agentOf(args["from"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		_, target, err := frame.agentOf(args["to"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		port, _ := builtins.Int(args["port"])
		timeout, _ := builtins.AsDuration(args["timeout"])

		var result activities.NetProbeResult

		result, err = activity.Activity(
			frame.ctx,
			agent,
			activity.Fn(activities.NameNetProbe, activities.NetProbe, activities.NetProbeRequest{
				Targets:     []activities.NetTarget{{Machine: target.Name, Address: target.IP, Port: port, Critical: true}},
				DialTimeout: netProbeDial, Window: min(timeout, netProbeWindow),
			}),
			atSource(activitySource(positionOf(thread)),
				activity.WithGuarantee(activity.AtMostOnce),
				activity.WithTimeout(timeout+probeTimeout),
			)...,
		)
		if err != nil {
			if r.timedOut != "" {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return resultValue(false, 0, err.Error(), ""), nil
		}

		ok := len(result.Pairs) > 0 && result.Pairs[0].Outcome == activities.NetOK

		return resultValue(ok, 0, "", ""), nil
	}
}

// waitReady waits for a service's readiness: the platform's deploy had
// every service ready before the run, so the answer is immediate.
func (r *run) waitReady() builtins.Impl {
	return func(_ *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		service, _ := starlark.AsString(args[kindService])
		if r.serviceOf(service) == nil {
			return nil, fmt.Errorf("%w: %q", ErrUnknownService, service)
		}

		return resultValue(true, 0, "", ""), nil
	}
}

// waitUntil waits until a metric's condition is true (a sample above
// zero), polling Victoria; without Victoria the wait is refused.
func (r *run) waitUntil() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		if r.metrics == "" {
			return nil, platform(spec.FailMetrics, ErrNoVictoria, r.st.currentStep(), nil)
		}

		query := sourceOf(args["condition"])
		timeout, _ := builtins.AsDuration(args["timeout"])

		deadline := workflow.Now(frame.ctx.Context).Add(timeout)
		for {
			if value, ok := r.metric(frame.ctx, query); ok && value > 0 {
				return resultValue(true, 0, "", ""), nil
			}

			if !workflow.Now(frame.ctx.Context).Before(deadline) {
				return resultValue(false, 0, "timeout", ""), nil
			}

			if err := workflow.Sleep(frame.ctx.Context, untilInterval); err != nil {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}
		}
	}
}

// probe is a network probe from one machine to another.
func (r *run) probe() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		agent, _, err := frame.agentOf(args["from"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		_, target, err := frame.agentOf(args["to"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		var result activities.NetProbeResult

		result, err = activity.Activity(
			frame.ctx,
			agent,
			activity.Fn(activities.NameNetProbe, activities.NetProbe, activities.NetProbeRequest{
				Targets: []activities.NetTarget{
					{Machine: target.Name, Address: target.IP, Port: probePort},
				}, DialTimeout: netProbeDial, Window: netProbeWindow,
			}),
			atSource(activitySource(positionOf(thread)),
				activity.WithGuarantee(activity.AtMostOnce),
				activity.WithTimeout(netProbeTimeout),
			)...,
		)
		if err != nil {
			if r.timedOut != "" {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return nil, platform(spec.FailDeploy, err, r.st.currentStep(), nil)
		}

		fields := starlark.StringDict{"ok": starlark.False, "latency_ms": starlark.MakeInt(0)}
		if len(result.Pairs) > 0 {
			fields["ok"] = starlark.Bool(result.Pairs[0].Outcome == activities.NetOK)
			fields["latency_ms"] = starlark.Float(result.Pairs[0].LatencyMs)
		}

		return builtins.NewObject(abi.TProbe, "", fields, nil, nil, positionOf(thread)), nil
	}
}

// sleep is a workflow timer.
func (r *run) sleep() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)
		d, _ := builtins.AsDuration(args["d"])

		if err := workflow.Sleep(frame.ctx.Context, d); err != nil {
			return starlark.None, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		return starlark.None, nil
	}
}

// parallel runs functions concurrently, each on a thread of its own, and
// returns their results in order.
func (r *run) parallel() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		list, ok := args["fns"].(*starlark.List)
		if !ok {
			return nil, ErrWantList
		}

		results := make([]starlark.Value, list.Len())
		errs := make([]error, list.Len())
		group := workflow.NewWaitGroup(frame.ctx.Context)

		for i := range list.Len() {
			group.Add(1)

			workflow.Go(frame.ctx.Context, func(gctx workflow.Context) {
				defer group.Done()

				child := &starlark.Thread{Name: fmt.Sprintf("parallel-%d", i)}
				child.SetLocal(frameKey, &threadFrame{run: r, ctx: pipeline.Context{Context: gctx}})

				results[i], errs[i] = starlark.Call(child, list.Index(i), nil, nil)
			})
		}

		group.Wait(frame.ctx.Context)

		for i, err := range errs {
			if err != nil {
				return nil, fmt.Errorf("parallel: fn %d: %w", i, err)
			}
		}

		return starlark.NewList(results), nil
	}
}

// record stores one batch of measure values as the run's rows.
func (r *run) record() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		values := map[string]float64{}

		if dict, ok := args["values"].(*starlark.Dict); ok {
			for _, item := range dict.Items() {
				if measure, isMeasure := builtins.AsObject(item[0], abi.TMeasure); isMeasure {
					if n, isNumber := builtins.Number(item[1]); isNumber {
						values[measure.Key()] = n
					}
				}
			}
		}

		labels := map[string]string{}

		if dict, ok := args["labels"].(*starlark.Dict); ok {
			for _, item := range dict.Items() {
				key, _ := starlark.AsString(item[0])
				labels[key] = decl.Text(item[1])
			}
		}

		step := r.st.currentStep()
		r.st.record(values, labels)
		events.Emit(
			frameOf(thread).ctx,
			MeasureRecorded,
			events.Payload{wordStep: step, "values": values, "labels": labels},
		)

		return starlark.None, nil
	}
}

// save stores a run file as an artifact.
func (r *run) save() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		file, ok := builtins.AsObject(args["file"], abi.TFile)
		if !ok {
			return nil, ErrWantFile
		}

		key := file.Key()

		content, err := savedText(thread, args["content"])
		if err != nil {
			return nil, fmt.Errorf("ctx.save %s: %w", key, err)
		}

		name := "file-" + key
		handle := pipeline.NewArtifact(frame.ctx, name, artifact.FromBytes([]byte(content)))
		ref := spec.FileRef{Key: key, Name: name, SHA256: fileDigest(content), Size: int64(len(content))}
		r.st.save(ref, handle)
		events.Emit(frame.ctx, FileSaved, events.Payload{wordKey: key, "size": ref.Size})

		return starlark.None, nil
	}
}

// errSavedText is a value the language's json.encode could not encode.
var errSavedText = errors.New("the content could not be encoded")

// savedText is a saved file's content: a string as it is, any other value
// canonical JSON through the language's own json.encode — sorted keys,
// null for None, true and false for the booleans — the form the report
// readers and the checks parse. A Starlark text (True, None, single
// quotes) is not JSON and never reaches a reader.
func savedText(thread *starlark.Thread, value starlark.Value) (string, error) {
	if text, ok := starlark.AsString(value); ok {
		return text, nil
	}

	encoder, err := starlarkjson.Module.Attr("encode")
	if err != nil {
		return "", fmt.Errorf("%w: %w", errSavedText, err)
	}

	encoded, err := starlark.Call(thread, encoder, starlark.Tuple{value}, nil)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errSavedText, err)
	}

	text, ok := starlark.AsString(encoded)
	if !ok {
		return "", fmt.Errorf("%w: json.encode answered a %s", errSavedText, encoded.Type())
	}

	return text, nil
}

// fileDigest is the sha256 of a saved file's bytes, as the run's result
// names it: a reader checks the file it fetched is the file the run saved.
func fileDigest(content string) string {
	sum := sha256.Sum256([]byte(content))

	return hex.EncodeToString(sum[:])
}

// fail ends the run with the declared failure; a cause (a container's
// result) makes it a tool failure.
func (r *run) fail() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		declared, ok := builtins.AsObject(args["failure"], abi.TFailure)
		if !ok {
			return nil, ErrWantFailure
		}

		params := map[string]string{}

		if dict, isDict := args["params"].(*starlark.Dict); isDict {
			for _, item := range dict.Items() {
				key, _ := starlark.AsString(item[0])
				params[key] = decl.Text(item[1])
			}
		}

		typ := spec.FailureTest
		cause := (*spec.Cause)(nil)

		if result, isResult := builtins.AsObject(args["cause"], abi.TResult); isResult {
			typ = spec.FailureTool
			code, _ := builtins.Int(result.Field("exit_code"))
			tail, _ := starlark.AsString(result.Field("stderr_tail"))
			cause = &spec.Cause{ExitCode: code, StderrTail: tail}
		}

		key := declared.Key()
		pos := position(positionOf(thread))
		r.failure = &FailureError{Failure: &spec.Failure{
			Type: typ, Key: key, Params: params, Step: r.st.currentStep(), Position: pos, Cause: cause,
			Error: "failed with " + key,
		}}
		events.Emit(
			frameOf(thread).ctx,
			RunFailed,
			events.Payload{"type": typ, wordKey: key, "params": params, wordStep: r.st.currentStep()},
		)
		thread.Cancel("fail: " + key)

		return starlark.None, nil
	}
}

// log writes a package's log line through the workflow logger (replay-safe).
func (r *run) log(level string) builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		message, _ := starlark.AsString(args["msg"])

		fields := []any{
			"level",
			level,
			wordStep,
			r.st.currentStep(),
			"starlark",
			position(positionOf(thread)).String(),
		}

		if dict, ok := args["fields"].(*starlark.Dict); ok {
			for _, item := range dict.Items() {
				key, _ := starlark.AsString(item[0])
				fields = append(fields, key, decl.Text(item[1]))
			}
		}

		logger := frameOf(thread).ctx.Logger()

		switch level {
		case "debug":
			logger.Debug(message, fields...)
		case "info":
			logger.Info(message, fields...)
		case "warn":
			logger.Warn(message, fields...)
		default:
			logger.Error(message, fields...)
		}

		return starlark.None, nil
	}
}

// snapshot takes a machine's network state into an artifact.
func (r *run) snapshot() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		agent, machine, err := frame.agentOf(args["m"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		_, err = activity.Activity(
			frame.ctx,
			agent,
			activity.Fn(activities.NameNetSnapshot, activities.NetSnapshot, activities.NetSnapshotRequest{
				Label: "snapshot-" + machine.Name, Machine: machine.Name,
			}),
			atSource(activitySource(positionOf(thread)), activity.WithTimeout(snapshotTimeout))...,
		)
		if err != nil {
			frame.ctx.Logger().Warn("snapshot did not run", wordMachine, machine.Name, wordError, err)
		}

		return starlark.None, nil
	}
}

// pause waits for the continue signal, bounded by the pause timeout; a
// pause past it is a timeout failure at the open step.
func (r *run) pause() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)
		reason, _ := starlark.AsString(args["reason"])
		events.Emit(frame.ctx, RunPaused, events.Payload{"reason": reason, wordStep: r.st.currentStep()})

		// The operator's time is not the step's: the clock waits with the run.
		r.stepClockStop()

		channel := workflow.GetSignalChannel(frame.ctx.Context, continueSignal)
		received := false

		workflow.Go(frame.ctx.Context, func(gctx workflow.Context) {
			channel.Receive(gctx, nil)

			received = true
		})

		waited := func() bool { return received }
		if _, err := workflow.AwaitWithTimeout(frame.ctx.Context, r.in.Limits.PauseTimeout(), waited); err != nil {
			r.failure = &FailureError{
				Failure: failure(spec.FailureTimeout, spec.FailPauseTimeout, ErrPauseTimeout, nil, r.st.currentStep()),
			}

			thread.Cancel("pause timeout")

			return starlark.None, r.failure
		}

		r.resumeStep(frame, r.st.currentStep())

		events.Emit(frame.ctx, RunContinued, events.Payload{wordStep: r.st.currentStep()})

		return starlark.None, nil
	}
}

func activitySource(pos abi.Position) activity.SourcePosition {
	return activity.SourcePosition{File: pos.File, Line: pos.Line, Column: pos.Col}
}

func atSource(source activity.SourcePosition, opts ...activity.Option) []activity.Option {
	if !source.Valid() {
		return opts
	}

	return append(opts, activity.WithSourcePosition(source))
}

// agentOptions are the options of a container, command or file activity on
// a machine's agent.
func agentOptions() []activity.Option {
	return []activity.Option{activity.WithTimeout(containerTimeout), activity.WithHeartbeat(time.Minute)}
}

// resultValue is a container or command result.
func resultValue(ok bool, code int, tail, out string) *builtins.Object {
	return builtins.NewObject(abi.TResult, "", starlark.StringDict{
		"ok": starlark.Bool(
			ok,
		), "exit_code": starlark.MakeInt(code), "stderr_tail": starlark.String(tail), "out": starlark.String(out),
	}, nil, nil, abi.Position{})
}

// fileResult is a file operation's result.
func fileResult(ok bool, text, errMessage string) *builtins.Object {
	return builtins.NewObject(abi.TFileResult, "", starlark.StringDict{
		"ok": starlark.Bool(ok), "text": starlark.String(text), wordError: starlark.String(errMessage),
	}, nil, nil, abi.Position{})
}

// resumeStep restarts the open step after a pause: the clock with what was
// left of its limit (a step without a limit stays unbounded), the progress
// polling from now on.
func (r *run) resumeStep(frame *threadFrame, key string) {
	if r.stepRemaining > 0 {
		r.armLimit(frame, key, r.stepRemaining)
	}

	if r.stepObject != nil {
		r.armProgress(frame, r.stepObject, key)
	}
}

// stepFinished emits the milestone of the step the state just closed.
func (r *run) stepFinished(ctx pipeline.Context) {
	if closed := r.st.takeClosed(); closed != nil {
		events.Emit(ctx, StepFinished, stepPayload(*closed))
	}
}

// callerFrame is the frame below positionOf's own: the Starlark caller.
const callerFrame = 2

// positionOf is the Starlark place of the primitive's caller as a failure
// shows it: the file under its place in the closure, the package and the
// exact version it came from (records and diagnostics name the bare file).
func positionOf(thread *starlark.Thread) abi.Position {
	if thread.CallStackDepth() < callerFrame {
		return abi.Position{}
	}

	at := thread.CallFrame(1).Pos

	return abi.Position{File: at.Filename(), Line: int(at.Line), Col: int(at.Col)}
}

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
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/jsonomit"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Timeouts of the ctx primitives' activities.
const (
	containerTimeout = 24 * time.Hour
	commandTimeout   = 30 * time.Minute
	filesTimeout     = 5 * time.Minute
	probeTimeout     = 2 * time.Minute
)

// frameKey is the thread local holding the frame a primitive runs in.
const frameKey = "packrun.frame"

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
		abi.ModCtx + ".ctx.collector":   r.collector(),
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

// sourceOf is a source's expression ("" when none).
func sourceOf(value starlark.Value) string {
	if source, ok := builtins.AsObject(value, abi.TSource); ok {
		if expr, isSource := builtins.AsPayload[*abi.Source](source); isSource {
			return expr.Expr
		}
	}

	return ""
}

// awaitCeiling bounds a metric wait from above (a day: the longest a step's
// job runs).
const awaitCeiling = 24 * time.Hour

// longSilence is how long an activity that runs for as long as its work does
// — a step's container, a wait on a metric, a stretch of steal — may fall
// silent before the engine gives it up. An agent reconnects to the door for
// about a hundred seconds when Graphene restarts; with a minute the engine
// took the reconnection for a dead worker and retried a load of sixteen
// minutes from its start. A short activity keeps its minute: its retry costs
// little and comes sooner.
const longSilence = 5 * time.Minute

// threshold is the value a metric wait's condition is measured against.
func threshold(value float64) *float64 { return &value }

// awaitMetric waits, in one activity, until a metric's value breaks its
// bound (above Above, below Below) and has done so for Hold, or for Limit to
// pass (zero: until the wait is canceled). The waiting writes nothing to the
// run's history: the activity asks Victoria itself. False is a wait that was
// canceled or failed.
func (r *run) awaitMetric(
	ctx workflow.Context, query string, above, below *float64, hold, limit time.Duration,
) (activities.MetricAwaitResult, bool) {
	if query == "" {
		return activities.MetricAwaitResult{}, false
	}

	options := runQueue(pipeline.Context{Context: ctx}, awaitCeiling)
	options.HeartbeatTimeout = longSilence

	var result activities.MetricAwaitResult

	request := activities.MetricAwaitRequest{
		URL: r.metrics, Query: query, Labels: r.runLabels(), Above: above, Below: below,
		Hold: hold, Interval: r.in.Limits.ProgressInterval(), Limit: limit,
	}

	err := workflow.ExecuteActivity(
		workflow.WithActivityOptions(ctx, options), activities.NameMetricAwait, request,
	).Get(ctx, &result)
	if err != nil {
		return activities.MetricAwaitResult{}, false
	}

	return result, true
}

// runLabels scope a query to this run: the labels every series of the run carries.
// The labels every series of a run carries, by the resource attributes of
// its containers: the names the run's metric queries select by (§14.1).
// Victoria keeps an attribute's name as it is, so they are the query's
// own and not the dotted form.
const (
	labelRunID   = spec.LabelRunID
	labelTenant  = spec.LabelTenant
	labelMachine = "stroppy_machine"
	labelStep    = "stroppy_step"
)

func (r *run) runLabels() map[string]string {
	labels := make(map[string]string, len(r.in.Observability.Labels)+1)
	for key, value := range r.in.Observability.Labels {
		labels[key] = value
	}

	labels[labelRunID] = r.in.RunID

	return labels
}

// container runs a container to its end on the machine; the exit code is data.
func (r *run) container() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		set, err := r.openWindows(thread, frame, args)
		if err != nil {
			return nil, err
		}

		defer set.close(frame.ctx)

		agent, machine, err := frame.agentOf(args["m"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		jobspec, out, err := r.jobSpec(thread, agent, machine, args)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		r.markDirty(machine.Name, command(jobspec.Config.Cmd))

		// The container runs in the action's own context: a limit that runs
		// out cancels it, and the agent removes the container.
		if err := r.pull(set.action, agent, jobspec.Config.Image, machine.Name); err != nil {
			return nil, err
		}

		var report dockerlib.JobReport

		managed, _ := starlark.AsString(args["managed_ydb"])

		report, err = r.runContainerJob(set.action, agent, jobspec, managed, activitySource(positionOf(thread)))
		if err != nil {
			if r.timedOut != "" {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return nil, platform(spec.FailDeploy, err, r.st.currentStep(), map[string]string{wordMachine: machine.Name})
		}

		return resultValue(report.ExitCode == 0, report.ExitCode, report.Tail, report.Stdout, out), nil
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

	// A container of this primitive runs on the host network: unless the run
	// names a collector of its own, its telemetry goes to the executor's
	// intake by the loopback.
	if r.in.Observability.OTLPEndpoint == "" {
		telemetry, err := r.collectorOf(frameOf(thread).ctx, agent)
		if err != nil {
			return dockerlib.JobSpec{}, "", err
		}

		cfg.Env = append(cfg.Env, telemetry.env()...)
	}

	output, _ := starlark.AsString(args["out"])

	mounts, out, err := containerFiles(frameOf(thread).ctx, agent, name, args["files"], output)
	if err != nil {
		return dockerlib.JobSpec{}, "", err
	}

	host.Mounts = mounts

	member, err := decl.TLSOf(args["tls"])
	if err != nil {
		return dockerlib.JobSpec{}, "", err
	}

	certs, err := r.stageTLS(frameOf(thread).ctx, name, machine.Name, r.boundMachine(machine.Name), member, host.Mounts)
	if err != nil {
		return dockerlib.JobSpec{}, "", err
	}

	host.Mounts = append(host.Mounts, certs...)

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
// and the collector's address when the run names one.
func (r *run) identityEnv(step, machine string) []string {
	attrs := []string{
		labelRunID + "=" + r.in.RunID, labelTenant + "=" + r.in.Tenant,
		labelMachine + "=" + machine, labelStep + "=" + step,
	}

	telemetry := collector{endpoint: r.in.Observability.OTLPEndpoint}.env()
	lines := make([]string, 0, 1+len(telemetry))
	lines = append(lines, "OTEL_RESOURCE_ATTRIBUTES="+joinAttrs(attrs))

	return append(lines, telemetry...)
}

// collector is where a container of the run sends its telemetry over OTLP:
// an HTTP URL. It is an address and never a credential: a run's containers
// and packages belong to the tenant, so what they get is the executor's
// intake, which keeps the credential of the door on its own side.
type collector struct {
	endpoint string
}

// env is the collector as a container that reads the standard OpenTelemetry
// environment gets it; nothing without an endpoint.
func (c collector) env() []string {
	if c.endpoint == "" {
		return nil
	}

	return []string{"OTEL_EXPORTER_OTLP_ENDPOINT=" + c.endpoint}
}

// collectorOf is the collector a container on the agent's machine reaches.
// The run's input names one: it is that. Else the executor's local intake,
// asked of the executor once in the run: a container never learns the door
// or a token, the intake stamps the run and forwards under the executor's
// own credential.
func (r *run) collectorOf(ctx pipeline.Context, agent pipeline.Agent) (collector, error) {
	if endpoint := r.in.Observability.OTLPEndpoint; endpoint != "" {
		return collector{endpoint: endpoint}, nil
	}

	if found, ok := r.collectors[agent.AgentId()]; ok {
		return found, nil
	}

	intake := activity.Fn(activities.NameCollector, activities.Collector, activities.CollectorRequest{})

	found, err := activity.Activity(ctx, agent, intake, agentOptions()...)
	if err != nil {
		return collector{}, fmt.Errorf("%w: %w", ErrActivity, err)
	}

	got := collector{}
	if found.Loopback != "" {
		got.endpoint = "http://" + found.Loopback
	}

	r.collectors[agent.AgentId()] = got

	return got, nil
}

// collector is the primitive: a package reads the collector of a machine to
// give it to a tool that takes it from a config file (stroppy does).
func (r *run) collector() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		agent, _, err := frame.agentOf(args["m"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		found, err := r.collectorOf(frame.ctx, agent)
		if err != nil {
			return nil, platform(spec.FailDeploy, err, r.st.currentStep(), nil)
		}

		return builtins.NewObject(abi.TCollector, "", starlark.StringDict{
			wordEndpoint: starlark.String(found.endpoint),
		}, nil, nil, abi.Position{}), nil
	}
}

// wordEndpoint is the attribute of the collector object.
const wordEndpoint = "endpoint"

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

		// The job's windows open with it and close when it ends.
		set, err := r.openWindows(thread, frame, args)
		if err != nil {
			return nil, err
		}

		// The job runs in the action's own context: a limit that runs out
		// cancels it, and the agent removes the container.
		job.begin(set.action, r, set, managed, activitySource(positionOf(thread)))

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

// begin runs the job's activity in the background of the workflow; its
// windows close when it ends.
func (j *job) begin(ctx pipeline.Context, owner *run, set *windows, managed string, source activity.SourcePosition) {
	jctx, cancel := workflow.WithCancel(ctx.Context)

	workflow.Go(jctx, func(gctx workflow.Context) {
		defer cancel()

		inner := pipeline.Context{Context: gctx}

		report, err := owner.runContainerJob(inner, j.agent, j.spec, managed, source)
		set.close(inner)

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

		return resultValue(job.report.ExitCode == 0, job.report.ExitCode, job.report.Tail, job.report.Stdout, job.out), nil
	}
}

// command runs a command on the machine's host.
func (r *run) command() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		set, err := r.openWindows(thread, frame, args)
		if err != nil {
			return nil, err
		}

		defer set.close(frame.ctx)

		agent, machine, err := frame.agentOf(args["m"])
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
		}

		r.markDirty(machine.Name, command(strListOr(args["argv"])))

		var result activities.HostCommandResult

		result, err = activity.Activity(set.action, agent, activity.Fn(activities.NameHostCommand, activities.HostCommand,
			activities.HostCommandRequest{Argv: strListOr(args["argv"])}),
			atSource(activitySource(positionOf(thread)), agentOptions()...)...)
		if err != nil {
			if r.timedOut != "" {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return nil, platform(spec.FailDeploy, err, r.st.currentStep(), map[string]string{wordMachine: machine.Name})
		}

		return resultValue(result.ExitCode == 0, result.ExitCode, result.Tail, "", ""), nil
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

		// The members the run omits go on the machine: a path that is not
		// one of the package's is a package error, never a silent read.
		omit := strListOr(args["omit"])
		if err := jsonomit.Check(omit); err != nil {
			return nil, fmt.Errorf("ctx.file.read %s: %w", path, err)
		}

		var result activities.FileReadResult

		result, err = activity.Activity(frame.ctx, agent, activity.Fn(activities.NameFileRead, activities.HostFS{}.ReadFile,
			activities.FileReadRequest{Path: path, Omit: omit, MissingOK: true}),
			atSource(activitySource(positionOf(thread)), agentOptions()...)...)
		if err != nil {
			if r.timedOut != "" {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return nil, platform(spec.FailDeploy, err, r.st.currentStep(), map[string]string{"path": path})
		}

		switch {
		case result.Missing:
			return fileResult(false, "", fileNotFound), nil
		case result.TooLarge:
			return fileResult(false, "", fileTooLarge), nil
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

		write := activities.HostWriteRequest{Files: files}
		if size := activities.PayloadSize(write); size > spec.MaxPayloadBytes {
			return nil, tooLarge(wordFiles, size, r.st.currentStep())
		}

		writeFiles := activity.Fn(activities.NameFileWrite, activities.HostFS{}.WriteFiles, write)

		_, err = activity.Activity(frame.ctx, agent, writeFiles,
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

			return resultValue(false, 0, err.Error(), "", ""), nil
		}

		ok := len(result.Pairs) > 0 && result.Pairs[0].Outcome == activities.NetOK

		return resultValue(ok, 0, "", "", ""), nil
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

		return resultValue(true, 0, "", "", ""), nil
	}
}

// waitUntil waits until a metric's condition is true (a sample above zero)
// or the timeout passes; without Victoria the wait is refused. The wait is
// one activity that asks Victoria itself.
func (r *run) waitUntil() builtins.Impl {
	return func(thread *starlark.Thread, args map[string]starlark.Value) (starlark.Value, error) {
		frame := frameOf(thread)

		if r.metrics == "" {
			return nil, platform(spec.FailMetrics, ErrNoVictoria, r.st.currentStep(), nil)
		}

		timeout, _ := builtins.AsDuration(args["timeout"])
		source := sourceOf(args["condition"])
		result, waited := r.awaitMetric(frame.ctx.Context, source, threshold(0), nil, 0, timeout)

		if !waited {
			if err := frame.ctx.Err(); err != nil {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			return nil, fmt.Errorf("%w: metric wait failed", ErrActivity)
		}

		if !result.Held {
			return resultValue(false, 0, "timeout", "", ""), nil
		}

		return resultValue(true, 0, "", "", ""), nil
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

		set, err := r.openWindows(thread, frame, args)
		if err != nil {
			return nil, err
		}

		defer set.close(frame.ctx)

		d, _ := builtins.AsDuration(args["d"])

		// The timer is the action's own: a limit that runs out ends it.
		if err := workflow.Sleep(set.action.Context, d); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrActivity, err)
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

		runName, _ := starlark.AsString(args["run"])
		step := r.st.currentStep()
		r.st.record(values, labels, runName)
		events.Emit(
			frameOf(thread).ctx,
			MeasureRecorded,
			events.Payload{wordStep: step, wordRun: runName, "values": values, "labels": labels},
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

		// A file belongs to the latest window, as a record does: a step
		// that runs several times keeps a file per run.
		window := r.st.latest()

		part := key
		if window.Name != "" {
			part += "-" + window.Name
		}

		name := spec.ArtifactName(r.in.RunID, part)

		stored, err := r.storedFile(thread, frame, args, name)
		if err != nil {
			return nil, fmt.Errorf("ctx.save %s: %w", key, err)
		}

		ref := spec.FileRef{
			Key: key, Run: window.Name, Name: name, SHA256: stored.digest.SHA256, Size: stored.digest.Size,
		}
		r.st.save(ref, stored.handle)
		events.Emit(frame.ctx, FileSaved, events.Payload{wordKey: key, wordRun: window.Name, "size": ref.Size})

		return starlark.None, nil
	}
}

// errSaveSource is a ctx.save that named neither content nor a machine's file.
var errSaveSource = errors.New("content, or a machine and a path")

// wordPath names the path of a file on a machine in arguments and failures.
const wordPath = "path"

// stored is a saved file's artifact record and what the result names of it.
type stored struct {
	handle pipeline.Resource[pipeline.ArtifactState]
	digest activities.FileDigestResult
}

// storedFile is a saved file: the content the run gives, or a file of a
// machine, which leaves the machine as it is, whatever its size — the run
// only learns its digest. The record is the run's, not the step's: its
// upload and declare go on under the run's own context. Under the step's
// they were canceled the moment run() returned, usually before the upload
// ended, and the file never reached the stand.
func (r *run) storedFile(
	thread *starlark.Thread, frame *threadFrame, args map[string]starlark.Value, name string,
) (stored, error) {
	if content := args["content"]; content != nil && !builtins.IsNone(content) {
		return r.storedContent(thread, content, name)
	}

	return r.storedMachineFile(thread, frame, args, name)
}

// storedContent is the record of content the run gives.
func (r *run) storedContent(thread *starlark.Thread, content starlark.Value, name string) (stored, error) {
	text, err := savedText(thread, content)
	if err != nil {
		return stored{}, err
	}

	// The bytes are an activity's argument: what the engine cannot carry
	// is refused here, or the upload would be retried without end.
	if size := activities.PayloadSize([]byte(text)); size > spec.MaxPayloadBytes {
		return stored{}, tooLarge(wordSavedFile, size, r.st.currentStep())
	}

	return stored{
		handle: pipeline.NewArtifact(r.ctx, name, artifact.FromBytes([]byte(text))),
		digest: activities.FileDigestResult{SHA256: fileDigest(text), Size: int64(len(text))},
	}, nil
}

// storedMachineFile is the record of a machine's file: the machine measures
// it, then uploads it itself.
func (r *run) storedMachineFile(
	thread *starlark.Thread, frame *threadFrame, args map[string]starlark.Value, name string,
) (stored, error) {
	path, _ := starlark.AsString(args[wordPath])
	if builtins.IsNone(args["m"]) || path == "" {
		return stored{}, errSaveSource
	}

	agent, _, err := frame.agentOf(args["m"])
	if err != nil {
		return stored{}, err
	}

	digest, err := activity.Activity(
		frame.ctx, agent,
		activity.Fn(activities.NameFileDigest, activities.HostFS{}.Digest, activities.FileDigestRequest{Path: path}),
		atSource(activitySource(positionOf(thread)))...,
	)
	if err != nil {
		return stored{}, platform(spec.FailDeploy, err, r.st.currentStep(), map[string]string{wordPath: path})
	}

	return stored{handle: pipeline.NewArtifact(r.ctx, name, artifact.FromAgentFile(agent, path)), digest: digest}, nil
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

func activitySource(pos abi.Position) activity.SourcePosition {
	return activity.SourcePosition{File: pos.File, Line: pos.Line, Column: pos.Col}
}

func atSource(source activity.SourcePosition, opts ...activity.Option) []activity.Option {
	if !source.Valid() {
		return opts
	}

	return append(opts, activity.WithSourcePosition(source))
}

// agentOptions are the options of a container or command activity on a
// machine's agent: as long as the container's own limit, silent no longer
// than an agent's reconnection.
func agentOptions() []activity.Option {
	return []activity.Option{activity.WithTimeout(containerTimeout), activity.WithHeartbeat(longSilence)}
}

// resultValue is a container or command result: a command has no stdout.
func resultValue(ok bool, code int, tail, stdout, out string) *builtins.Object {
	return builtins.NewObject(abi.TResult, "", starlark.StringDict{
		"ok": starlark.Bool(ok), "exit_code": starlark.MakeInt(code), "stderr_tail": starlark.String(tail),
		"stdout": starlark.String(stdout), "out": starlark.String(out),
	}, nil, nil, abi.Position{})
}

// fileResult is a file operation's result.
func fileResult(ok bool, text, errMessage string) *builtins.Object {
	return builtins.NewObject(abi.TFileResult, "", starlark.StringDict{
		"ok": starlark.Bool(ok), "text": starlark.String(text), wordError: starlark.String(errMessage),
	}, nil, nil, abi.Position{})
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

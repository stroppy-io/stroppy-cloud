package packrun

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	dockermount "github.com/docker/docker/api/types/mount"
	"github.com/docker/go-units"
	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.starlark.net/starlark"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/provision"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/topo"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Timeouts of the deploy activities.
const (
	diskPrepTimeout      = 15 * time.Minute
	dockerInstallTimeout = 15 * time.Minute
	pullImageTimeout     = 30 * time.Minute
	readyTimeout         = 15 * time.Minute
	writeTimeout         = 2 * time.Minute
)

// diskPrepAttempts is how many times a machine that went silent while it
// prepared its disks is asked again; the script guards what is already done.
const diskPrepAttempts = 3

// besideThePulls is what a machine's preparation runs at once: the pulls
// and the measurement.
const besideThePulls = 2

// filesDir is the agent's workspace directory the containers' files are
// written under (bind-mounted into them).
const filesDir = "containers"

// scrapeEvery is the containers' own metrics scrape step.
const scrapeEvery = 10 * time.Second

// probePort is the port a net.probe dials when the to declares no service.
const probePort = 22

// prepareDisks targets only the agents provision created, never attached stand agents.
func prepareDisks(ctx pipeline.Context, infra provision.Infra, steps []spec.HostPrep) error {
	for i, step := range steps {
		machine := infra.Machines[step.Machine]
		req := activities.HostPrepRequest{Kind: step.Kind, Content: step.Content, Index: i}

		_, err := activity.Activity(ctx, machine.Agent, activity.Fn(activities.NameHostPrep, activities.HostPrep, req),
			activity.WithTimeout(diskPrepTimeout), activity.WithHeartbeat(time.Minute),
			activity.WithMaxAttempts(diskPrepAttempts))
		if err != nil {
			return platform(spec.FailProvision, err, "", map[string]string{wordMachine: step.Machine})
		}
	}

	return nil
}

// prepareMachines ensures Docker on every machine that runs a container,
// pulls their images and writes the containers' files, in parallel.
func (r *run) prepareMachines(ctx pipeline.Context) error {
	images := map[string][]string{}

	for _, svc := range r.bound.Stand.Services {
		for _, machine := range r.machinesOf(svc.On) {
			images[machine.Name] = append(images[machine.Name], svc.Image)
		}
	}

	for _, job := range r.bound.Stand.Jobs {
		for _, machine := range r.machinesOf(job.On) {
			images[machine.Name] = append(images[machine.Name], job.Image)
		}
	}

	names := make([]string, 0, len(images))
	fns := make([]func(pipeline.Context) error, 0, len(images))

	// Docker on every machine: a test may run a container anywhere; the
	// services' images are pulled where they run. Every machine reports
	// its host through the platform's node exporter.
	for _, machine := range r.bound.All {
		pulls := distinct(append(images[machine.Name], spec.NodeExporterImage))

		names = append(names, machine.Name)
		fns = append(fns, func(gctx pipeline.Context) error {
			agent := r.agentOfMachine(machine.Name)

			installed, err := activity.Activity(gctx, agent, dockerlib.Install(),
				activity.WithTimeout(dockerInstallTimeout), activity.WithHeartbeat(time.Minute))
			if err != nil {
				_ = installed

				return platform(spec.FailDocker, err, "", map[string]string{wordMachine: machine.Name})
			}

			// The measurement runs beside the pulls: the run is longer only
			// when measuring takes more than pulling.
			var pullErr error

			group := workflow.NewWaitGroup(gctx.Context)
			group.Add(besideThePulls)

			workflow.Go(gctx.Context, func(c workflow.Context) {
				defer group.Done()

				pullErr = r.pullAll(pipeline.Context{Context: c}, agent, pulls, machine.Name)
			})
			workflow.Go(gctx.Context, func(c workflow.Context) {
				defer group.Done()

				r.measure(pipeline.Context{Context: c}, machine)
			})

			group.Wait(gctx.Context)

			if pullErr != nil {
				return pullErr
			}

			return r.startNodeExporter(gctx, agent, machine)
		})
	}

	if err := parallel(ctx, names, fns); err != nil {
		return failureOf(err, spec.FailDeploy)
	}

	return nil
}

// pullAll pulls a machine's images in order.
func (r *run) pullAll(ctx pipeline.Context, agent pipeline.Agent, images []string, machine string) error {
	for _, image := range images {
		if _, err := activity.Activity(ctx, agent, activity.Fn(activities.NamePullImage, activities.PullImage,
			activities.PullImageRequest{Image: image, RegistrySecret: r.in.Provider.RegistrySecret}),
			activity.WithTimeout(pullImageTimeout), activity.WithHeartbeat(time.Minute)); err != nil {
			return platform(spec.FailPull, err, "", map[string]string{wordMachine: machine, "image": image})
		}
	}

	return nil
}

// distinct is a list without repeats, in order.
func distinct(values []string) []string {
	out := make([]string, 0, len(values))

	for _, value := range values {
		if !slices.Contains(out, value) {
			out = append(out, value)
		}
	}

	return out
}

// node is a service or a job in the `after` graph.
type node struct {
	key  string
	kind string // service | job
	deps []string
}

func (n node) NodeName() string   { return n.key }
func (n node) NodeDeps() []string { return n.deps }

// containers starts the services and runs the jobs layer by layer of
// their `after` order; every service is ready before the layer ends.
func (r *run) containers(ctx pipeline.Context) error {
	nodes := make([]node, 0, len(r.bound.Stand.Services)+len(r.bound.Stand.Jobs))
	for _, svc := range r.bound.Stand.Services {
		nodes = append(nodes, node{key: svc.Key, kind: kindService, deps: afterOf(svc.After)})
	}

	for _, job := range r.bound.Stand.Jobs {
		nodes = append(nodes, node{key: job.Key, kind: kindJob, deps: afterOf(job.After)})
	}

	layers, err := topo.Layers(nodes)
	if err != nil {
		return platform(spec.FailDeploy, err, "", nil)
	}

	for _, layer := range layers {
		if err := r.layer(ctx, layer); err != nil {
			return err
		}
	}

	return nil
}

// afterOf is the keys a service or job runs after.
func afterOf(after []abi.Named) []string {
	out := make([]string, 0, len(after))

	for _, named := range after {
		out = append(out, named.Key)
	}

	return out
}

// layer starts one layer's services and jobs on their machines, in
// parallel, and waits for the services' readiness.
func (r *run) layer(ctx pipeline.Context, layer []node) error {
	var (
		names []string
		fns   []func(pipeline.Context) error
	)

	for _, node := range layer {
		switch node.kind {
		case kindService:
			svc := r.serviceOf(node.key)
			if svc == nil {
				continue
			}

			for _, machine := range r.machinesOf(svc.On) {
				names = append(names, svc.Key+"/"+machine.Name)
				fns = append(fns, func(gctx pipeline.Context) error { return r.startService(gctx, svc, machine) })
			}
		case kindJob:
			job := r.jobOf(node.key)
			if job == nil {
				continue
			}

			for _, machine := range r.machinesOf(job.On) {
				names = append(names, job.Key+"/"+machine.Name)
				fns = append(fns, func(gctx pipeline.Context) error { return r.runJobContainer(gctx, job, machine) })
			}
		}
	}

	return parallel(ctx, names, fns)
}

// serviceOf and jobOf find a declaration by key.
func (r *run) serviceOf(key string) *abi.Service {
	for _, svc := range r.bound.Stand.Services {
		if svc.Key == key {
			return svc
		}
	}

	return nil
}

func (r *run) jobOf(key string) *abi.Job {
	for _, job := range r.bound.Stand.Jobs {
		if job.Key == key {
			return job
		}
	}

	return nil
}

// containerSpec is a service's or a job's container on a machine: its
// command, environment and files evaluated for that machine, the run's
// identity in the environment, the files mounted from the workspace.
func (r *run) containerSpec(
	ctx pipeline.Context,
	thread *starlark.Thread,
	declared any,
	machine *bind.Machine,
	name string,
) (*container.Config, *container.HostConfig, error) {
	var (
		image      string
		entrypoint []string
		cmdValue   starlark.Value
		args       []string
		envValue   starlark.Value
		filesValue starlark.Value
	)

	switch definition := declared.(type) {
	case *abi.Service:
		image, cmdValue, args = definition.Image, definition.Cmd, definition.Args
		envValue, filesValue = definition.Env, definition.Files
		entrypoint = definition.Entrypoint
	case *abi.Job:
		image, cmdValue, args = definition.Image, definition.Cmd, definition.Args
		envValue, filesValue = definition.Env, definition.Files
		entrypoint = definition.Entrypoint
	}

	boundValue := decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)

	cmd, err := r.commandOf(thread, cmdValue, boundValue, args)
	if err != nil {
		return nil, nil, err
	}

	cfg := &container.Config{Image: image, Cmd: cmd, Entrypoint: slices.Clone(entrypoint)}

	host := &container.HostConfig{NetworkMode: hostNetwork}
	if err := applyContainerSettings(host, declared, machine); err != nil {
		return nil, nil, err
	}

	if err := r.fillEnv(thread, "", machine.Name, boundValue, cfg, envValue); err != nil {
		return nil, nil, err
	}

	files, err := valueForMachine(thread, filesValue, boundValue)
	if err != nil {
		return nil, nil, fmt.Errorf("files: %w", err)
	}

	host.Mounts, _, err = containerFiles(ctx, r.agentOfMachine(machine.Name), name, files, "")
	if err != nil {
		return nil, nil, err
	}

	if svc, ok := declared.(*abi.Service); ok && svc.SSHGroup != "" {
		host.Mounts, err = r.stageServiceSSH(ctx, name, machine.Name, svc, host.Mounts)
		if err != nil {
			return nil, nil, err
		}
	}

	mounts, err := r.stageTLS(ctx, name, machine.Name, machine, tlsOfDeclared(declared), host.Mounts)
	if err != nil {
		return nil, nil, err
	}

	host.Mounts = append(host.Mounts, mounts...)

	r.addServiceTelemetry(cfg, machine, declared)

	return cfg, host, nil
}

// tlsOfDeclared is a service's or job's TLS membership.
func tlsOfDeclared(declared any) abi.TLS {
	switch d := declared.(type) {
	case *abi.Service:
		return d.TLS
	case *abi.Job:
		return d.TLS
	default:
		return abi.TLS{}
	}
}

func (r *run) addServiceTelemetry(cfg *container.Config, machine *bind.Machine, declared any) {
	role := r.roleKeyOf(machine)

	attrs := []string{
		"stroppy.run_id=" + r.in.RunID,
		"stroppy.tenant=" + r.in.Tenant,
		"stroppy.machine=" + machine.Name,
		"stroppy.role=" + role,
	}
	if svc, ok := declared.(*abi.Service); ok {
		attrs = append(attrs, "stroppy.service="+svc.Key)
	}

	cfg.Env = append(cfg.Env, "OTEL_RESOURCE_ATTRIBUTES="+joinAttrs(attrs))
	if r.in.Observability.OTLPEndpoint != "" {
		cfg.Env = append(cfg.Env, "OTEL_EXPORTER_OTLP_ENDPOINT="+r.in.Observability.OTLPEndpoint)
	}
}

func (r *run) stageServiceSSH(
	ctx pipeline.Context, name, machine string, svc *abi.Service, files []dockermount.Mount,
) ([]dockermount.Mount, error) {
	mounts, err := r.sshMounts(ctx, name, machine, svc)
	if err != nil {
		return nil, err
	}

	for _, mount := range mounts {
		for _, existing := range files {
			if existing.Target == mount.Target {
				return nil, fmt.Errorf("SSH file target %q overlaps a declared file: %w", mount.Target, os.ErrInvalid)
			}
		}
	}

	return append(files, mounts...), nil
}

// commandOf is a container's command: a list, or a function of the machine
// evaluated to one, with the args appended.
func (r *run) commandOf(
	thread *starlark.Thread,
	cmdValue starlark.Value,
	machine starlark.Value,
	args []string,
) ([]string, error) {
	var cmd []string

	switch {
	case cmdValue == nil || builtins.IsNone(cmdValue):
	case isStarlarkList(cmdValue):
		cmd = strListOr(cmdValue)
	default:
		callable, isCallable := cmdValue.(starlark.Callable)
		if !isCallable {
			return nil, fmt.Errorf("%w: got %s", ErrWantCommand, cmdValue.Type())
		}

		value, err := starlark.Call(thread, callable, starlark.Tuple{machine}, nil)
		if err != nil {
			return nil, fmt.Errorf("cmd: %w", err)
		}

		cmd = strListOr(value)
	}

	return append(cmd, args...), nil
}

// isStarlarkList tells a list value from anything else.
func isStarlarkList(value starlark.Value) bool {
	_, isListValue := value.(*starlark.List)

	return isListValue
}

// roleKeyOf is a machine's role key.
func (r *run) roleKeyOf(machine *bind.Machine) string {
	if machine.Role != nil {
		return machine.Role.Key
	}

	return ""
}

// containerFiles stages read-only input files and a writable output directory
// on the container's agent. The agent returns the host paths Docker mounts.
func containerFiles(
	ctx pipeline.Context,
	agent pipeline.Agent,
	name string,
	value any,
	output string,
) ([]dockermount.Mount, string, error) {
	files, targets, err := containerInputs(name, value)
	if err != nil {
		return nil, "", err
	}

	req := activities.WriteFilesRequest{Dir: filesDir, Files: files}
	if size := activities.PayloadSize(req); size > spec.MaxPayloadBytes {
		return nil, "", tooLarge(wordContainerFiles, size, "")
	}

	if output != "" {
		if !containerPath(output) {
			return nil, "", fmt.Errorf("invalid output target %q: %w", output, os.ErrInvalid)
		}

		req.OutputDir = path.Join(name, "out")
	}

	if len(targets) == 0 && output == "" {
		return nil, "", nil
	}

	written, err := activity.Activity(ctx, agent,
		activity.Fn(activities.NameWriteFiles, activities.WriteFiles, req), activity.WithTimeout(filesTimeout))
	if err != nil {
		return nil, "", fmt.Errorf("stage container workspace: %w", err)
	}

	if len(written.Paths) != len(targets) || (output != "" && written.Output == "") {
		return nil, "", fmt.Errorf("incomplete container workspace: %w", ErrActivity)
	}

	mounts := make([]dockermount.Mount, 0, len(targets)+1)
	for i, target := range targets {
		mounts = append(mounts, dockermount.Mount{
			Type: dockermount.TypeBind, Source: written.Paths[i], Target: target, ReadOnly: true,
		})
	}

	if output != "" {
		mounts = append(mounts, dockermount.Mount{Type: dockermount.TypeBind, Source: written.Output, Target: output})
	}

	return mounts, written.Output, nil
}

func containerInputs(name string, value any) ([]activities.WorkspaceFile, []string, error) {
	var (
		files   []activities.WorkspaceFile
		targets []string
	)

	switch dict := value.(type) {
	case nil, starlark.NoneType:
	case *starlark.Dict:
		for _, item := range dict.Items() {
			target, _ := starlark.AsString(item[0])
			if !containerPath(target) {
				return nil, nil, fmt.Errorf("invalid file target %q: %w", target, os.ErrInvalid)
			}

			content, ok := starlark.AsString(item[1])
			if !ok {
				return nil, nil, fmt.Errorf("file %q needs string content: %w", target, os.ErrInvalid)
			}

			files = append(files, activities.WorkspaceFile{
				Path: path.Join(name, "files", strings.TrimPrefix(target, "/")), Content: content,
			})
			targets = append(targets, target)
		}
	default:
		return nil, nil, fmt.Errorf("container files must be a dictionary: %w", os.ErrInvalid)
	}

	return files, targets, nil
}

func containerPath(value string) bool {
	return path.IsAbs(value) && value != "/" && path.Clean(value) == value && !strings.ContainsRune(value, 0)
}

// startService declares the service's container on the machine and waits
// for its readiness; a service not ready in time is a platform failure.
func (r *run) startService(ctx pipeline.Context, svc *abi.Service, machine *bind.Machine) error {
	name := spec.ContainerName(r.in.RunID, machine.Name+"-"+svc.Key)
	thread := r.loaded.test.Thread

	cfg, host, err := r.containerSpec(ctx, thread, svc, machine, name)
	if err != nil {
		return platform(spec.FailDeploy, err, "", map[string]string{kindService: svc.Key})
	}

	healthcheck, err := r.serviceHealthcheck(thread, svc, machine)
	if err != nil {
		return platform(spec.FailDeploy, err, "", map[string]string{kindService: svc.Key})
	}

	cfg.Healthcheck = healthcheck

	scrape, err := svc.ScrapeURL()
	if err != nil {
		return platform(spec.FailDeploy, err, "", map[string]string{kindService: svc.Key})
	}

	dockerSpec := dockerlib.Spec{Name: name, Config: cfg, Host: host, Scrape: scrape, ScrapeEvery: scrapeEvery}

	if kept, found := r.reuseOf(svc, machine.Name); found {
		r.attachService(ctx, r.agentOfMachine(machine.Name), kept.Name)
		emitServiceReady(ctx, svc.Key, machine, kept.Name, string(dockerlib.ContainerKind)+"/"+kept.Name)

		return nil
	}

	if err := r.prepareMounts(ctx, machine, svc.Mounts); err != nil {
		return platform(spec.FailDeploy, err, "", map[string]string{kindService: svc.Key})
	}

	labels := map[string]string{
		runLabel: r.in.RunID, kindService: svc.Key, wordMachine: machine.Name,
		wordRole: r.roleKeyOf(machine), imageLabel: svc.Image,
	}
	if len(svc.Mounts) > 0 {
		labels[mountsLabel] = strings.Join(slices.Sorted(maps.Values(svc.Mounts)), ",")
	}

	options := append(r.flowsOf(svc, machine), pipeline.WithLabels(labels))
	handle := dockerlib.Container(ctx, r.agentOfMachine(machine.Name), dockerSpec, options...)

	if _, err := handle.TryReady(ctx); err != nil {
		return platform(
			spec.FailServiceNotReady,
			err,
			"",
			map[string]string{kindService: svc.Key, wordMachine: machine.Name},
		)
	}

	if err := r.waitServiceReady(ctx, name, machine.Name, cfg.Healthcheck); err != nil {
		return platform(spec.FailServiceNotReady, err, "", map[string]string{
			kindService: svc.Key, wordMachine: machine.Name, "tail": err.Error(),
		})
	}

	emitServiceReady(ctx, svc.Key, machine, name, string(handle.ResourceRef()))

	return nil
}

func emitServiceReady(ctx pipeline.Context, key string, machine *bind.Machine, name, entity string) {
	events.Emit(ctx, events.ContainerReady, events.Payload{
		"container": name, "id": entity, kindService: key, wordMachine: machine.Name, wordRole: machine.Role.Key,
	})
}

// readyOf is a service's readiness command on a machine: a list, or a
// function of the machine returning one; none when the service has no `ready`.
func (r *run) serviceHealthcheck(
	thread *starlark.Thread, svc *abi.Service, machine *bind.Machine,
) (*container.HealthConfig, error) {
	ready, err := r.readyOf(thread, svc, machine)
	if err != nil || len(ready) == 0 {
		return nil, err
	}

	interval, attempts := svc.ReadyInterval, svc.ReadyAttempts
	if interval == 0 {
		interval = defaultHealthGap
	}

	if attempts == 0 {
		attempts = defaultRetries
	}

	return &container.HealthConfig{Test: ready, Interval: interval, Retries: attempts}, nil
}

func (r *run) waitServiceReady(ctx pipeline.Context, name, machine string, cfg *container.HealthConfig) error {
	if cfg == nil {
		return nil
	}

	healthy := activity.Fn(activities.NameWaitHealthy, activities.WaitHealthy, activities.WaitHealthyRequest{
		Container: name, Cmd: cfg.Test, Interval: cfg.Interval, Retries: cfg.Retries,
	})
	budget := cfg.Interval * time.Duration(cfg.Retries+heartbeatGaps)

	_, err := activity.Activity(ctx, r.agentOfMachine(machine), healthy,
		activity.WithTimeout(max(readyTimeout, budget)), activity.WithHeartbeat(cfg.Interval*heartbeatGaps))
	if err != nil {
		return fmt.Errorf("wait for %s: %w", name, err)
	}

	return nil
}

func (r *run) readyOf(thread *starlark.Thread, svc *abi.Service, machine *bind.Machine) ([]string, error) {
	if svc.Ready == nil || builtins.IsNone(svc.Ready) {
		return nil, nil
	}

	value, err := valueForMachine(thread, svc.Ready, decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks))
	if err != nil {
		return nil, fmt.Errorf("ready: %w", err)
	}

	return strListOr(value), nil
}

// Health gaps of a service's readiness check: the probe interval, its
// retries, and a heartbeat that lets three gaps pass before the activity
// counts as lost.
const (
	defaultHealthGap = 5 * time.Second
	defaultRetries   = 30
	heartbeatGaps    = 3
)

// runJobContainer runs a job's container to its end on the machine; a
// non-zero exit is a platform failure with the tail.
func (r *run) runJobContainer(ctx pipeline.Context, job *abi.Job, machine *bind.Machine) error {
	name := spec.ContainerName(r.in.RunID, machine.Name+"-"+job.Key)
	thread := r.loaded.test.Thread

	cfg, host, err := r.containerSpec(ctx, thread, job, machine, name)
	if err != nil {
		return platform(spec.FailDeploy, err, "", map[string]string{kindJob: job.Key})
	}

	var report dockerlib.JobReport

	if err := r.prepareMounts(ctx, machine, job.Mounts); err != nil {
		return platform(spec.FailDeploy, err, "", map[string]string{kindJob: job.Key})
	}

	report, err = activity.Activity(
		ctx,
		r.agentOfMachine(machine.Name),
		dockerlib.Job(dockerlib.JobSpec{Name: name, Config: cfg, Host: host}),
		r.agentOptions()...)
	if err != nil {
		return platform(spec.FailDeploy, err, "", map[string]string{kindJob: job.Key, wordMachine: machine.Name})
	}

	if report.ExitCode != 0 {
		return platform(
			spec.FailDeploy,
			fmt.Errorf("%w: exit %d: %s", ErrJobFailed, report.ExitCode, report.Tail),
			"",
			map[string]string{kindJob: job.Key, wordMachine: machine.Name},
		)
	}

	events.Emit(
		ctx,
		events.ContainerReady,
		events.Payload{"container": name, kindJob: job.Key, wordMachine: machine.Name},
	)

	return nil
}

// pull fetches an image to a machine before a container of the test runs
// there: the pull the stand's services get.
func (r *run) pull(ctx pipeline.Context, agent pipeline.Agent, image, machine string) error {
	if _, err := activity.Activity(ctx, agent, activity.Fn(activities.NamePullImage, activities.PullImage,
		activities.PullImageRequest{Image: image, RegistrySecret: r.in.Provider.RegistrySecret}),
		activity.WithTimeout(pullImageTimeout), activity.WithHeartbeat(time.Minute)); err != nil {
		return platform(spec.FailPull, err, r.st.currentStep(), map[string]string{wordMachine: machine, "image": image})
	}

	return nil
}

// applyContainerSettings puts a declared service's or job's container
// settings on the host configuration, as the platform resolves them: the
// host side of a mount is a directory under the mount point of the role's
// disk on a machine the platform created; the restart policy; the rlimits;
// /dev/shm within a cap; and only the security option that strengthens.
func applyContainerSettings(host *container.HostConfig, declared any, machine *bind.Machine) error {
	var (
		mounts    map[string]string
		ulimits   map[string]int64
		shmMB     int64
		security  []string
		restart   string
		isService bool
	)

	switch d := declared.(type) {
	case *abi.Service:
		mounts, ulimits, shmMB, security, restart = d.Mounts, d.Ulimits, d.ShmSizeMB, d.SecurityOpt, d.Restart
		isService = true
	case *abi.Job:
		mounts, ulimits, shmMB, security = d.Mounts, d.Ulimits, d.ShmSizeMB, d.SecurityOpt
	}

	if err := checkContainerSecurity(ulimits, security, machine); err != nil {
		return err
	}

	for _, target := range slices.Sorted(maps.Keys(mounts)) {
		source, err := mountSource(mounts[target], machine)
		if err != nil {
			return err
		}

		host.Binds = append(host.Binds, source+":"+target)
	}

	switch {
	case restart != "":
		host.RestartPolicy = container.RestartPolicy{Name: restartPolicyOf(restart)}
	case isService:
		// A service comes back after a crash or a Docker restart, not after
		// the platform stops it.
		host.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyUnlessStopped}
	}

	host.LogConfig = containerLogs()

	for _, name := range slices.Sorted(maps.Keys(ulimits)) {
		host.Ulimits = append(host.Ulimits, &units.Ulimit{Name: name, Soft: ulimits[name], Hard: ulimits[name]})
	}

	if shmMB > abi.MaxShmMB {
		return fmt.Errorf("%w: %d MB", ErrShmSize, shmMB)
	}

	if shmMB > 0 {
		host.ShmSize = shmMB << bitsPerMB
	}

	host.SecurityOpt = append(host.SecurityOpt, security...)

	return nil
}

func checkContainerSecurity(ulimits map[string]int64, security []string, machine *bind.Machine) error {
	if abi.RequiresDedicatedMachine(ulimits, security) && (machine == nil || machine.Brought != nil || machine.Reuse) {
		return bind.ErrDedicatedContainer
	}

	for name, limit := range ulimits {
		if !abi.ValidUlimit(name, limit) {
			return fmt.Errorf("%w: %s=%d", ErrUlimit, name, limit)
		}
	}

	for _, opt := range security {
		if !abi.SecurityOptionAllowed(opt) {
			return fmt.Errorf("%w: %q", ErrSecurityOpt, opt)
		}
	}

	return nil
}

// mountSource is where the platform owns a mount's data: a directory the
// mount names under the mount point of the role's disk on a machine the
// platform created, or under the disk's own directory in the data
// directory the owner of a brought machine gave.
func mountSource(mount string, machine *bind.Machine) (string, error) {
	diskKey, sub, _ := strings.Cut(mount, "/")
	if machine == nil || machine.Role == nil {
		return "", fmt.Errorf("%w: %q: no role is bound", ErrMount, mount)
	}

	for _, disk := range machine.Role.Disks {
		if disk.Key == diskKey {
			root, err := platformRoot(disk, machine)
			if err != nil {
				return "", fmt.Errorf("%w: %q: %w", ErrMount, mount, err)
			}

			return path.Join(root, sub), nil
		}
	}

	return "", fmt.Errorf("%w: %q: role %q has no disk %q", ErrMount, mount, machine.Role.Key, diskKey)
}

// errNoDataDir is a brought machine whose owner gave the platform no data
// directory: there is no place for a mount on it.
var errNoDataDir = errors.New("the machine was brought without a data directory")

// platformRoot is the platform's directory of a disk on a machine: under
// the disk's mount point, or the disk's own under the owner's data
// directory on a brought machine.
func platformRoot(disk *abi.DiskDecl, machine *bind.Machine) (string, error) {
	if machine.Brought == nil {
		return path.Join(disk.Mount, platformDir), nil
	}

	if machine.Brought.DataDir == "" {
		return "", fmt.Errorf("machine %q: %w", machine.Name, errNoDataDir)
	}

	return path.Join(machine.Brought.DataDir, platformDir, disk.Key), nil
}

// restartPolicyOf is docker's restart policy of a declared one; an unset
// policy never restarts.
// containerLogs is the log driver of every container of a run: json-file,
// rotated at 100 MB and five files, so a run of days cannot fill the boot
// disk with a chatty server's log.
func containerLogs() container.LogConfig {
	return container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "100m", "max-file": "5"}}
}

func restartPolicyOf(policy string) container.RestartPolicyMode {
	if policy == restartAlways {
		return container.RestartPolicyAlways
	}

	return container.RestartPolicyOnFailure
}

// What the platform allows a container and what it refuses.
var (
	ErrMount            = errors.New("mount refused")
	ErrMountConfinement = errors.New("the mount was not confined on its machine")
	ErrSecurityOpt      = errors.New("only no-new-privileges or seccomp=unconfined")
	ErrShmSize          = errors.New("/dev/shm is at most 262144 MB")
	ErrUlimit           = errors.New("only nofile, nproc and memlock, from 0 to 1048576 or -1 for memlock")
)

// mountsLabel carries a service's mount sources on its container: what the
// stand keeps of them.
const mountsLabel = "stroppy-mounts"

// mountCheck is one command of a machine's mount confinement and the
// output it must have ("" = the exit code alone).
type mountCheck struct {
	argv []string
	want string
}

// prepareMounts confines a container's mounts on its machine before the
// container exists: the platform's root under each disk's mount point and
// every leaf are created, then proven — a real directory at the very path
// written, on a filesystem mounted at the disk's mount point. On a brought
// machine the owner's data directory is proven a real directory at the
// very path given instead of a mount point.
func (r *run) prepareMounts(ctx pipeline.Context, machine *bind.Machine, mounts map[string]string) error {
	if len(mounts) == 0 {
		return nil
	}

	plan, err := mountPlan(mounts, machine)
	if err != nil {
		return err
	}

	return confineMounts(ctx, r.agentOfMachine(machine.Name), plan)
}

// mountPlan is the commands that confine a machine's mounts, in order.
func mountPlan(mounts map[string]string, machine *bind.Machine) ([]mountCheck, error) {
	if machine == nil || machine.Role == nil {
		return nil, fmt.Errorf("%w: no role is bound", ErrMount)
	}

	disks := map[string]*abi.DiskDecl{}
	for _, disk := range machine.Role.Disks {
		disks[disk.Key] = disk
	}

	var plan []mountCheck

	roots := map[string]bool{}

	for _, target := range slices.Sorted(maps.Keys(mounts)) {
		diskKey, sub, _ := strings.Cut(mounts[target], "/")

		disk, found := disks[diskKey]
		if !found {
			return nil, fmt.Errorf("%w: %q: role %q has no disk %q", ErrMount, mounts[target], machine.Role.Key, diskKey)
		}

		root, err := platformRoot(disk, machine)
		if err != nil {
			return nil, fmt.Errorf("%w: %q: %w", ErrMount, mounts[target], err)
		}

		if !roots[root] {
			roots[root] = true
			plan = append(plan, rootChecks(root, disk, machine)...)
		}

		source := path.Join(root, sub)
		plan = append(plan,
			mountCheck{argv: []string{mkdir, "-p", "-m", "0755", source}},
			mountCheck{argv: []string{testCommand, "-d", source}},
			mountCheck{argv: []string{testCommand, "!", "-L", source}},
			mountCheck{argv: []string{"readlink", "-f", source}, want: source},
		)
	}

	return plan, nil
}

const testCommand = "test"

// rootChecks prove the platform's root of a disk: on a created machine it
// is made and lies on the filesystem mounted at the disk's mount point; on
// a brought one the owner's data directory is a real directory at the very
// path given (each leaf under it is made and proven on its own).
func rootChecks(root string, disk *abi.DiskDecl, machine *bind.Machine) []mountCheck {
	if machine.Brought == nil {
		return []mountCheck{
			{argv: []string{mkdir, "-p", "-m", "0755", root}},
			{argv: []string{"findmnt", "-n", "-o", "TARGET", "-T", root}, want: disk.Mount},
		}
	}

	dir := machine.Brought.DataDir

	return []mountCheck{
		{argv: []string{testCommand, "-d", dir}},
		{argv: []string{"readlink", "-f", dir}, want: dir},
	}
}

// confineMounts runs a mount plan on a machine; a command that fails or
// answers otherwise than the path written refuses the container.
func confineMounts(ctx pipeline.Context, agent pipeline.Agent, plan []mountCheck) error {
	for _, check := range plan {
		result, err := activity.Activity(ctx, agent, activity.Fn(activities.NameHostCommand, activities.HostCommand,
			activities.HostCommandRequest{Argv: check.argv}), activity.WithTimeout(commandTimeout))
		if err != nil {
			return fmt.Errorf("%w: %s: %w", ErrMountConfinement, strings.Join(check.argv, " "), err)
		}

		got := strings.TrimSpace(result.Tail)
		if result.ExitCode != 0 || (check.want != "" && got != check.want) {
			return fmt.Errorf("%w: %s: exit %d, got %q",
				ErrMountConfinement, strings.Join(check.argv, " "), result.ExitCode, got)
		}
	}

	return nil
}

// The shift of a megabyte; the one restart policy that is not on-failure;
// the directory of the platform under a disk's mount point; the one security
// option that only strengthens; the largest /dev/shm.
const (
	bitsPerMB     = 20
	restartAlways = "always"
	platformDir   = "stroppy"
)

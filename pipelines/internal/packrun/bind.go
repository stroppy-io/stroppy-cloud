package packrun

import (
	"errors"
	"fmt"
	"slices"
	"time"

	k8slib "github.com/graphene-ci/library/k8s"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.starlark.net/starlark"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/cloud"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/provision"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider/yandex"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Refusal keys (the core's enum): a stand not leased yet.
const RefusalStandNotBound = "stand_not_bound"

// RefusalSpecMismatch is a reuse whose service differs from the stand's.
const RefusalSpecMismatch = "spec_mismatch"

// RefusalMount is a mount the stand cannot confine.
const RefusalMount = "mount_refused"

// phaseKey is the payload field naming a phase.
const phaseKey = "phase"

// agentConnectTimeout bounds waiting for an agent after its VM runs.
const agentConnectTimeout = 15 * time.Minute

// bound is the stand bound to the run's machines and the spec the provider
// provisions them from.
type bound struct {
	*bind.Bound
	run     *spec.Run
	profile bind.Profile
}

// profileOf is the launch profile the stand reads as env.
// provision is the first phase: the closure, the test, the binding, the
// machines and the provider's resources.
func (r *run) provision(ctx pipeline.Context) error {
	return r.phase(ctx, PhaseProvisioning, func() error {
		loaded, err := r.load(ctx)
		if err != nil {
			return err
		}

		r.loaded = loaded

		stand, err := r.bindStand(ctx, loaded)
		if err != nil {
			return err
		}

		r.bound = stand
		r.initReports()

		return r.provisionMachines(ctx, loaded, stand)
	})
}

// phase runs one named phase with the server's milestones around it.
func (r *run) phase(ctx pipeline.Context, name string, body func() error) error {
	start := workflow.Now(r.ctx.Context)
	events.Emit(ctx, events.PhaseStarted, events.Payload{phaseKey: name})

	err := body()
	if err != nil {
		events.Emit(ctx, events.PhaseFailed, events.Payload{
			phaseKey: name, wordError: err.Error(), "elapsed": elapsed(r.ctx, start),
		})

		return err
	}

	events.Emit(ctx, events.PhaseFinished, events.Payload{phaseKey: name, "elapsed": elapsed(r.ctx, start)})

	return nil
}

// elapsed is a phase's duration on the workflow clock.
func elapsed(ctx pipeline.Context, start time.Time) string {
	return workflow.Now(ctx.Context).Sub(start).Round(time.Millisecond).String()
}

// bindStand binds the stand, runs can_start on the binding (its refusals
// refuse the run) and derives the spec the provider provisions from.
func (r *run) bindStand(ctx pipeline.Context, loaded *loadedPack) (*bound, error) {
	profile := bind.ProfileOf(r.in)

	binding, err := bind.Bind(
		loaded.test.Thread,
		loaded.test.Test,
		loaded.test.Inputs,
		profile,
		r.in.Lineup, r.in.Stands, r.in.Binding,
		r.in.Limits.MaxMachines,
	)
	if err != nil {
		if errors.Is(err, bind.ErrStandNotBound) {
			return nil, r.refused(ctx, RefusalStandNotBound, "", map[string]string{wordError: err.Error()})
		}

		if errors.Is(err, bind.ErrSpecMismatch) {
			return nil, r.refused(ctx, RefusalSpecMismatch, "", map[string]string{wordError: err.Error()})
		}

		if errors.Is(err, bind.ErrMount) || errors.Is(err, bind.ErrMountOverlap) {
			return nil, r.refused(ctx, RefusalMount, "", map[string]string{wordError: err.Error()})
		}

		return nil, packageFailure(err)
	}

	if err := bind.CheckContainerRequirements(r.in, binding); err != nil {
		return nil, packageFailure(err)
	}

	machines, err := bind.NewMachines(r.in, binding)
	if err != nil {
		return nil, packageFailure(err)
	}

	binding.RefreshStand()

	if err := r.canStart(ctx, loaded, binding); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrActivity, err)
	}

	managed, err := bind.ManagedYDB(r.in, binding)
	if err != nil {
		return nil, packageFailure(err)
	}

	run := r.runSpecOf(binding, machines)
	run.ManagedYDB = managed

	return &bound{Bound: binding, run: run, profile: profile}, nil
}

// canStart runs the test's can_start(i, st) on the bound stand: a
// refusal refuses the run, an error is the package's failure.
func (r *run) canStart(ctx pipeline.Context, loaded *loadedPack, binding *bind.Bound) error {
	refusals, err := bind.Refusals(loaded.test.Thread, loaded.test.Test, binding)
	if err != nil {
		return packageFailure(err)
	}

	if len(refusals) == 0 {
		return nil
	}

	first := refusals[0]

	return r.refused(ctx, first.Key, first.Field, first.Params)
}

// refused ends the run before anything ran: the result carries the refusal.
func (r *run) refused(ctx pipeline.Context, key, field string, params map[string]string) error {
	r.refusal = &spec.Refusal{Key: key, Field: field, Params: params}
	events.Emit(ctx, RunRefused, events.Payload{wordKey: key, "field": field, "params": params})

	return &FailureError{Failure: &spec.Failure{
		Type: spec.FailurePlatform, Key: spec.FailRefused, Params: params, Error: "refused: " + key, Refusal: r.refusal,
	}}
}

// runSpecOf derives the spec the provider provisions from: every bound
// new machine with its disks, the services' ports as containers (the security
// group opens them), the serverless database the stand declares.
func (r *run) runSpecOf(binding *bind.Bound, machines []spec.Machine) *spec.Run {
	out := &spec.Run{
		RunID: r.in.RunID, Tenant: r.in.Tenant, Provider: r.in.Provider, Network: r.in.Network,
		Observability: r.in.Observability, Keep: r.in.Keep, Machines: machines,
	}

	for _, svc := range binding.Stand.Services {
		if len(svc.Ports) == 0 {
			continue
		}

		out.Containers = append(out.Containers, spec.Container{
			Name: svc.Key, Role: roleOf(svc.On), Image: svc.Image, Machine: machineOf(svc.On, binding),
			Ports: portsOf(svc.Ports),
		})
	}

	spec.EnsureDiskPreparation(out)

	return out
}

// portsOf is a service's ports as the spec pairs them (the same number on
// both sides: the container's port is the machine's).
func portsOf(ports []int) []spec.Port {
	out := make([]spec.Port, 0, len(ports))

	for _, port := range ports {
		out = append(out, spec.Port{Container: port, Host: port})
	}

	return out
}

// roleOf is the selector's role key.
func roleOf(selector *abi.Selector) string {
	if selector == nil || selector.Role == nil {
		return ""
	}

	return selector.Role.Key
}

// machineOf is the first machine a selector addresses (the spec's
// containers hang on a machine; the SG rule only reads the ports).
func machineOf(selector *abi.Selector, b *bind.Bound) string {
	if selector == nil || selector.Role == nil {
		return ""
	}

	if machines := decl.Select(b.Roles[selector.Role.Key], selector); len(machines) > 0 {
		return machines[0].Name
	}

	return ""
}

// provisionMachines declares the run's machines through the provider,
// waits for them and their agents, then fills the outputs the st reads.
func (r *run) provisionMachines(ctx pipeline.Context, loaded *loadedPack, bound *bound) error {
	platforms, err := provision.Default().For(bound.run.Provider.Kind)
	if err != nil {
		return platform(spec.FailProvision, err, "", nil)
	}

	if err := r.resolveImages(ctx, bound.run); err != nil {
		return platform(spec.FailProvision, err, "", nil)
	}

	shared, err := r.checkProviderConfig(ctx, bound.run)
	if err != nil {
		return platform(spec.FailProvision, err, "", nil)
	}

	k8s := k8slib.NewClientInCluster(platforms.Scheme())

	agents := map[string]pipeline.AgentHandle{}

	for i := range bound.run.Machines {
		machine := &bound.run.Machines[i]
		agents[machine.Name] = pipeline.NewAgent(
			ctx,
			spec.AgentName(r.in.RunID, machine.Name),
			pipeline.WithLabels(
				map[string]string{wordRole: machine.Role, wordMachine: machine.Name, "stroppy-run": r.in.RunID},
			),
		)
	}

	infra, err := platforms.Provision(ctx, k8s, *bound.run, agents, shared)
	if err != nil {
		return platform(spec.FailProvision, err, "", nil)
	}

	r.infra = &infra

	r.attachBrought(ctx)

	if err := r.waitMachines(ctx, infra); err != nil {
		return err
	}

	if err := prepareDisks(ctx, infra, bound.run.HostPrep); err != nil {
		return err
	}

	if bound.run.Provider.Kind != spec.ProviderYandex {
		return nil
	}

	return r.outputs(ctx, loaded, bound, infra, k8s, bound.run.Provider.ProviderConfigName)
}

// resolveImages turns the boot image families into image ids.
func (r *run) resolveImages(ctx pipeline.Context, run *spec.Run) error {
	var families []string

	for i := range run.Machines {
		machine := &run.Machines[i]
		if !cloud.IsYandexImageID(machine.Image) && !slices.Contains(families, machine.Image) {
			families = append(families, machine.Image)
		}
	}

	if len(families) == 0 {
		return nil
	}

	actx := workflow.WithActivityOptions(ctx.Context, runQueue(ctx, imagesTimeout))

	var result activities.ResolveYandexImagesResult

	err := workflow.ExecuteActivity(actx, activities.NameResolveYandexImages, activities.ResolveYandexImagesRequest{
		CredentialsSecret: run.Provider.CredentialsSecret, Images: families,
	}).Get(ctx, &result)
	if err != nil {
		return fmt.Errorf("resolve boot images: %w", err)
	}

	for i := range run.Machines {
		machine := &run.Machines[i]
		if cloud.IsYandexImageID(machine.Image) {
			continue
		}

		id := result.Images[machine.Image]
		if !cloud.IsYandexImageID(id) {
			return fmt.Errorf("%w: %q", ErrImageUnresolved, machine.Image)
		}

		machine.Image = id
	}

	return nil
}

// checkProviderConfig checks the profile's provider config and network
// before anything of the run is declared in them.
func (r *run) checkProviderConfig(ctx pipeline.Context, run *spec.Run) (provision.Shared, error) {
	actx := workflow.WithActivityOptions(ctx.Context, runQueue(ctx, providerTimeout))

	var result activities.EnsureProviderConfigResult

	err := workflow.ExecuteActivity(actx, activities.NameEnsureProviderConfig, activities.EnsureProviderConfigRequest{
		Provider: run.Provider.Kind, Name: run.Provider.ProviderConfigName,
		CredentialsSecret: run.Provider.CredentialsSecret, Settings: run.Provider.Settings,
	}).Get(ctx, &result)
	if err != nil {
		return provision.Shared{}, fmt.Errorf("provider config: %w", err)
	}

	return provision.Shared{RouteTableID: result.RouteTableID}, nil
}

// waitMachines waits in parallel for every VM to run and its agent to
// connect, emitting machine.ready with the addresses.
func (r *run) waitMachines(ctx pipeline.Context, infra provision.Infra) error {
	names := make([]string, 0, len(infra.Order))
	fns := make([]func(pipeline.Context) error, 0, len(infra.Order))

	for _, bound := range r.bound.All {
		if bound.Brought == nil {
			continue
		}

		names = append(names, bound.Name)
		fns = append(fns, func(gctx pipeline.Context) error {
			return r.waitBrought(pipeline.Context{Context: gctx}, bound)
		})
	}

	for _, name := range infra.Order {
		machine := infra.Machines[name]
		if machine == nil {
			continue
		}

		names = append(names, name)
		fns = append(fns, func(gctx pipeline.Context) error {
			info, err := machine.TryReady(gctx)
			if err != nil {
				return fmt.Errorf("%s: vm: %w", name, err)
			}

			state, err := waitAgent(gctx, machine.Agent)
			if err != nil {
				return fmt.Errorf("%s: agent: %w", name, err)
			}

			r.readFacts(pipeline.Context{Context: gctx}, machine.Spec.Name, state.FactsDigest)

			events.Emit(gctx, events.MachineReady, events.Payload{
				wordMachine: machine.Spec.Name, wordRole: machine.Spec.Role, "id": info.ID,
				"private_ip": info.PrivateIP, "public_ip": info.PublicIP, "agent_id": string(machine.Agent.AgentId()),
			})

			return nil
		})
	}

	if err := parallel(ctx, names, fns); err != nil {
		return platform(spec.FailMachine, err, "", nil)
	}

	return nil
}

// waitAgent bounds the wait for the agent's connect: a VM that runs but
// never connects fails here with a clear reason.
func waitAgent(ctx pipeline.Context, agent pipeline.AgentHandle) (pipeline.AgentState, error) {
	tctx, cancel := workflow.WithCancel(ctx.Context)
	defer cancel()

	var err error

	var state pipeline.AgentState

	done := false

	workflow.Go(tctx, func(gctx workflow.Context) {
		state, err = agent.TryReady(pipeline.Context{Context: gctx})
		done = true
	})

	connected := func() bool { return done }
	if timedOut, err := workflow.AwaitWithTimeout(ctx.Context, agentConnectTimeout, connected); err != nil {
		return pipeline.AgentState{}, fmt.Errorf("%w: %s: %w", ErrAgentTimeout, agent.AgentId(), err)
	} else if timedOut && !done {
		return pipeline.AgentState{}, fmt.Errorf("%w: %s within %s", ErrAgentTimeout, agent.AgentId(), agentConnectTimeout)
	}

	if err != nil {
		return pipeline.AgentState{}, fmt.Errorf("agent %s: %w", agent.AgentId(), err)
	}

	return state, nil
}

// outputs fills what the st reads once the machines exist: every machine's
// address, the resolver for lazy references, the provider resources'
// endpoints (buckets declared under the run's root, the managed database).
func (r *run) outputs(
	ctx pipeline.Context, loaded *loadedPack, bound *bound, infra provision.Infra,
	k8s *k8slib.Client, providerConfig string,
) error {
	for _, machine := range bound.All {
		if provisioned := infra.Machines[machine.Name]; provisioned != nil {
			info, err := provisioned.TryReady(ctx)
			if err != nil {
				return platform(spec.FailMachine, err, "", map[string]string{wordMachine: machine.Name})
			}

			machine.Value.IP = info.PrivateIP
			machine.Value.PublicIP = info.PublicIP
		}
	}

	bound.RefreshStand()
	decl.WithResolver(loaded.test.Thread, &addresses{bound: bound})

	if err := r.resolveHostValues(loaded, bound); err != nil {
		return err
	}

	profile, err := spec.YandexProfileOf(bound.run.Provider.Settings)
	if err != nil {
		return platform(spec.FailProvision, err, "", nil)
	}

	for _, resource := range bound.Stand.Resources {
		object, ok := builtins.AsObject(resource.Value, resource.Type)
		if !ok {
			return packageFailure(fmt.Errorf("%w: %q: not a %s", ErrResourceType, resource.Key, resource.Type))
		}

		switch resource.Type {
		case yandex.TBucket:
			declared, err := builtins.PayloadAs[*yandex.Bucket](object)
			if err != nil {
				return packageFailure(err)
			}

			handle := (provision.Yandex{}).DeclareBucket(ctx, k8s, bound.run, profile, providerConfig,
				provision.BucketSpec{Key: declared.Key, Name: declared.Name}, infra.Root)

			live, err := handle.TryReady(ctx)
			if err != nil {
				return platform(spec.FailProvision, err, "", map[string]string{"resource": declared.Key})
			}

			object.SetAttrs(starlark.StringDict{
				"endpoint": starlark.String("https://" + provision.BucketEndpoint(live)),
				"name":     starlark.String(provision.BucketName(live)),
			})
		case yandex.TYDBServerless, yandex.TYDBDedicated:
			endpoint, err := infra.ManagedEndpoint(ctx)
			if err != nil {
				return platform(spec.FailProvision, err, "", map[string]string{"resource": resource.Key})
			}

			object.SetAttrs(starlark.StringDict{"endpoint": starlark.String(endpoint)})
		}
	}

	return nil
}

// addresses resolves lazy references for the run: a service's instance
// address on the machines its selector picks.
type addresses struct {
	bound *bound
}

// Instances is the service's instance on every machine of the selection,
// in order.
func (a *addresses) Instances(service string, sel *abi.Selector) ([]decl.Instance, error) {
	if sel == nil || sel.Role == nil {
		return nil, fmt.Errorf("%w: %q: no role", ErrReferenceNoRole, service)
	}

	machines := decl.Select(a.bound.Roles[sel.Role.Key], sel)
	if len(machines) == 0 {
		return nil, fmt.Errorf("%w: %q: role %q has no machines", ErrReferenceEmpty, service, sel.Role.Key)
	}

	out := make([]decl.Instance, 0, len(machines))
	for _, machine := range machines {
		out = append(out, decl.Instance{IP: machine.Value.IP, Machine: machine.Value, Role: machine.Role})
	}

	return out, nil
}

// InstanceIP is the address of the service's instance on the selection:
// the first machine of the selection (a service runs on each; a reference
// names the first).
func (a *addresses) InstanceIP(service string, sel *abi.Selector) (string, error) {
	if sel == nil || sel.Role == nil {
		return "", fmt.Errorf("%w: %q: no role", ErrReferenceNoRole, service)
	}

	machines := decl.Select(a.bound.Roles[sel.Role.Key], sel)
	if len(machines) == 0 {
		return "", fmt.Errorf("%w: %q: role %q has no machines", ErrReferenceEmpty, service, sel.Role.Key)
	}

	return machines[0].Value.IP, nil
}

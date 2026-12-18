package packrun

import (
	"strings"

	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/id"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/graphene-ci/pipeline/pkg/ref"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// wordStand is the stand in labels and payloads.
const wordStand = "stand"

// imageLabel on a service container names its image: what a later run
// compares its declaration with when the stand is reused.
const imageLabel = "stroppy-image"

// runLabel on a record names the run that created it.
const runLabel = "stroppy-run"

// hostNetwork is the network every container of a run joins: the machine's.
const hostNetwork = "host"

// standID is the named stand a run hands its records to: the one a kept
// run goes to, or the one a stand operation works on.
func (r *run) standID() id.StandId {
	name := r.in.KeepStand
	if r.in.Stand != nil {
		name = r.in.Stand.ID
	}

	return id.StandId(name)
}

// attachBrought recognizes the agents of a binding's stand machines: the
// records exist, the run takes no ownership of them.
func (r *run) attachBrought(ctx pipeline.Context) {
	for _, machine := range r.bound.All {
		if machine.Brought == nil {
			continue
		}

		attached := pipeline.AttachAgent(ctx, machine.Name)
		r.brought[machine.Name] = attached
		r.agents[machine.Name] = attached
	}
}

// waitBrought waits for a brought machine's agent and reads its identity;
// its address is the stand's.
func (r *run) waitBrought(ctx pipeline.Context, machine *bind.Machine) error {
	// Ready panics on a record that is gone; a brought machine the stand
	// no longer holds is a platform failure of the run.
	agent := r.brought[machine.Name]
	agent.Ready(ctx)

	events.Emit(ctx, events.MachineReady, events.Payload{
		wordMachine: machine.Name, wordRole: machine.Role.Key, "private_ip": machine.Value.IP,
		"brought": true, "agent_id": string(agent.AgentId()),
	})

	r.readFacts(ctx, machine.Name, agent)

	return nil
}

// enroll declares a machine over ssh for the stand operation: the system
// installs the agent on the machine. The data directory its owner gives
// rides on the agent record to every run that binds the machine.
func (r *run) enroll(ctx pipeline.Context, machine spec.SSHMachine) pipeline.AgentHandle {
	install := pipeline.SSHInstall{
		Address: machine.Address, User: machine.User,
		KeyRef: ref.Secret(machine.KeySecret), HostKey: machine.HostKey, TrustFirstHostKey: machine.TrustFirstHostKey,
	}

	return pipeline.NewAgentViaSSH(ctx, machine.Name, install, pipeline.WithLabels(enrollLabels(r.in.Stand.ID, machine)))
}

// enrollLabels are an enrolled machine's agent labels: its stand, its name
// and the data directory its owner gave, if any.
func enrollLabels(stand string, machine spec.SSHMachine) map[string]string {
	labels := map[string]string{wordStand: stand, wordMachine: machine.Name}
	if machine.DataDir != "" {
		labels[spec.DataDirLabel] = machine.DataDir
	}

	return labels
}

// reuseOf is the kept container a service attaches to on a machine, when
// the binding found one.
func (r *run) reuseOf(service *abi.Service, machine string) (bind.Reuse, bool) {
	for _, kept := range r.bound.Reuse {
		if kept.Service.Key == service.Key && kept.Machine == machine {
			return kept, true
		}
	}

	return bind.Reuse{}, false
}

// attachService attaches a service to the container the stand keeps; the
// handle fails the run when the record is gone.
func (r *run) attachService(ctx pipeline.Context, agent pipeline.Agent, name string) {
	dockerlib.AttachContainer(ctx, agent, name).Ready(ctx)
}

// markDirty notes an arbitrary command run on a brought machine.
func (r *run) markDirty(name, command string) {
	if r.bound == nil {
		return
	}

	for _, machine := range r.bound.All {
		if machine.Name == name && machine.Brought != nil {
			r.dirty = append(r.dirty, spec.Dirty{Machine: name, Step: r.st.currentStep(), Command: command})
		}
	}
}

// command is the text of a command as dirtiness records it.
func command(argv []string) string { return strings.Join(argv, " ") }

// handToStand hands what the run created to the named stand; with a keep
// the stand tears it down at the deadline, without one it stays.
func (r *run) handToStand(ctx pipeline.Context, keep bool) {
	if r.infra == nil || r.standID() == "" {
		return
	}

	opts := []pipeline.TransferOption{pipeline.OnStand(r.standID())}
	if keep {
		opts = append(opts, pipeline.KeepFor(r.in.Keep.Std()))
	}

	pipeline.ToStand(ctx, r.infra.Root, opts...)
	r.kept = true

	events.Emit(ctx, events.StandKept, events.Payload{
		wordStand: string(r.standID()), "root": string(r.infra.Root.ResourceRef()),
	})
}

// deployOnly deploys a test's stand on the named stand and stops there:
// no run, the services stay for the runs that follow.
func (r *run) deployOnly(ctx pipeline.Context) (spec.PackResult, error) {
	if err := r.provision(ctx); err != nil {
		return r.endWith(ctx, err)
	}

	if err := r.deploy(ctx); err != nil {
		r.snapshotAll(ctx, "failure", "deploy failed: "+err.Error())
		r.abandon(ctx)

		return r.endWith(ctx, err)
	}

	r.handToStand(ctx, false)

	return r.result(), nil
}

// enrollOnly declares the ssh machines, waits for their agents and hands
// them to the stand.
func (r *run) enrollOnly(ctx pipeline.Context) (spec.PackResult, error) {
	handles := make([]pipeline.AgentHandle, 0, len(r.in.Stand.Machines))

	for _, machine := range r.in.Stand.Machines {
		handles = append(handles, r.enroll(ctx, machine))
	}

	for _, handle := range handles {
		if _, err := handle.TryReady(ctx); err != nil {
			return r.endWith(ctx, platform(spec.FailAgent, err, "", nil))
		}

		pipeline.ToStand(ctx, handle, pipeline.OnStand(r.standID()))
	}

	events.Emit(ctx, events.StandKept, events.Payload{wordStand: string(r.standID()), "machines": len(handles)})

	return r.result(), nil
}

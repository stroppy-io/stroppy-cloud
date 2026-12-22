package packrun

import (
	"cmp"

	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// linkReaches reports whether a link goes from an instance on one machine to
// the instance on another: a local link stays on its machine, and a cluster's
// link to itself goes to every other member.
func linkReaches(link *abi.Link, from, target string) bool {
	if link.Local {
		return from == target
	}

	return from != target || link.From.Key != link.To.Key
}

// flowsOf are the links of a service's instance as Graphene's flows: from
// this container to each container it talks to. Graphene keeps them on the
// record, so the topology of a finished run is read from its tree. A link
// from a role or a job has no record to carry it: the plan has it.
func (r *run) flowsOf(svc *abi.Service, machine *bind.Machine) []pipeline.ResourceOption {
	var flows []pipeline.ResourceOption

	for _, link := range r.bound.Stand.Links {
		// Two processes of one container talk inside its record.
		if link.Local && link.From.Key == link.To.Key {
			continue
		}

		target := r.serviceOf(link.To.Key)
		if link.From.Kind == wordRole || link.From.Key != svc.Key || link.To.Kind == wordRole || target == nil {
			continue
		}

		port := link.Port
		if port == 0 && len(target.Ports) > 0 {
			port = target.Ports[0]
		}

		for _, peer := range r.machinesOf(target.On) {
			if !linkReaches(link, machine.Name, peer.Name) {
				continue
			}

			name := spec.ContainerName(r.in.RunID, peer.Name+"-"+target.Key)
			flows = append(flows, pipeline.WithFlow(string(dockerlib.ContainerKind)+"/"+name,
				pipeline.Protocol(link.Protocol), cmp.Or(link.Label, target.Key), pipeline.FlowPort(port)))
		}
	}

	return flows
}

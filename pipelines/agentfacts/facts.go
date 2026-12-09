package agentfacts

import (
	agentflow "github.com/graphene-ci/pipeline/pkg/flow/agent"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// FromAgent translates the agent inventory shared by stand and calibration readers.
func FromAgent(facts *agentflow.MachineFacts) spec.MachineFacts {
	const bytesPerGiB = 1 << 30

	out := spec.MachineFacts{
		VCPU: facts.Cpus, RAMGB: float64(facts.MemoryBytes) / bytesPerGiB, Kernel: facts.KernelRelease,
		SystemVendor: facts.SystemVendor, Virtualized: facts.Virtualized,
	}
	if facts.CPU != nil {
		out.Model, out.Vendor = facts.CPU.ModelName, facts.CPU.VendorId
		out.Sockets, out.CoresPerSocket = int(facts.CPU.Sockets), int(facts.CPU.CoresPerSocket)
		out.ThreadsPerCore, out.NUMANodes = int(facts.CPU.ThreadsPerCore), int(facts.CPU.NumaNodes)
	}

	return out
}

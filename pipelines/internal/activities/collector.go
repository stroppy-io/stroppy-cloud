package activities

import (
	"context"

	"github.com/graphene-ci/pipeline/pkg/machine"
)

// NameCollector is the wire name of Collector.
const NameCollector = "stroppy.agent.collector"

// CollectorRequest names nothing: the answer is the executor's own.
type CollectorRequest struct{}

// CollectorResult is where a workload container on this machine sends its
// telemetry over OTLP, gRPC and HTTP on one plaintext port: the executor's
// local intake, which stamps the run on every resource and forwards to the
// door under the executor's own credential. A container never learns the
// door or a token. Loopback is for a container on the host network, Bridge
// for one in a docker bridge network; both are empty without a door.
type CollectorResult struct {
	Loopback string `json:"loopback,omitempty"`
	Bridge   string `json:"bridge,omitempty"`
}

// Collector answers from the executor's environment.
func Collector(_ context.Context, _ CollectorRequest) (CollectorResult, error) {
	return CollectorResult{Loopback: machine.OTLPEndpoint(false), Bridge: machine.OTLPEndpoint(true)}, nil
}

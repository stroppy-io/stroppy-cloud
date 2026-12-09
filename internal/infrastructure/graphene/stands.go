package graphene

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"

	"connectrpc.com/connect"
	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	agentflow "github.com/graphene-ci/pipeline/pkg/flow/agent"
	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/stands"
	"github.com/stroppy-io/stroppy-cloud/pipelines/agentfacts"
)

// Graphene's record kinds and prefixes as the stand door reads them.
const (
	standKind      = "stand"
	agentPrefix    = "agent/"
	containerKind  = "container"
	serviceLabel   = "service"
	imageLabelName = "stroppy-image"
	mountsLabel    = "stroppy-mounts"
)

// CreateStand applies a named stand record: the owner a run hands its
// kept records to.
func (c *Client) CreateStand(ctx context.Context, namespace, name string) error {
	ctx, ref := WithNamespace(ctx, namespace), standKind+"/"+name

	request := connect.NewRequest(&managementv1.ApplyRequest{Kind: standKind, Id: name})
	if _, err := c.Resources.Apply(ctx, request); err != nil {
		return fmt.Errorf("graphene: apply %s: %w", ref, err)
	}

	return nil
}

// DeleteStand tears the stand and everything under it down.
func (c *Client) DeleteStand(ctx context.Context, namespace, name string) error {
	ctx, ref := WithNamespace(ctx, namespace), standKind+"/"+name

	request := connect.NewRequest(&managementv1.DeleteRequest{Ref: ref})
	if _, err := c.Resources.Delete(ctx, request); err != nil && !IsNotFound(err) {
		return fmt.Errorf("graphene: delete %s: %w", ref, err)
	}

	return nil
}

// Machines reads a stand's machines: the agent records under the stand,
// their labels from the tree and their connection and address from their
// state, and the service containers under each — key and image from the
// container's labels.
func (c *Client) Machines(ctx context.Context, namespace, name string) ([]stands.Machine, error) {
	ctx = WithNamespace(ctx, namespace)

	tree, err := c.Tree(ctx, standKind+"/"+name)
	if err != nil {
		return nil, fmt.Errorf("graphene: stand %s: %w", name, err)
	}

	machines := make([]stands.Machine, 0, len(tree.Children))
	for _, node := range tree.Children {
		if !strings.HasPrefix(node.Ref, agentPrefix) {
			continue
		}

		machine := stands.Machine{
			Name: strings.TrimPrefix(node.Ref, agentPrefix), Labels: node.Labels, Services: servicesOf(node),
			DataDir: node.Labels[spec.DataDirLabel],
		}

		if state, err := c.agentState(ctx, node.Ref); err == nil {
			machine.Agent = state.AgentConnected

			if state.Facts != nil {
				facts := agentfacts.FromAgent(state.Facts)
				machine.Facts = &facts
			}

			if len(state.Addresses) > 0 {
				machine.IP = host(state.Addresses[0])
			}
		}

		machines = append(machines, machine)
	}

	return machines, nil
}

type agentRecordState struct {
	pipeline.AgentState
	Facts *agentflow.MachineFacts `json:"facts,omitempty"`
}

// agentState reads an agent record's state.
func (c *Client) agentState(ctx context.Context, ref string) (agentRecordState, error) {
	var state agentRecordState

	resp, err := c.Resources.Get(ctx, connect.NewRequest(&managementv1.GetRequest{Ref: ref}))
	if err != nil {
		return state, fmt.Errorf("graphene: get %s: %w", ref, err)
	}

	if err := json.Unmarshal(resp.Msg.GetResource().GetState(), &state); err != nil {
		return state, fmt.Errorf("graphene: state of %s: %w", ref, err)
	}

	return state, nil
}

// host is the address without its port.
func host(address string) string {
	if at := strings.LastIndex(address, ":"); at > 0 {
		return address[:at]
	}

	return address
}

// servicesOf is the service containers under an agent record.
func servicesOf(node run.TreeNode) []stands.KeptService {
	var services []stands.KeptService

	for _, child := range node.Children {
		if child.Kind != containerKind {
			continue
		}

		services = append(services, stands.KeptService{
			Name:   strings.TrimPrefix(child.Ref, containerKind+"/"),
			Key:    child.Labels[serviceLabel],
			Image:  child.Labels[imageLabelName],
			Mounts: splitMounts(child.Labels[mountsLabel]),
		})
	}

	return services
}

// splitMounts reads a container's declared mounts from its label.
func splitMounts(label string) []string {
	if label == "" {
		return nil
	}

	return strings.Split(label, ",")
}

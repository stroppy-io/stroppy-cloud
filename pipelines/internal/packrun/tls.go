package packrun

import (
	"fmt"
	"os"
	"path"
	"slices"

	dockermount "github.com/docker/docker/api/types/mount"
	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
)

// A run's TLS group: its authority lives on the first machine (by name) of
// the group's nodes, every member makes its own key, and the authority signs
// the member's public key. Only certificates cross the workflow.
const (
	tlsCAFile   = "ca.crt"
	tlsNodeName = "node"
	tlsLoopback = "127.0.0.1"
	tlsLocal    = "localhost"
)

// tlsIssued is a member's material on its machine.
type tlsIssued struct {
	keyPath string
	cert    string
}

// stageTLS repeats at the container what binding refused earlier — the
// machine's containers are this run's — and keeps the certificates off the
// targets of the container's declared files, then stages the certificates.
func (r *run) stageTLS(
	ctx pipeline.Context, container, name string, machine *bind.Machine, member abi.TLS, files []dockermount.Mount,
) ([]dockermount.Mount, error) {
	if member.IsZero() {
		return nil, nil
	}

	if machine == nil || machine.Brought != nil || machine.Reuse {
		return nil, fmt.Errorf("%s on %s: %w", container, name, bind.ErrTLSContainer)
	}

	leaf := tlsNodeName
	if member.User != "" {
		leaf = "client." + member.User
	}

	for _, file := range []string{tlsCAFile, leaf + ".crt", leaf + ".key"} {
		target := path.Join(member.Dir, file)

		for _, declared := range files {
			if declared.Target == target {
				return nil, fmt.Errorf("TLS file target %q overlaps a declared file: %w", target, os.ErrInvalid)
			}
		}
	}

	return r.tlsMounts(ctx, container, name, member)
}

// tlsMounts stages a member's certificates for a container and mounts
// them read-only into the member's directory: ca.crt, and node.crt and
// node.key, or client.<user>.crt and .key.
func (r *run) tlsMounts(ctx pipeline.Context, container, machine string, member abi.TLS) ([]dockermount.Mount, error) {
	authority, err := r.tlsAuthority(ctx, member.Group)
	if err != nil {
		return nil, err
	}

	name := tlsNodeName
	if member.User != "" {
		name = "client." + member.User
	}

	issued, err := r.tlsIssue(ctx, member, machine, name)
	if err != nil {
		return nil, err
	}

	req := activities.WriteFilesRequest{Dir: filesDir, Files: []activities.WorkspaceFile{
		{Path: path.Join(container, "tls", tlsCAFile), Content: authority},
		{Path: path.Join(container, "tls", name+".crt"), Content: issued.cert},
	}}

	written, err := activity.Activity(ctx, r.agentOfMachine(machine),
		activity.Fn(activities.NameWriteFiles, activities.WriteFiles, req), agentOptions()...)
	if err != nil {
		return nil, fmt.Errorf("stage TLS certificates: %w", err)
	}

	if len(written.Paths) != len(req.Files) {
		return nil, fmt.Errorf("incomplete TLS certificates: %w", ErrActivity)
	}

	return []dockermount.Mount{
		{Type: dockermount.TypeBind, Source: written.Paths[0], Target: path.Join(member.Dir, tlsCAFile), ReadOnly: true},
		{Type: dockermount.TypeBind, Source: written.Paths[1], Target: path.Join(member.Dir, name+".crt"), ReadOnly: true},
		{Type: dockermount.TypeBind, Source: issued.keyPath, Target: path.Join(member.Dir, name+".key"), ReadOnly: true},
	}, nil
}

// tlsAuthority is the group's CA certificate, made once on its machine.
func (r *run) tlsAuthority(ctx pipeline.Context, group string) (string, error) {
	if ca, made := r.tlsCAs[group]; made {
		return ca, nil
	}

	holder := r.tlsHolder(group)
	if holder == "" {
		return "", fmt.Errorf("TLS group %q has no node to hold its authority: %w", group, ErrActivity)
	}

	authority, err := activity.Activity(ctx, r.agentOfMachine(holder),
		activity.Fn(activities.NameTLSAuthority, activities.TLSEnsureAuthority, group), agentOptions()...)
	if err != nil {
		return "", fmt.Errorf("make TLS authority of %q: %w", group, err)
	}

	r.tlsCAs[group] = authority.CertPEM

	return authority.CertPEM, nil
}

// tlsHolder is the first machine, by name, of the group's nodes: services
// and jobs whose membership names no user.
func (r *run) tlsHolder(group string) string {
	var nodes []string

	add := func(member abi.TLS, on *abi.Selector) {
		if member.Group != group || member.User != "" {
			return
		}

		for _, m := range r.machinesOf(on) {
			nodes = append(nodes, m.Name)
		}
	}

	for _, svc := range r.bound.Stand.Services {
		add(svc.TLS, svc.On)
	}

	for _, j := range r.bound.Stand.Jobs {
		add(j.TLS, j.On)
	}

	if len(nodes) == 0 {
		return ""
	}

	return slices.Min(nodes)
}

// tlsIssue makes a member's key on its machine and has the authority sign
// it, once per run, group, machine and name.
func (r *run) tlsIssue(ctx pipeline.Context, member abi.TLS, machine, name string) (tlsIssued, error) {
	issuedKey := member.Group + "/" + machine + "/" + name
	if issued, made := r.tlsCerts[issuedKey]; made {
		return issued, nil
	}

	key, err := activity.Activity(ctx, r.agentOfMachine(machine),
		activity.Fn(activities.NameTLSKey, activities.TLSEnsureKey,
			activities.TLSKeyRequest{Group: member.Group, Name: name}), agentOptions()...)
	if err != nil {
		return tlsIssued{}, fmt.Errorf("make TLS key on %s: %w", machine, err)
	}

	req := activities.TLSSignRequest{Group: member.Group, PublicKeyPEM: key.PublicKeyPEM}
	if member.User != "" {
		req.CommonName, req.Client = member.User, true
	} else {
		req.CommonName, req.IPs, req.DNS = tlsNodeName, r.tlsAddresses(), []string{tlsLocal}
	}

	cert, err := activity.Activity(ctx, r.agentOfMachine(r.tlsHolder(member.Group)),
		activity.Fn(activities.NameTLSSign, activities.TLSSign, req), agentOptions()...)
	if err != nil {
		return tlsIssued{}, fmt.Errorf("sign TLS certificate of %s: %w", machine, err)
	}

	issued := tlsIssued{keyPath: key.PrivatePath, cert: cert.CertPEM}
	r.tlsCerts[issuedKey] = issued

	return issued, nil
}

// tlsAddresses are what a node certificate names: every machine of the
// stand, so a client reaching a node through a proxy verifies it too, and
// the loopback.
func (r *run) tlsAddresses() []string {
	out := []string{tlsLoopback}

	for _, m := range r.bound.All {
		if m.Value.IP != "" && !slices.Contains(out, m.Value.IP) {
			out = append(out, m.Value.IP)
		}
	}

	return out
}

// boundMachine is the bound machine of a name, as the placement knows it.
func (r *run) boundMachine(name string) *bind.Machine {
	for _, machine := range r.bound.All {
		if machine.Name == name {
			return machine
		}
	}

	return nil
}

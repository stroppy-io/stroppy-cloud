package packrun

import (
	"fmt"
	"maps"
	"net/netip"
	"path"
	"slices"
	"strings"

	dockermount "github.com/docker/docker/api/types/mount"
	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
)

type sshPeer struct {
	identity activities.SSHIdentity
	address  string
}

func (r *run) prepareSSH(ctx pipeline.Context) error {
	groups := map[string]map[string]*bind.Machine{}

	for _, svc := range r.bound.Stand.Services {
		if svc.SSHGroup == "" {
			continue
		}

		members := groups[svc.SSHGroup]
		if members == nil {
			members = map[string]*bind.Machine{}
			groups[svc.SSHGroup] = members
		}

		for _, machine := range r.machinesOf(svc.On) {
			members[machine.Name] = machine
		}
	}

	r.sshGroups = make(map[string]map[string]sshPeer, len(groups))
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		peers := map[string]sshPeer{}

		for _, name := range slices.Sorted(maps.Keys(groups[group])) {
			machine := groups[group][name]

			identity, err := activity.Activity(ctx, r.agentOfMachine(name),
				activity.Fn(activities.NameWorkspaceSSHIdentity, activities.WorkspaceSSHIdentity, group), r.agentOptions()...)
			if err != nil {
				return fmt.Errorf("stage SSH identity of %s: %w", name, err)
			}

			peers[name] = sshPeer{identity: identity, address: machine.Value.IP}
		}

		r.sshGroups[group] = peers
	}

	return nil
}

func authorizedIdentity(address, publicKey string, local bool) (string, error) {
	ip, err := netip.ParseAddr(address)
	if err != nil || ip.Zone() != "" {
		return "", fmt.Errorf("invalid SSH peer address: %w", ErrActivity)
	}

	allowed := ip.String()
	if local {
		allowed += ",127.0.0.1,::1"
	}

	return fmt.Sprintf("from=%q %s\n", allowed, strings.TrimSpace(publicKey)), nil
}

func (r *run) sshMounts(ctx pipeline.Context, name, machine string, svc *abi.Service) ([]dockermount.Mount, error) {
	peers := r.sshGroups[svc.SSHGroup]

	self, found := peers[machine]
	if !found {
		return nil, fmt.Errorf("missing SSH group %q member %q: %w", svc.SSHGroup, machine, ErrActivity)
	}

	var authorized strings.Builder

	for _, peer := range slices.Sorted(maps.Keys(peers)) {
		line, err := authorizedIdentity(peers[peer].address, peers[peer].identity.PublicKey, peer == machine)
		if err != nil {
			return nil, err
		}

		authorized.WriteString(line)
	}

	publicNames := []string{"id_ed25519.pub", "authorized_keys"}
	req := activities.WriteFilesRequest{Dir: filesDir, Files: []activities.WorkspaceFile{
		{Path: path.Join(name, "ssh", publicNames[0]), Content: self.identity.PublicKey},
		{Path: path.Join(name, "ssh", publicNames[1]), Content: authorized.String()},
	}}

	written, err := activity.Activity(ctx, r.agentOfMachine(machine),
		activity.Fn(activities.NameWriteFiles, activities.WriteFiles, req), r.agentOptions()...)
	if err != nil {
		return nil, fmt.Errorf("stage public SSH files: %w", err)
	}

	if len(written.Paths) != len(publicNames) {
		return nil, fmt.Errorf("incomplete SSH files: %w", ErrActivity)
	}

	mounts := []dockermount.Mount{{
		Type: dockermount.TypeBind, Source: self.identity.PrivatePath,
		Target: path.Join(svc.SSHDir, "id_ed25519"), ReadOnly: true,
	}}
	for i, name := range publicNames {
		mounts = append(mounts, dockermount.Mount{
			Type: dockermount.TypeBind, Source: written.Paths[i], Target: path.Join(svc.SSHDir, name), ReadOnly: true,
		})
	}

	return mounts, nil
}

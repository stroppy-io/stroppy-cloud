package bind

import (
	"fmt"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// RoleNeed is a role of the stand as a launch has to fill it: how many
// machines it counts, whether it generates the load, and its disks.
type RoleNeed struct {
	Key       string     `json:"key"`
	Count     int        `json:"count"`
	Generator bool       `json:"generator,omitempty"`
	Disks     []DiskNeed `json:"disks"`
}

// DiskNeed is a disk of a role: what the workload needs of it (zero: the
// launch has to size it) and its class.
type DiskNeed struct {
	Key    string  `json:"key"`
	NeedGB float64 `json:"need_gb,omitempty"`
	Class  string  `json:"class,omitempty"`
}

// Declare is what the stand asks of a launch on these inputs, read with the
// machines the binding gives so far (env.machine): the roles to give a
// machine and the disks to size. Nothing is bound, nothing refused.
func Declare(
	thread *starlark.Thread, test *abi.Test, inputs starlark.Value, profile Profile,
	stands map[string]spec.BroughtStand, binding spec.Binding,
) ([]RoleNeed, error) {
	given := RoleMachines(binding, stands)

	env, err := decl.Env(profile.Provider, profile.Name, profile.Region, profile.RunID, profile.DiskClasses,
		func(role string) decl.RoleMachine { return given[role] })
	if err != nil {
		return nil, err
	}

	decls, err := starlark.Call(thread, test.Stand, starlark.Tuple{inputs, env}, nil)
	if err != nil {
		return nil, fmt.Errorf("stand: %w", err)
	}

	stand, err := decl.StandOf(decls)
	if err != nil {
		return nil, err
	}

	out := make([]RoleNeed, 0, len(stand.Roles))

	for _, role := range stand.Roles {
		count, err := decl.RoleCount(thread, role, inputs)
		if err != nil {
			return nil, err
		}

		// A role counted to no machines asks the launch for none.
		if count == 0 {
			continue
		}

		disks := make([]DiskNeed, 0, len(role.Disks))

		for _, disk := range role.Disks {
			need := DiskNeed{Key: disk.Key, Class: disk.Cls}

			if !builtins.IsNone(disk.Need) {
				if need.NeedGB, err = decl.DiskGB(thread, disk.Need, inputs); err != nil {
					return nil, fmt.Errorf("role %q: disk %q: %w", role.Key, disk.Key, err)
				}
			}

			disks = append(disks, need)
		}

		out = append(out, RoleNeed{Key: role.Key, Count: count, Generator: role.Load, Disks: disks})
	}

	return out, nil
}

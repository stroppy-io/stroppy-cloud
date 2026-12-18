// Package bindtest helps tests of the packages that launch a test: it
// orders one machine for every role a stand declares, as a launch must.
package bindtest

import (
	"fmt"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The machine a test orders when the machine is not its point.
const (
	referenceVCPU  = 4
	referenceRAMGB = 16
)

// Reference is the machine a test orders when the machine is not its point.
func Reference() spec.MachineBinding {
	return spec.MachineBinding{VCPU: referenceVCPU, RAMGB: referenceRAMGB}
}

// Every is the binding with the machine ordered for every role of the stand
// the inputs declare that the binding neither orders nor takes from a stand.
// The stand reads env.machine as the launch would give it.
func Every(
	thread *starlark.Thread, test *abi.Test, inputs starlark.Value, provider string,
	binding spec.Binding, machine spec.MachineBinding,
) (spec.Binding, error) {
	env, err := decl.Env(provider, "test", "", "", nil, func(string) decl.RoleMachine {
		return decl.RoleMachine{VCPU: machine.VCPU, RAMGB: machine.RAMGB}
	})
	if err != nil {
		return spec.Binding{}, fmt.Errorf("env: %w", err)
	}

	decls, err := starlark.Call(thread, test.Stand, starlark.Tuple{inputs, env}, nil)
	if err != nil {
		return spec.Binding{}, fmt.Errorf("stand: %w", err)
	}

	stand, err := decl.StandOf(decls)
	if err != nil {
		return spec.Binding{}, fmt.Errorf("stand: %w", err)
	}

	out := binding
	out.Machines = make(map[string]spec.MachineBinding, len(stand.Roles))

	for role, ordered := range binding.Machines {
		out.Machines[role] = ordered
	}

	for _, role := range stand.Roles {
		_, onStand := binding.Stands[role.Key]
		if _, given := out.Machines[role.Key]; !given && !onStand {
			out.Machines[role.Key] = machine
		}
	}

	return out, nil
}

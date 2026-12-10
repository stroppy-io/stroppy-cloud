package bind

import (
	"errors"
	"fmt"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

var (
	ErrDedicatedContainer = errors.New("container privileges and clock sync require a new disposable machine")
	ErrTLSContainer       = errors.New("a member of a run's TLS group needs a container this run creates")
)

// CheckContainerRequirements checks the exact placement before the admission
// queue or interpreter creates any resources.
func CheckContainerRequirements(input *spec.PackRun, bound *Bound) error {
	disposable := input.Keep.Std() == 0 && input.KeepStand == "" && input.Stand == nil
	check := func(key string, selector *abi.Selector, ulimits map[string]int64, options []string, member abi.TLS) error {
		if abi.RequiresDedicatedMachine(ulimits, options) {
			if err := requireDisposable(bound, disposable, key, selector); err != nil {
				return err
			}
		}

		return requireCreated(bound, key, selector, member)
	}

	for _, svc := range bound.Stand.Services {
		if err := check(svc.Key, svc.On, svc.Ulimits, svc.SecurityOpt, svc.TLS); err != nil {
			return err
		}
	}

	for _, job := range bound.Stand.Jobs {
		if err := check(job.Key, job.On, job.Ulimits, job.SecurityOpt, job.TLS); err != nil {
			return err
		}
	}

	for _, setting := range bound.Stand.Hosts {
		if setting.Kind == "clock_sync" {
			if err := requireDisposable(bound, disposable, "clock sync", setting.On); err != nil {
				return err
			}
		}
	}

	return nil
}

func requireDisposable(bound *Bound, disposable bool, key string, selector *abi.Selector) error {
	if !disposable {
		return refused(spec.BindContainersDisposable, map[string]string{paramKey: key},
			fmt.Errorf("%s: %w", key, ErrDedicatedContainer))
	}

	for _, machine := range resolve(selector, bound) {
		if machine.Brought != nil || machine.Reuse {
			return refused(spec.BindContainersDisposable, map[string]string{paramKey: key, paramMachine: machine.Name},
				fmt.Errorf("%s on %s: %w", key, machine.Name, ErrDedicatedContainer))
		}
	}

	return nil
}

// requireCreated refuses a TLS member on a reused machine: its services
// keep the certificates of an earlier run, and nothing is mounted into a
// container that is already up. A brought machine takes the certificates as
// a created one does: its agent writes them, and this run creates the
// containers they are mounted into.
func requireCreated(bound *Bound, key string, selector *abi.Selector, member abi.TLS) error {
	if member.IsZero() {
		return nil
	}

	for _, machine := range resolve(selector, bound) {
		if machine.Reuse {
			return refused(spec.BindTLSContainer, map[string]string{paramKey: key, paramMachine: machine.Name},
				fmt.Errorf("%s on %s: %w", key, machine.Name, ErrTLSContainer))
		}
	}

	return nil
}

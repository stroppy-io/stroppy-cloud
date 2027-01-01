package packrun

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A test measures the stand it was given. A service restarts by itself and a
// cluster goes on without a member, so the load alone does not tell that the
// stand changed under it: the run reads the containers of the system before
// the test and right after it.

// How long a machine may take to answer for its containers, an agent that
// lost the server for a while included, and how long one reading may take.
const (
	standingTimeout = 10 * time.Minute
	statesTimeout   = time.Minute
)

// ErrServiceDied is a service of the system that did not live through the
// test.
var ErrServiceDied = errors.New("the service stopped or restarted during the test")

// part is a container of the system under test.
type part struct {
	service, machine, container string
}

// onlyReads tells a service that reads others for their metrics: it gives
// metrics and nothing on the stand talks to it. Its restart leaves a gap in a
// chart, not another system.
func (r *run) onlyReads(svc *abi.Service) bool {
	if svc.Scrape == "" {
		return false
	}

	for _, link := range r.bound.Stand.Links {
		if link.To.Kind == kindService && link.To.Key == svc.Key {
			return false
		}
	}

	return true
}

// system lists the containers the test depends on, by machine.
func (r *run) system() map[string][]part {
	parts := map[string][]part{}

	for _, svc := range r.bound.Stand.Services {
		if r.onlyReads(svc) {
			continue
		}

		for _, machine := range r.machinesOf(svc.On) {
			container := spec.ContainerName(r.in.RunID, machine.Name+"-"+svc.Key)
			if kept, found := r.reuseOf(svc, machine.Name); found {
				container = kept.Name
			}

			parts[machine.Name] = append(parts[machine.Name], part{
				service: svc.Key, machine: machine.Name, container: container,
			})
		}
	}

	return parts
}

// standing reads the state of every container of the system, each machine on
// its own agent.
func (r *run) standing(ctx pipeline.Context) (map[string]activities.ContainerState, error) {
	var (
		parts  = r.system()
		names  = make([]string, 0, len(parts))
		fns    = make([]func(pipeline.Context) error, 0, len(parts))
		states = map[string]activities.ContainerState{}
	)

	for _, machine := range r.bound.All {
		own := parts[machine.Name]
		if len(own) == 0 {
			continue
		}

		names = append(names, machine.Name)
		fns = append(fns, func(gctx pipeline.Context) error {
			found, err := r.statesOf(gctx, machine.Name, own)
			if err != nil {
				return err
			}

			for _, state := range found {
				states[state.Container] = state
			}

			return nil
		})
	}

	return states, parallel(ctx, names, fns)
}

// statesOf asks one machine, and gives up on it past standingTimeout: a
// machine that is gone never takes the question.
func (r *run) statesOf(ctx pipeline.Context, machine string, parts []part) ([]activities.ContainerState, error) {
	containers := make([]string, 0, len(parts))
	for _, one := range parts {
		containers = append(containers, one.container)
	}

	bounded, cancel := workflow.WithCancel(ctx.Context)
	defer cancel()

	workflow.Go(bounded, func(gctx workflow.Context) {
		if workflow.NewTimer(gctx, standingTimeout).Get(gctx, nil) == nil {
			cancel()
		}
	})

	result, err := activity.Activity(
		pipeline.Context{Context: bounded},
		r.agentOfMachine(machine),
		activity.Fn(activities.NameContainerStates, activities.ContainerStates, activities.ContainerStatesRequest{
			Containers: containers,
		}),
		activity.WithTimeout(statesTimeout),
	)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("containers of %s: %w", machine, err)
		}

		r.lost[machine] = true

		return nil, platform(spec.FailAgent, err, "", map[string]string{wordMachine: machine})
	}

	return result.States, nil
}

// stillStanding fails the run when the system is not the one the test began
// on.
func (r *run) stillStanding(ctx pipeline.Context, before map[string]activities.ContainerState) error {
	after, err := r.standing(ctx)
	if err != nil {
		return err
	}

	parts := r.system()

	for _, machine := range r.bound.All {
		for _, one := range parts[machine.Name] {
			now := after[one.container]
			if now.Running && now.StartedAt == before[one.container].StartedAt {
				continue
			}

			params := map[string]string{
				kindService: one.service, wordMachine: one.machine, "exit_code": strconv.Itoa(now.ExitCode),
			}
			if now.OOMKilled {
				params["reason"] = "out of memory"
			}

			died := fmt.Errorf("%s on %s: %w", one.service, one.machine, ErrServiceDied)

			return platform(spec.FailServiceDied, died, "", params)
		}
	}

	return nil
}

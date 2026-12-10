package packrun

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// netcheck timing, as the old run's.
const (
	netProbeDial    = 3 * time.Second
	netProbeWindow  = 60 * time.Second
	netProbeTimeout = 2 * time.Minute
)

// netcheck verifies every declared link: from reaches to (the service's
// port, or the machine's ssh). A failed path ends the deploy after the
// snapshots of both ends.
func (r *run) netcheck(ctx pipeline.Context) error {
	sources := map[string][]activities.NetTarget{}

	for _, link := range r.bound.Stand.Links {
		for _, machine := range r.machinesOfNamed(link.From) {
			sources[machine.Name] = append(sources[machine.Name], r.targetsOf(link.To)...)
		}
	}

	names := slices.Sorted(maps.Keys(sources))
	fns := make([]func(pipeline.Context) error, 0, len(names))
	results := make([][]activities.NetPairResult, len(names))

	for i, machine := range names {
		targets := sources[machine]
		index := i

		fns = append(fns, func(gctx pipeline.Context) error {
			res, err := activity.Activity(
				gctx,
				r.agentOfMachine(machine),
				activity.Fn(activities.NameNetProbe, activities.NetProbe,
					activities.NetProbeRequest{Targets: targets, DialTimeout: netProbeDial, Window: netProbeWindow}),
				activity.WithGuarantee(activity.AtMostOnce),
				activity.WithTimeout(netProbeTimeout),
			)
			if err != nil {
				// The check could not run: unknown paths are a warning.
				gctx.Logger().Warn("net probe did not run", wordMachine, machine, wordError, err)

				return nil
			}

			results[index] = res.Pairs

			return nil
		})
	}

	_ = parallel(ctx, names, fns) // every path records its outcome

	// The failed paths as the server reads them: each with the machine
	// that dialed it.
	var failed []activities.NetPath

	for i, pairs := range results {
		for _, pair := range pairs {
			if pair.Outcome != activities.NetOK {
				failed = append(failed, activities.PathOf(names[i], pair))
			}
		}
	}

	events.Emit(ctx, events.NetworkChecked, events.Payload{
		"stage": "deploy", "total": countPairs(results), "failed": len(failed), "critical": len(failed), "pairs": failed,
	})

	if len(failed) == 0 {
		return nil
	}

	r.snapshotPairs(ctx, failed)

	return platform(spec.FailLink, fmt.Errorf("%w: %s", ErrLinkUnreachable, describe(failed)), "",
		map[string]string{"from": failed[0].From, "to": failed[0].To})
}

// machinesOfNamed are the bound machines a link's end names: a role's, a
// service's or job's machines, a selector's.
func (r *run) machinesOfNamed(named abi.Named) []*bind.Machine {
	switch named.Kind {
	case wordRole:
		return r.bound.Roles[named.Key]
	case kindService:
		if svc := r.serviceOf(named.Key); svc != nil {
			return r.machinesOf(svc.On)
		}
	case kindJob:
		if job := r.jobOf(named.Key); job != nil {
			return r.machinesOf(job.On)
		}
	}

	return nil
}

// targetsOf is what a link's `to` end dials: the service's machines on its
// first port, or the role's machines on ssh.
func (r *run) targetsOf(named abi.Named) []activities.NetTarget {
	targets := make([]activities.NetTarget, 0, len(r.machinesOfNamed(named)))

	port := probePort

	if named.Kind == kindService {
		if svc := r.serviceOf(named.Key); svc != nil && len(svc.Ports) > 0 {
			port = svc.Ports[0]
		}
	}

	for _, machine := range r.machinesOfNamed(named) {
		targets = append(targets, activities.NetTarget{
			Machine: machine.Name, Address: machine.Value.IP, Port: port, Critical: true,
		})
	}

	return targets
}

// countPairs is the number of probed paths.
func countPairs(results [][]activities.NetPairResult) int {
	total := 0

	for _, pairs := range results {
		total += len(pairs)
	}

	return total
}

// describe names the failed paths for the failure.
func describe(failed []activities.NetPath) string {
	parts := make([]string, 0, len(failed))
	for i := range failed {
		path := &failed[i]
		parts = append(parts, fmt.Sprintf("%s -> %s:%d (%s)", path.From, path.To, path.Port, path.Outcome))
	}

	return strings.Join(parts, "; ")
}

// snapshotPairs takes the network state of both ends of the failed paths.
func (r *run) snapshotPairs(ctx pipeline.Context, failed []activities.NetPath) {
	ends := map[string]bool{}

	for i := range failed {
		ends[failed[i].From] = true
		ends[failed[i].To] = true
	}

	names := slices.Sorted(maps.Keys(ends))
	fns := make([]func(pipeline.Context) error, 0, len(names))

	for _, name := range names {
		fns = append(fns, func(gctx pipeline.Context) error {
			_, err := activity.Activity(
				gctx,
				r.agentOfMachine(name),
				activity.Fn(
					activities.NameNetSnapshot,
					activities.NetSnapshot,
					activities.NetSnapshotRequest{
						Label:   "probe-" + name,
						Machine: name,
						Context: []string{describe(failed)},
					},
				),
				activity.WithTimeout(snapshotTimeout),
			)

			return fmt.Errorf("%w: %w", ErrActivity, err)
		})
	}

	_ = parallel(ctx, names, fns) // the snapshots are evidence
}

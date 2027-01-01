package packrun

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/artifact"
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

// netcheck verifies the stand's paths: every declared link dials its
// service's serving port (the first it declares, or the machine's ssh) and
// must pass; every other port of every service is dialed from every other
// machine softly — a port only some nodes open (a master, a monitor) would
// otherwise fail a sound stand — and a soft path that fails is a warning in
// the report, as the old run checked the whole matrix. A failed link ends
// the deploy after the snapshots of both ends.
func (r *run) netcheck(ctx pipeline.Context) error {
	sources := r.netPlan()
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
	// that dialed it, the links' first.
	var failed, critical []activities.NetPath

	for i, pairs := range results {
		for _, pair := range pairs {
			if pair.Outcome == activities.NetOK {
				continue
			}

			path := activities.PathOf(names[i], pair)
			if path.Critical {
				critical = append(critical, path)
			} else {
				failed = append(failed, path)
			}
		}
	}

	r.net.stage, r.net.total = "deploy", countPairs(results)
	r.net.failed = slices.Concat(critical, failed)

	if len(r.net.failed) > 0 {
		r.snapshotPairs(ctx, r.net.failed)
	}

	r.emitNet(ctx)

	if len(failed) > 0 {
		ctx.Logger().Warn("network paths outside the stand's links do not pass", "paths", describe(failed))
	}

	if len(critical) == 0 {
		return nil
	}

	return platform(spec.FailLink, fmt.Errorf("%w: %s", ErrLinkUnreachable, describe(critical)), "",
		map[string]string{"from": critical[0].From, "to": critical[0].To})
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

// netPlan is what each machine dials, by machine: the serving ports of its
// links, critical, then every port of every service on another machine,
// soft. A path both ways is critical.
func (r *run) netPlan() map[string][]activities.NetTarget {
	sources := map[string][]activities.NetTarget{}
	add := func(from string, target activities.NetTarget) {
		for i, known := range sources[from] {
			if known.Machine == target.Machine && known.Port == target.Port {
				sources[from][i].Critical = known.Critical || target.Critical
				sources[from][i].Local = known.Local && target.Local

				return
			}
		}

		sources[from] = append(sources[from], target)
	}

	for _, link := range r.bound.Stand.Links {
		for _, machine := range r.machinesOfNamed(link.From) {
			for _, target := range r.targetsFrom(link, machine.Name) {
				add(machine.Name, target)
			}
		}
	}

	everyone := r.boundMachines()

	for _, svc := range r.bound.Stand.Services {
		for _, to := range r.machinesOf(svc.On) {
			for _, port := range svc.Ports {
				for _, from := range everyone {
					if from.Name != to.Name {
						add(from.Name, activities.NetTarget{
							Machine: to.Name, Address: to.Value.IP, Port: port, Container: svc.Key,
						})
					}
				}
			}
		}
	}

	return sources
}

// targetsFrom is what a machine dials for a link: every instance the link
// reaches from it, on the port the link names.
func (r *run) targetsFrom(link *abi.Link, from string) []activities.NetTarget {
	targets := slices.DeleteFunc(r.targetsOf(link.To), func(target activities.NetTarget) bool {
		return !linkReaches(link, from, target.Machine)
	})

	for i := range targets {
		targets[i].Port = cmp.Or(link.Port, targets[i].Port)
		targets[i].Local = link.Local
	}

	return targets
}

// boundMachines are the run's machines, each once, by name.
func (r *run) boundMachines() []*bind.Machine {
	byName := map[string]*bind.Machine{}

	for _, key := range slices.Sorted(maps.Keys(r.bound.Roles)) {
		for _, machine := range r.bound.Roles[key] {
			byName[machine.Name] = machine
		}
	}

	out := make([]*bind.Machine, 0, len(byName))
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		out = append(out, byName[name])
	}

	return out
}

// targetsOf is what a link's `to` end dials: the service's machines on its
// serving port, or the role's machines on ssh.
func (r *run) targetsOf(named abi.Named) []activities.NetTarget {
	port, container := probePort, ""

	if named.Kind == kindService {
		if svc := r.serviceOf(named.Key); svc != nil && len(svc.Ports) > 0 {
			port, container = svc.Ports[0], svc.Key
		}
	}

	machines := r.machinesOfNamed(named)
	targets := make([]activities.NetTarget, 0, len(machines))

	for _, machine := range machines {
		targets = append(targets, activities.NetTarget{
			Machine: machine.Name, Address: machine.Value.IP, Port: port, Container: container, Critical: true,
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

// netReport is the run's connectivity as the server reads it from
// network.checked: the last report replaces the earlier ones, so each one
// carries every path and every snapshot so far.
type netReport struct {
	stage  string
	total  int
	failed []activities.NetPath
	snaps  []netSnap
	// handles are the snapshots' records, handed to the stand with the
	// saved files after the phases (keep): a transfer needs the run's own
	// context, which a phase cannot block on.
	handles []pipeline.Resource[pipeline.ArtifactState]
}

// netSnap is a published network snapshot of a machine.
type netSnap struct {
	Machine  string `json:"machine"`
	Artifact string `json:"artifact"`
}

// emitNet reports the connectivity and the snapshots so far.
func (r *run) emitNet(ctx pipeline.Context) {
	critical := 0

	for i := range r.net.failed {
		if r.net.failed[i].Critical {
			critical++
		}
	}

	events.Emit(ctx, events.NetworkChecked, events.Payload{
		"stage": r.net.stage, "total": r.net.total, "failed": len(r.net.failed), "critical": critical,
		"pairs": r.net.failed, "snapshots": r.net.snaps,
	})
}

// snapshotPairs takes the network state of both ends of the failed paths.
func (r *run) snapshotPairs(ctx pipeline.Context, failed []activities.NetPath) {
	involved := map[string][]string{}
	line := describe(failed)

	for i := range failed {
		involved[failed[i].From] = []string{line}
		involved[failed[i].To] = []string{line}
	}

	r.capture(ctx, "probe", slices.Sorted(maps.Keys(involved)), involved)
}

// snapshotAll takes the network state of every machine of the run that has
// no snapshot yet, under the label, and reports them: after a failure the
// kernel log and the network name what the run's own error cannot (an OOM
// kill, a disk error, a dropped link); after a completed run the warnings
// and disk use at its end.
func (r *run) snapshotAll(ctx pipeline.Context, label, reason string) {
	if r.infra == nil || r.ctx.Err() != nil {
		return
	}

	taken := map[string]bool{}
	for _, snap := range r.net.snaps {
		taken[snap.Machine] = true
	}

	involved := map[string][]string{}
	names := make([]string, 0, len(r.infra.Order))

	for _, name := range r.infra.Order {
		if !taken[name] && !r.lost[name] {
			names = append(names, name)
			involved[name] = []string{reason}
		}
	}

	if len(names) == 0 {
		return
	}

	r.capture(ctx, label, names, involved)
	r.emitNet(ctx)
}

// capture snapshots the machines, each on its own agent, and uploads every
// snapshot as an artifact the stand keeps (keep): the machines go with the
// run. The snapshots are evidence: one that fails
// is a warning, never the run's failure.
func (r *run) capture(ctx pipeline.Context, label string, names []string, involved map[string][]string) {
	paths := make([]string, len(names))
	fns := make([]func(pipeline.Context) error, 0, len(names))

	for i, name := range names {
		fns = append(fns, func(gctx pipeline.Context) error {
			res, err := activity.Activity(
				gctx,
				r.agentOfMachine(name),
				activity.Fn(activities.NameNetSnapshot, activities.NetSnapshot, activities.NetSnapshotRequest{
					Label: label + "-" + name, Machine: name, Context: involved[name],
				}),
				activity.WithGuarantee(activity.AtMostOnce),
				activity.WithTimeout(snapshotTimeout),
			)
			if err != nil {
				gctx.Logger().Warn("network snapshot failed", wordMachine, name, wordError, err)

				return nil
			}

			paths[i] = res.Path

			return nil
		})
	}

	_ = parallel(ctx, names, fns) // every snapshot reports its own failure

	for i, name := range names {
		if paths[i] == "" {
			continue
		}

		artifactName := spec.SnapshotArtifactName(r.in.RunID, label, name)
		// The record lives in the run's context, not the phase's: the upload
		// outlives a phase that ends with the failure.
		handle := pipeline.NewArtifact(r.ctx, artifactName, artifact.FromAgentFile(r.agentOfMachine(name), paths[i]))

		if _, err := handle.TryReady(ctx); err != nil {
			ctx.Logger().Warn("network snapshot upload failed", wordMachine, name, wordError, err)

			continue
		}

		r.net.handles = append(r.net.handles, handle)
		r.net.snaps = append(r.net.snaps, netSnap{Machine: name, Artifact: "artifact/" + artifactName})
	}
}

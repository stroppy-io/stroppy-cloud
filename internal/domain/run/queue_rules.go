package run

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/settings"
	pipelinespec "github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// instanceQuota is the provider's quota of machines.
const instanceQuota = "compute.instances.count"

// QueueRules is the port of what the tenant told its queue.
type QueueRules interface {
	QueueRules(ctx context.Context, tenantID uuid.UUID) (settings.Queue, error)
	// PauseQueue pauses the queue after failures in a row.
	PauseQueue(ctx context.Context, tenantID uuid.UUID) error
}

// readRules reads the tenant's rules under the tenant lock and pauses the
// queue when the runs that ended last all failed.
func (s *Service) readRules(ctx context.Context, tenantID uuid.UUID) (settings.Queue, error) {
	rules, err := s.rules.QueueRules(ctx, tenantID)
	if err != nil || rules.Pause != settings.NotPaused || rules.StopAfterFailures == 0 {
		return rules, err
	}

	failed, err := s.repo.FailedAmongLast(ctx, tenantID, rules.CountsFrom, rules.StopAfterFailures)
	if err != nil || failed < rules.StopAfterFailures {
		return rules, err
	}

	rules.Pause = settings.PausedByFailures

	return rules, s.rules.PauseQueue(ctx, tenantID)
}

// pauseWait is what a paused queue answers every run.
func pauseWait(reason settings.PauseReason) Queue {
	switch reason {
	case settings.PausedByUser:
		return Queue{WaitingFor: WaitPaused}
	case settings.PausedByFailures:
		return Queue{WaitingFor: WaitFailures}
	case settings.NotPaused:
	}

	return Queue{}
}

// going counts the runs of every limited system, by its name in lower case.
type going struct {
	limits map[string]settings.AtOnce
	runs   map[string]int
}

func newGoing(limits []settings.AtOnce, runs [][]string) *going {
	counted := &going{limits: make(map[string]settings.AtOnce, len(limits)), runs: map[string]int{}}
	for _, limit := range limits {
		counted.limits[strings.ToLower(limit.System)] = limit
	}

	for _, systems := range runs {
		counted.add(systems)
	}

	return counted
}

func (g *going) add(systems []string) {
	for _, system := range systems {
		g.runs[strings.ToLower(system)]++
	}
}

// wait names the first system of a run that has no place left.
func (g *going) wait(systems []string) Queue {
	for _, system := range systems {
		key := strings.ToLower(system)
		if limit, limited := g.limits[key]; limited && g.runs[key] >= limit.Runs {
			return Queue{WaitingFor: WaitAtOnce, Detail: system}
		}
	}

	return Queue{}
}

// creating counts the machines being created: those of every admitted run
// whose stand is not up yet.
type creating struct {
	// limit of 0 holds nothing.
	limit    int
	machines int
	// waited: a stand already waits for its turn, the ones behind it do too.
	waited bool
}

// wait holds a stand that does not fit the limit whole. One over the limit
// is created when no other is, or it would wait forever.
func (c *creating) wait(demand *pipelinespec.Run) Queue {
	machines := orderedMachines(demand)
	if c.limit == 0 || machines == 0 {
		return Queue{}
	}

	if c.waited || (c.machines > 0 && c.machines+machines > c.limit) {
		c.waited = true

		return Queue{WaitingFor: WaitCreating}
	}

	return Queue{}
}

func (c *creating) add(demand *pipelinespec.Run) { c.machines += orderedMachines(demand) }

// orderedMachines is how many machines a run has the provider create.
func orderedMachines(demand *pipelinespec.Run) int {
	if demand.Resume != nil {
		return 0
	}

	return len(demand.Machines)
}

// systemsOf is what a run has under test.
func systemsOf(r *Run) []string {
	if r.Snapshot.Pack == nil || r.Snapshot.Pack.Topology == nil {
		return nil
	}

	parts := r.Snapshot.Pack.Topology.System
	names := make([]string, 0, len(parts))

	for _, part := range parts {
		names = append(names, part.Name)
	}

	return names
}

// spareWait holds a run that fits the quota of machines only by taking the
// ones the queue leaves free.
func spareWait(quotas []provider.Quota, held []pipelinespec.Run, demand *pipelinespec.Run, spare int) Queue {
	if spare == 0 {
		return Queue{}
	}

	for _, quota := range quotas {
		if !strings.EqualFold(quota.Name, instanceQuota) || quota.Limit < 0 {
			continue
		}

		quota.Limit -= float64(spare)
		if short, _ := quotaShortfall([]provider.Quota{quota}, held, *demand); short != nil {
			return Queue{WaitingFor: WaitSpareMachines, Need: short.need, Free: short.free, Unit: quota.Unit}
		}
	}

	return Queue{}
}

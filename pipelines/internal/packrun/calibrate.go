package packrun

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The measurement's clocks: the tools get a quarter of an hour; the
// bandwidth probe runs five seconds after its server had two to start.
const (
	calibJobTimeout  = 15 * time.Minute
	bandwidthSeconds = 5
	serverStartWait  = 2 * time.Second
	// stealPercentile is the share of the noise a run is judged on.
	stealPercentile = 0.95
)

// initReports opens the stand's machine reports: the machine the launch
// ordered (vCPU, RAM, platform) or a brought one's facts, and the disks as
// the stand declared them; the identity and the measurement follow.
func (r *run) initReports() {
	r.reports = make(map[string]*spec.MachineReport, len(r.bound.All))

	defaultPlatform := provider.Builtin()[string(r.in.Provider.Kind)].Platform

	for _, machine := range r.bound.All {
		platform := machine.Platform
		if platform == "" && machine.Brought == nil {
			platform = defaultPlatform
		}

		classes := make([]string, 0, len(machine.Role.Disks))
		for _, disk := range machine.Role.Disks {
			if disk.Cls != "" {
				classes = append(classes, disk.Cls)
			}
		}

		sort.Strings(classes)

		r.reports[machine.Name] = &spec.MachineReport{
			Role: machine.Role.Key, Name: machine.Name, VCPU: machine.CPU, RAMGB: machine.RAMGB,
			Platform: platform, DiskClasses: classes,
		}
	}
}

// measure runs the tools on a machine — unless the stand's cache has a
// measurement of this version — and counts its index and effective class.
// A measurement that fails is the platform's loss, not the test's: it is
// logged and the machine reports no calibration.
func (r *run) measure(ctx pipeline.Context, machine *bind.Machine) {
	report := r.reports[machine.Name]

	cached, found := r.in.Calibs[machine.Name]
	if found && cached.Version == r.in.Calibration.Version && cached.CPUMT > 0 {
		cached.Cached = true
		report.Calib = &cached

		return
	}

	agent := r.agentOfMachine(machine.Name)

	before, err := r.hostStat(ctx, agent)
	if err != nil {
		r.ctx.Logger().Warn("calibration: /proc/stat before", wordMachine, machine.Name, wordError, err.Error())

		return
	}

	seconds := r.in.Calibration.Seconds
	job := activities.CalibJob(r.in.Calibration.Image, dataPath(machine), activities.Seconds{
		CPU: seconds.CPU, Memory: seconds.Memory, DiskRand: seconds.DiskRand, DiskSeq: seconds.DiskSeq,
	})

	output, err := activity.Activity(ctx, agent, dockerlib.Job(job),
		activity.WithTimeout(calibJobTimeout), activity.WithHeartbeat(time.Minute))
	if err != nil {
		r.ctx.Logger().Warn("calibration: the tools did not run", wordMachine, machine.Name, wordError, err.Error())

		return
	}

	after, err := r.hostStat(ctx, agent)
	if err != nil {
		r.ctx.Logger().Warn("calibration: /proc/stat after", wordMachine, machine.Name, wordError, err.Error())

		return
	}

	measured, err := activities.ParseCalib(output.Stdout)
	if err != nil {
		r.ctx.Logger().Warn("calibration: the tools did not answer",
			wordMachine, machine.Name, wordError, fmt.Sprintf("%s: exit %d", err, output.ExitCode))

		return
	}

	steal, err := activities.StealPct(before, after)
	if err != nil {
		r.ctx.Logger().Warn("calibration: steal", wordMachine, machine.Name, wordError, err.Error())
	}

	calib := spec.Calib{
		Version: r.in.Calibration.Version, CPUST: measured.CPUST, CPUMT: measured.CPUMT, MemGBps: measured.MemGBps,
		DiskIOPS: measured.DiskIOPS, DiskMBps: measured.DiskMBps, StealPct: steal, MeasuredAt: workflow.Now(ctx.Context),
	}
	calib = calib.WithIndex(r.in.Lineup, r.in.Calibration.ReferenceVCPU)
	report.Calib = &calib

	events.Emit(ctx, MachineMeasured, events.Payload{
		wordMachine: machine.Name, "index": calib.Index, "class": calib.EffectiveClass, "cpu_mt": calib.CPUMT,
	})
}

// dataPath is where a machine's first data disk is mounted: where its disk
// is measured; a machine without one is measured on its boot disk.
func dataPath(machine *bind.Machine) string {
	for _, disk := range machine.Role.Disks {
		if disk.Mount != "" {
			return disk.Mount
		}
	}

	return ""
}

// bandwidth measures the links of the stand between the roles' first
// machines: iperf3's server on one end, its client on the other. A link
// whose ends are one machine is not measured, and the links between the
// same two machines are one measurement.
func (r *run) bandwidth(ctx pipeline.Context) {
	measured := map[[2]string]bool{}

	for _, link := range r.bound.Stand.Links {
		from, target := r.firstOf(link.From), r.firstOf(link.To)
		if link.Local || from == nil || target == nil || from.Name == target.Name {
			continue
		}

		pair := [2]string{from.Name, target.Name}
		if measured[pair] {
			continue
		}

		measured[pair] = true

		gbps, err := r.probeBandwidth(ctx, from, target)
		if err != nil {
			r.ctx.Logger().Warn("calibration: bandwidth", "from", from.Name, "target", target.Name, wordError, err.Error())

			continue
		}

		r.links = append(r.links, spec.LinkSpeed{From: from.Role.Key, To: target.Role.Key, Gbps: gbps})
	}
}

// probe is one link's measurement.
func (r *run) probeBandwidth(ctx pipeline.Context, from, target *bind.Machine) (float64, error) {
	image := r.in.Calibration.Image

	workflow.Go(ctx.Context, func(gctx workflow.Context) {
		_, _ = activity.Activity(pipeline.Context{Context: gctx}, r.agentOfMachine(target.Name),
			dockerlib.Job(activities.IperfServerJob(image, bandwidthSeconds+int(serverStartWait/time.Second)+bandwidthSeconds)),
			activity.WithTimeout(calibJobTimeout))
	})

	if err := workflow.Sleep(ctx.Context, serverStartWait); err != nil {
		return 0, fmt.Errorf("iperf3 server start: %w", err)
	}

	client, err := activity.Activity(ctx, r.agentOfMachine(from.Name),
		dockerlib.Job(activities.IperfJob(image, target.Value.IP, iperfPort, bandwidthSeconds)),
		activity.WithTimeout(calibJobTimeout))
	if err != nil {
		return 0, fmt.Errorf("iperf3: %w", err)
	}

	return activities.ParseGbps(client.Stdout)
}

// iperfPort is iperf3's port.
const iperfPort = 5201

// firstOf is the first machine a link's end names.
func (r *run) firstOf(named abi.Named) *bind.Machine {
	machines := r.machinesOfNamed(named)
	if len(machines) == 0 {
		return nil
	}

	return machines[0]
}

// readFacts reads a machine's identity from its agent's record: a read
// that fails costs the report its identity, never the run.
func (r *run) readFacts(ctx pipeline.Context, name string, agent pipeline.Agent) {
	var facts spec.MachineFacts

	err := workflow.ExecuteActivity(workflow.WithActivityOptions(ctx.Context, runQueue(ctx, factsTimeout)),
		activities.NameMachineFacts, activities.FactsRequest{Agent: string(agent.AgentId())}).Get(ctx.Context, &facts)
	if err != nil {
		r.ctx.Logger().Warn("facts", wordMachine, name, wordError, err.Error())

		return
	}

	r.reports[name].Facts = &facts
}

// noiseSpan is the longest stretch of steal one activity samples; the first
// stretch is two intervals and every next one doubles up to it. A short
// test is read often, a long one costs its run's history a stretch, not a
// reading; when the test ends, the open stretch is lost, so it is never
// longer than the test's own length could make it matter.
const noiseSpan = 5 * time.Minute

// noiseGrace is how long a stretch may take past its span.
const noiseGrace = time.Minute

// noiseGrowth is how the stretches grow: the first is this many intervals,
// and every next one is this many times the one before.
const noiseGrowth = 2

// hostStat reads /proc/stat on a machine.
func (r *run) hostStat(ctx pipeline.Context, agent pipeline.Agent) (activities.CPUStat, error) {
	stat := activity.Fn(activities.NameHostStat, activities.HostStat, activities.StatRequest{})

	reading, err := activity.Activity(ctx, agent, stat, r.agentOptions()...)
	if err != nil {
		return reading, fmt.Errorf("%w: %w", ErrActivity, err)
	}

	return reading, nil
}

// factsTimeout bounds the read of an agent's record.
const factsTimeout = time.Minute

// armNoise polls every machine's steal while the test runs; stopNoise ends it.
func (r *run) armNoise(ctx pipeline.Context) {
	interval := time.Duration(r.in.Calibration.IntervalMS) * time.Millisecond
	if interval <= 0 || r.in.Calibration.StealThreshold <= 0 {
		return
	}

	tctx, cancel := workflow.WithCancel(ctx.Context)
	r.noiseCancel = cancel

	for _, machine := range r.bound.All {
		workflow.Go(tctx, func(gctx workflow.Context) {
			r.pollSteal(pipeline.Context{Context: gctx}, machine, interval)
		})
	}
}

func (r *run) stopNoise() {
	if r.noiseCancel != nil {
		r.noiseCancel()
		r.noiseCancel = nil
	}
}

// pollSteal samples a machine's steal in stretches: each is one activity
// that reads /proc/stat on the machine every interval for the stretch and
// answers the steal between its readings. The run's workflow learns a
// stretch, so a long test writes little to the run's history.
func (r *run) pollSteal(ctx pipeline.Context, machine *bind.Machine, interval time.Duration) {
	agent := r.agentOfMachine(machine.Name)

	for span := noiseGrowth * interval; span <= noiseSpan && ctx.Err() == nil; span = min(noiseGrowth*span, noiseSpan) {
		request := activity.Fn(activities.NameNoiseSample, activities.NoiseSample,
			activities.NoiseSampleRequest{Interval: interval, Span: span})

		sample, err := activity.Activity(ctx, agent, request,
			activity.WithTimeout(span+noiseGrace), activity.WithHeartbeat(longSilence))
		if err != nil {
			return
		}

		r.stealMu.Lock()
		r.steals[machine.Name] = append(r.steals[machine.Name], sample.Steals...)
		r.stealMu.Unlock()
	}
}

// noise is the run's noise: the worst steal p95 of the loaded machines.
func (r *run) noise() spec.Noise {
	var noise spec.Noise

	for name, samples := range r.steals {
		p95 := percentile(samples, stealPercentile)
		if report, found := r.reports[name]; found {
			report.StealP95 = p95
		}

		if report, found := r.reports[name]; found && r.isLoaded(report.Role) && p95 > noise.StealP95 {
			noise.StealP95 = p95
		}
	}

	noise.Noisy = noise.StealP95 > r.in.Calibration.StealThreshold

	return noise
}

// percentile is the value below which a share of the samples lie (the
// nearest sample; an empty set is zero).
func percentile(samples []float64, share float64) float64 {
	if len(samples) == 0 {
		return 0
	}

	sorted := slices.Clone(samples)
	slices.Sort(sorted)

	return sorted[min(len(sorted)-1, int(share*float64(len(sorted))))]
}

// isLoaded tells a role is under load: not a generator (design §10.3:
// generators are no part of the fingerprint nor of the noise).
func (r *run) isLoaded(role string) bool {
	for _, machine := range r.bound.All {
		if machine.Role.Key == role {
			return !machine.Role.Load
		}
	}

	return false
}

// machineReports are the stand's machines by name.
func (r *run) machineReports() []spec.MachineReport {
	out := make([]spec.MachineReport, 0, len(r.reports))
	for _, report := range r.reports {
		out = append(out, *report)
	}

	slices.SortFunc(out, func(a, b spec.MachineReport) int { return strings.Compare(a.Name, b.Name) })

	return out
}

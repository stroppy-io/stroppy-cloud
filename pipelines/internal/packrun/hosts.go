package packrun

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// sysctlDropIn is where the run's kernel parameters land; the index keeps
// several sysctl settings apart.
const sysctlDropIn = "/etc/sysctl.d/90-stroppy-%d.conf"

// unitDir is where the run's systemd units land.
const unitDir = "/etc/systemd/system"

// mkdir is the program that creates a directory on a machine.
const mkdir = "mkdir"

// errUnknownHostSetting is a host setting kind the deploy does not know.
var errUnknownHostSetting = errors.New("unknown host setting")

// The words of the host settings the deploy acts on.
const (
	kindSysctl = "sysctl"
	systemctl  = "systemctl"
)

// hostStep is one action of a host setting: a program with its arguments,
// a file to write, or a sysfs value to read back later. No shell anywhere:
// a value is an argument or a file's content, whatever it contains.
type hostStep struct {
	argv []string
	// file is a write instead of a command.
	file *activities.HostWriteRequest
	// save is a path whose current content is kept for restore.
	save string
	// restore is a saved path whose content is written back.
	restore string
}

// hostRevert is a machine's undo steps, run in reverse at teardown.
type hostRevert struct {
	machine string
	groups  [][]hostStep
}

// planHostSetting is a setting's actions on the machine and the ones that
// undo it, in order. The words were checked when the stand declared them.
func planHostSetting(setting *abi.HostSetting, index int) ([]hostStep, []hostStep, error) {
	switch setting.Kind {
	case "clock_sync":
		return []hostStep{{argv: []string{"/bin/bash", "-ec", spec.ClockSyncScript()}}}, nil, nil
	case kindSysctl:
		dropIn := fmt.Sprintf(sysctlDropIn, index)

		var lines strings.Builder
		for _, key := range slices.Sorted(maps.Keys(setting.Values)) {
			fmt.Fprintf(&lines, "%s = %s\n", key, setting.Values[key])
		}

		return []hostStep{
				{file: &activities.HostWriteRequest{Files: map[string]string{dropIn: lines.String()}}},
				{argv: []string{"sysctl", "--system"}},
			},
			[]hostStep{{argv: []string{"rm", "-f", dropIn}}, {argv: []string{"sysctl", "--system"}}}, nil
	case "sysfs":
		return []hostStep{
				{save: setting.Path},
				{file: &activities.HostWriteRequest{Files: map[string]string{setting.Path: setting.Value}}},
			},
			[]hostStep{
				{restore: setting.Path},
			}, nil
	case "dir":
		mode := setting.Mode
		if mode == "" {
			mode = "0755"
		}

		apply := []hostStep{{argv: []string{mkdir, "-p", "-m", mode, setting.Path}}}
		if setting.Owner != "" {
			apply = append(apply, hostStep{argv: []string{"chown", setting.Owner, setting.Path}})
		}

		return apply, nil, nil
	case "unit":
		path := unitDir + "/" + setting.Name
		apply := []hostStep{
			{file: &activities.HostWriteRequest{Files: map[string]string{path: setting.Content}}},
			{argv: []string{systemctl, "daemon-reload"}},
		}

		undo := []hostStep{
			{argv: []string{systemctl, "disable", "--now", setting.Name}},
			{argv: []string{"rm", "-f", path}},
			{argv: []string{systemctl, "daemon-reload"}},
		}
		if setting.Enable {
			apply = append(apply, hostStep{argv: []string{systemctl, "enable", "--now", setting.Name}})
		} else {
			undo = undo[1:]
		}

		return apply, undo, nil
	case "mount":
		mount := []string{"mount", "-t", setting.FSType}
		if len(setting.Opts) > 0 {
			mount = append(mount, "-o", strings.Join(setting.Opts, ","))
		}

		mount = append(mount, setting.Source, setting.Path)

		return []hostStep{
			{argv: []string{mkdir, "-p", setting.Path}},
			{argv: mount},
		}, []hostStep{
			{argv: []string{"umount", setting.Path}},
		}, nil
	}

	return nil, nil, fmt.Errorf("%w %q", errUnknownHostSetting, setting.Kind)
}

// pendingSetting is a host setting with its index among the stand's.
type pendingSetting struct {
	setting *abi.HostSetting
	index   int
}

// hostSettings applies every host setting of the stand on the machines its
// selector addresses, one machine at a time in the settings' order, the
// machines in parallel; the undo steps are kept for the teardown.
func (r *run) hostSettings(ctx pipeline.Context) error {
	byMachine := map[string][]pendingSetting{}

	var order []string

	for index, setting := range r.bound.Stand.Hosts {
		for _, machine := range r.machinesOf(setting.On) {
			if _, seen := byMachine[machine.Name]; !seen {
				order = append(order, machine.Name)
			}

			byMachine[machine.Name] = append(byMachine[machine.Name], pendingSetting{setting, index})
		}
	}

	sort.Strings(order)

	fns := make([]func(pipeline.Context) error, 0, len(order))

	for _, machine := range order {
		pendings := byMachine[machine]

		fns = append(fns, func(gctx pipeline.Context) error {
			return r.applyMachineSettings(gctx, machine, pendings)
		})
	}

	return parallel(ctx, order, fns)
}

// applyMachineSettings applies a machine's host settings in the stand's
// order and keeps their undo steps for the teardown; a sysfs setting's
// previous value is read back at revert from what was saved here.
func (r *run) applyMachineSettings(gctx pipeline.Context, machine string, pendings []pendingSetting) error {
	agent := r.agentOfMachine(machine)

	var undo [][]hostStep

	defer func() {
		if len(undo) > 0 {
			r.reverts = append(r.reverts, hostRevert{machine: machine, groups: undo})
		}
	}()

	for _, pending := range pendings {
		apply, revert, err := r.planSetting(pending, machine)
		if err != nil {
			return err
		}

		saved, err := r.applySteps(gctx, agent, apply)
		if err == nil || len(saved) != 0 {
			if resolved := resolveRestores(revert, saved); len(resolved) != 0 {
				undo = append(undo, resolved)
			}
		}

		if err != nil {
			return fmt.Errorf("%s: host.%s: %w", machine, pending.setting.Kind, err)
		}
	}

	return nil
}

// resolveRestores turns a plan's restore steps into file writes of the
// values saved while applying; a value that could not be read has no
// undo step.
func resolveRestores(revert []hostStep, saved map[string]string) []hostStep {
	out := make([]hostStep, 0, len(revert))

	for _, step := range revert {
		switch {
		case step.restore == "":
			out = append(out, step)
		case saved[step.restore] != "":
			out = append(
				out,
				hostStep{
					file: &activities.HostWriteRequest{Files: map[string]string{step.restore: saved[step.restore]}},
				},
			)
		}
	}

	return out
}

// applySteps runs a setting's steps in order. A save step stops before
// mutation if the previous value cannot be restored.
func (r *run) applySteps(
	ctx pipeline.Context,
	agent pipeline.Agent,
	steps []hostStep,
) (map[string]string, error) {
	saved := map[string]string{}

	for _, step := range steps {
		switch {
		case step.file != nil:
			if size := activities.PayloadSize(*step.file); size > spec.MaxPayloadBytes {
				return saved, tooLarge(wordHostFile, size, "")
			}

			write := activity.Fn(activities.NameFileWrite, activities.HostFS{}.WriteFiles, *step.file)
			if _, err := activity.Activity(ctx, agent, write, activity.WithTimeout(filesTimeout)); err != nil {
				return saved, fmt.Errorf("%w: %w", ErrActivity, err)
			}
		case step.save != "":
			value, err := readSysfsRestore(ctx, agent, step.save)
			if err != nil {
				return nil, err
			}

			saved[step.save] = value
		case len(step.argv) > 0:
			result, err := activity.Activity(ctx, agent, activity.Fn(activities.NameHostCommand, activities.HostCommand,
				activities.HostCommandRequest{Argv: step.argv}), activity.WithTimeout(commandTimeout))
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrActivity, err)
			}

			if result.ExitCode != 0 {
				return nil, fmt.Errorf(
					"%w: %s: exit %d: %s",
					ErrCommandExit,
					step.argv[0],
					result.ExitCode,
					result.Tail,
				)
			}
		}
	}

	return saved, nil
}

// errSysfsRestore marks an unreadable or ambiguous prior value without
// including that value in workflow errors.
var errSysfsRestore = errors.New("cannot restore the previous sysfs value")

func readSysfsRestore(ctx pipeline.Context, agent pipeline.Agent, name string) (string, error) {
	content, err := activity.Activity(ctx, agent, activity.Fn(activities.NameFileRead, activities.HostFS{}.ReadFile,
		activities.FileReadRequest{Path: name}), activity.WithTimeout(filesTimeout))
	if err != nil {
		return "", fmt.Errorf("read %s: %w: %w", name, ErrActivity, err)
	}

	value, err := sysfsRestoreValue(name, content)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", name, err)
	}

	return value, nil
}

func sysfsRestoreValue(name string, prior activities.FileReadResult) (string, error) {
	text := strings.TrimSpace(prior.Content)
	if prior.Missing || prior.TooLarge || text == "" || strings.ContainsRune(text, 0) {
		return "", errSysfsRestore
	}

	const thp = "/sys/kernel/mm/transparent_hugepage/"
	if name != thp+"enabled" && name != thp+"defrag" && !strings.ContainsAny(text, "[]") {
		return prior.Content, nil
	}

	return sysfsSelection(text)
}

// sysfsSelection extracts the single selected token accepted by the write
// handler from the choices the read handler reports.
func sysfsSelection(text string) (string, error) {
	selected := ""

	for _, token := range strings.Fields(text) {
		if !strings.ContainsAny(token, "[]") {
			continue
		}

		choice, open := strings.CutPrefix(token, "[")
		choice, closed := strings.CutSuffix(choice, "]")

		if !open || !closed || choice == "" || selected != "" || strings.ContainsAny(choice, "[]") {
			return "", errSysfsRestore
		}

		selected = choice
	}

	if selected == "" {
		return "", errSysfsRestore
	}

	return selected, nil
}

// revertSettings undoes the host settings: each machine's steps in the
// reverse of their order, the machines in parallel.
func (r *run) revertSettings(ctx pipeline.Context) error {
	reverts := r.reverts
	r.reverts = nil

	names := make([]string, 0, len(reverts))
	fns := make([]func(pipeline.Context) error, 0, len(reverts))

	for _, revert := range reverts {
		names = append(names, revert.machine)
		fns = append(fns, func(gctx pipeline.Context) error {
			agent := r.agentOfMachine(revert.machine)

			var failed []error

			for i := len(revert.groups) - 1; i >= 0; i-- {
				if _, err := r.applySteps(gctx, agent, revert.groups[i]); err != nil {
					failed = append(failed, err)
				}
			}

			return errors.Join(failed...)
		})
	}

	return parallel(ctx, names, fns)
}

// machinesOf are the bound machines a selector addresses, in order.
func (r *run) machinesOf(selector *abi.Selector) []*bind.Machine {
	if selector == nil || selector.Role == nil {
		return nil
	}

	return decl.Select(r.bound.Roles[selector.Role.Key], selector)
}

// machineAgent is the agent a machine's work goes through: a declared
// machine's handle or a brought machine's attachment, as one value.
type machineAgent struct {
	pipeline.Agent
}

// agentOfMachine is the agent of a machine: a brought one's as the run
// attached to it, a created one's as it was declared.
func (r *run) agentOfMachine(name string) machineAgent {
	if attached, brought := r.brought[name]; brought {
		return machineAgent{attached}
	}

	if m := r.infra.Machines[name]; m != nil {
		return machineAgent{m.Agent}
	}

	return machineAgent{}
}

// deploy is the deploying phase: the platform's lines — calibrate (1.5
// measures; today the line is named), the stand (host settings, services
// and jobs in the order of their `after`, readiness), netcheck.
func (r *run) deploy(ctx pipeline.Context) error {
	return r.phase(ctx, PhaseDeploying, func() error {
		events.Emit(ctx, PlatformCalibrate, events.Payload{
			"machines": len(r.bound.All), "version": r.in.Calibration.Version,
		})
		events.Emit(ctx, PlatformDeploy, events.Payload{
			"services": len(r.bound.Stand.Services), "jobs": len(r.bound.Stand.Jobs), "hosts": len(r.bound.Stand.Hosts),
		})

		if err := r.hostSettings(ctx); err != nil {
			return platform(spec.FailDeploy, err, "", nil)
		}

		if err := r.prepareMachines(ctx); err != nil {
			return err
		}

		r.bandwidth(ctx)

		if err := r.prepareSSH(ctx); err != nil {
			return platform(spec.FailDeploy, err, "", nil)
		}

		if err := r.containers(ctx); err != nil {
			return err
		}

		events.Emit(ctx, PlatformNetcheck, events.Payload{"links": len(r.bound.Stand.Links)})

		return r.netcheck(ctx)
	})
}

// teardown undoes the stand's host settings and, when the run succeeded
// and asked to keep, hands the stand over (handOver, after the phases).
func (r *run) teardown(ctx pipeline.Context, keep bool) error {
	return r.phase(ctx, PhaseTeardown, func() error {
		events.Emit(ctx, PlatformTeardown, events.Payload{"kept": r.in.Keep.Std() > 0})

		if err := r.revertSettings(ctx); err != nil {
			r.ctx.Logger().Warn("host settings: some reverts failed", wordError, err.Error())
		}

		// With keep the stand is handed over — on the workflow's own context,
		// once the phases are done (Run calls handOver): the handover names
		// the stand after the pipeline, which only that context carries.
		r.kept = keep && r.in.Keep.Std() > 0

		return nil
	})
}

// handOver keeps the run's stand: its resources leave the run's ownership
// for the stand's, for as long as the keep lasts.
func (r *run) handOver() {
	keep := r.in.Keep.Std()
	if !r.kept || keep <= 0 || r.infra == nil {
		return
	}

	if r.standID() != "" {
		r.handToStand(r.ctx, true)

		return
	}

	pipeline.ToStand(r.ctx, r.infra.Root, pipeline.KeepFor(keep))
	events.Emit(r.ctx, events.StandKept, events.Payload{"keep": keep.String(), "root": string(r.infra.Root.ResourceRef())})
}

// The words of a host setting's failures.
var (
	errMachineNotBound      = errors.New("machine is not the run's")
	errHostValuesUnresolved = errors.New("the values of the machine were not resolved")
)

// resolveHostValues evaluates every host setting whose values are a
// function of the machine, once per machine the setting applies to, while
// the machines are bound and the thread's resolver knows them: the deploy
// phases then read maps and call no Starlark.
func (r *run) resolveHostValues(loaded *loadedPack, bound *bound) error {
	for _, setting := range bound.Stand.Hosts {
		callable, isFunction := setting.ValuesFn.(starlark.Callable)
		if !isFunction {
			continue
		}

		for _, machine := range r.machinesOf(setting.On) {
			if machine == nil {
				return platform(spec.FailDeploy, errMachineNotBound, "", map[string]string{"kind": setting.Kind})
			}

			name := machine.Name
			where := map[string]string{"kind": setting.Kind, wordMachine: name}

			value, err := starlark.Call(loaded.test.Thread, callable,
				starlark.Tuple{decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks)}, nil)
			if err != nil {
				return platform(spec.FailDeploy, err, "", where)
			}

			values, err := decl.SysctlValues(value)
			if err != nil {
				return platform(spec.FailDeploy, err, "", where)
			}

			if r.hostValues == nil {
				r.hostValues = map[*abi.HostSetting]map[string]map[string]string{}
			}

			if r.hostValues[setting] == nil {
				r.hostValues[setting] = map[string]map[string]string{}
			}

			r.hostValues[setting][name] = values
		}
	}

	return nil
}

// planSetting plans a host setting for one machine: a values function of
// the machine was evaluated for it when the machines were bound.
func (r *run) planSetting(pending pendingSetting, machine string) ([]hostStep, []hostStep, error) {
	if pending.setting.ValuesFn == nil {
		return planHostSetting(pending.setting, pending.index)
	}

	values, resolved := r.hostValues[pending.setting][machine]
	if !resolved {
		return nil, nil, fmt.Errorf("%s: host.%s: %w", machine, pending.setting.Kind, errHostValuesUnresolved)
	}

	setting := *pending.setting
	setting.Values, setting.ValuesFn = values, nil

	return planHostSetting(&setting, pending.index)
}

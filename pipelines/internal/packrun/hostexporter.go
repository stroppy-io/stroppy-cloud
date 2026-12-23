package packrun

import (
	"fmt"

	"github.com/docker/docker/api/types/container"
	dockermount "github.com/docker/docker/api/types/mount"
	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// nodeCollectors are node_exporter v1.12 collectors off by default, turned
// on: every collector that works on a stand. Off stay drbd, runit,
// supervisord and wifi (nothing to read), ntp (needs an NTP server to
// query), perf (needs CAP_PERFMON), sysctl (needs an explicit key list),
// systemd and logind (the docker-default AppArmor profile denies the
// container D-Bus) and slabinfo (root-only, the exporter is not root): on a
// stand those only log an error every scrape.
func nodeCollectors() []string {
	return []string{
		"buddyinfo", "cgroups", "cpu_vulnerabilities", "drm", "ethtool", "interrupts", "ksmd",
		"lnstat", "meminfo_numa", "mountstats", "network_route", "nvmesubsystem",
		"pcidevice", "processes", "qdisc", "softirqs", "swap", "tcpstat",
		"xfrm", "zoneinfo",
	}
}

// nodeExporterCmd reads the host through its root mounted at /host and
// answers on loopback only: the executor scrapes it there, and a machine
// with a public address must not hand its host's details to anyone.
func nodeExporterCmd() []string {
	base := []string{
		"--path.rootfs=/host", "--path.procfs=/host/proc", "--path.sysfs=/host/sys",
		"--path.udev.data=/host/run/udev/data", fmt.Sprintf("--web.listen-address=127.0.0.1:%d", spec.NodeExporterPort),
		"--collector.cpu.info", "--collector.stat.softirq",
		// Every field of the kernel's counters: by default 7 of vmstat's 227
		// and 42 of netstat's 424.
		"--collector.vmstat.fields=.*", "--collector.netstat.fields=.*",
	}
	collectors := nodeCollectors()
	cmd := make([]string, 0, len(base)+len(collectors))
	cmd = append(cmd, base...)

	for _, collector := range collectors {
		cmd = append(cmd, "--collector."+collector)
	}

	return cmd
}

// keptExporter is the exporter a stand keeps on a brought machine from the
// run that deployed it: the port is taken, the run attaches to it.
func keptExporter(machine *bind.Machine) (string, bool) {
	if machine.Brought == nil {
		return "", false
	}

	for _, kept := range machine.Brought.Services {
		if kept.Key == spec.NodeExporterKey {
			return kept.Name, true
		}
	}

	return "", false
}

// startNodeExporter runs the platform's exporter of the machine's host,
// scraped by the machine's executor like any service.
func (r *run) startNodeExporter(ctx pipeline.Context, agent pipeline.Agent, machine *bind.Machine) error {
	if kept, found := keptExporter(machine); found {
		r.attachService(ctx, agent, kept)

		return nil
	}

	name := spec.ContainerName(r.in.RunID, machine.Name+"-"+spec.NodeExporterKey)
	host := &container.HostConfig{
		NetworkMode:   hostNetwork,
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyAlways},
		Mounts:        []dockermount.Mount{{Type: dockermount.TypeBind, Source: "/", Target: "/host", ReadOnly: true}},
		LogConfig:     containerLogs(),
	}
	labels := map[string]string{
		runLabel: r.in.RunID, kindService: spec.NodeExporterKey, wordMachine: machine.Name,
		wordRole: r.roleKeyOf(machine), imageLabel: spec.NodeExporterImage,
	}

	handle := dockerlib.Container(ctx, agent, dockerlib.Spec{
		Name:        name,
		Config:      &container.Config{Image: spec.NodeExporterImage, Cmd: nodeExporterCmd()},
		Host:        host,
		Scrape:      fmt.Sprintf("http://127.0.0.1:%d/metrics", spec.NodeExporterPort),
		ScrapeEvery: scrapeEvery,
	}, pipeline.WithLabels(labels))

	if _, err := handle.TryReady(ctx); err != nil {
		return platform(spec.FailServiceNotReady, err, "", map[string]string{
			kindService: spec.NodeExporterKey, wordMachine: machine.Name,
		})
	}

	return nil
}

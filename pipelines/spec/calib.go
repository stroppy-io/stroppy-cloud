package spec

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// Calibration is how a run measures its machines (design §10.2): the image
// of the container the tools run in, the version of the method (numbers of
// different versions are not compared), the reference the index is counted
// in, the steal past which a run is a noisy neighbor, and how often the
// steal is read during the run.
type Calibration struct {
	Image string `json:"image"`
	// Version names the method: its tools, their arguments and the
	// reference; a change is a new version.
	Version string `json:"version"`
	// ReferenceVCPU is what one vCPU of the reference platform scores with
	// every thread busy (cpu_mt over its vCPU, events per second) under this
	// version; the index is 100 × cpu_mt / ReferenceVCPU, so a machine of
	// the reference with n vCPU indexes about 100n. Not the single-thread
	// score: with two threads per core that is about twice a busy vCPU's.
	// Zero: the index is not counted.
	ReferenceVCPU float64 `json:"reference_vcpu"`
	// StealThreshold is the steal p95 (percent) past which a run is noisy.
	StealThreshold float64 `json:"steal_threshold"`
	// IntervalMS is how often the steal is read while the test runs.
	IntervalMS int64 `json:"interval_ms"`
	// Seconds are the tools' durations.
	Seconds CalibSeconds `json:"seconds"`
}

// CalibSeconds are the tools' durations in seconds: the CPU runs (one
// thread, then all), the memory run, the disk's random and sequential runs.
type CalibSeconds struct {
	CPU      int `json:"cpu,omitempty"`
	Memory   int `json:"memory,omitempty"`
	DiskRand int `json:"disk_rand,omitempty"`
	DiskSeq  int `json:"disk_seq,omitempty"`
}

// rounding turns the index's fraction to its nearest integer.
const rounding = 0.5

// Calib is one machine's calibration: the measurements, and what the
// platform derives from them.
type Calib struct {
	Version string `json:"version"`
	// CPUST and CPUMT are sysbench cpu events per second, one thread and
	// all threads.
	CPUST float64 `json:"cpu_st"`
	CPUMT float64 `json:"cpu_mt"`
	// MemGBps is the memory bandwidth.
	MemGBps float64 `json:"mem_gbps"`
	// DiskIOPS is the data disk's random 4k operations per second,
	// DiskMBps its sequential throughput.
	DiskIOPS float64 `json:"disk_iops"`
	DiskMBps float64 `json:"disk_mbps"`
	// StealPct is the steal over the measurement.
	StealPct float64 `json:"steal"`
	// Index is 100 × CPUMT / ReferenceVCPU: the busy vCPU of the reference
	// platform the machine is worth; zero without a reference.
	Index int `json:"index"`
	// EffectiveClass is the ladder step the index reaches.
	EffectiveClass string `json:"effective_class,omitempty"`
	// Cached tells a measurement the stand already had.
	Cached     bool      `json:"cached,omitempty"`
	MeasuredAt time.Time `json:"measured_at"`
}

// WithIndex counts the index and the effective class of a measurement.
func (c Calib) WithIndex(lineup Lineup, reference float64) Calib {
	if reference > 0 {
		c.Index = int(indexPerVCPU*c.CPUMT/reference + rounding)
		c.EffectiveClass = lineup.NearestClass(c.Index)
	}

	return c
}

// MachineFacts is the identity of a machine as its agent reports it
// (design §10.4): the processor, its topology, the memory, the kernel, and
// whether it is a VM — what the fingerprint is built of.
type MachineFacts struct {
	Model          string  `json:"model"`
	Vendor         string  `json:"vendor"`
	Sockets        int     `json:"sockets"`
	CoresPerSocket int     `json:"cores_per_socket"`
	ThreadsPerCore int     `json:"threads_per_core"`
	NUMANodes      int     `json:"numa_nodes"`
	VCPU           int     `json:"vcpu"`
	RAMGB          float64 `json:"ram_gb"`
	Kernel         string  `json:"kernel"`
	SystemVendor   string  `json:"system_vendor"`
	Virtualized    bool    `json:"virtualized"`
}

// MachineReport is a machine of the stand as the run saw it: its class,
// its platform, its identity and its calibration.
type MachineReport struct {
	Role     string  `json:"role"`
	Name     string  `json:"name"`
	Size     string  `json:"size"`
	Mem      string  `json:"mem"`
	VCPU     int     `json:"vcpu"`
	RAMGB    float64 `json:"ram_gb"`
	Platform string  `json:"platform"`
	// DiskClasses are the machine's data disks' classes, sorted.
	DiskClasses []string `json:"disk_classes,omitempty"`
	// StealP95 is the steal the noise poller saw on it while the test ran.
	StealP95 float64       `json:"steal_p95,omitempty"`
	Facts    *MachineFacts `json:"facts,omitempty"`
	Calib    *Calib        `json:"calib,omitempty"`
}

// LinkSpeed is the bandwidth measured from one role's first machine to
// another's (design §10.2: the network between the roles of a link).
type LinkSpeed struct {
	From string  `json:"from"`
	To   string  `json:"to"`
	Gbps float64 `json:"gbps"`
}

// HardwareGroup is a group of equal loaded machines as people read it:
// how many, their processor, vCPU, whole GB of memory, platform and data
// disks.
type HardwareGroup struct {
	Count    int      `json:"count"`
	Model    string   `json:"model,omitempty"`
	VCPU     int      `json:"vcpu"`
	RAMGB    int      `json:"ram_gb"`
	Platform string   `json:"platform"`
	Disks    []string `json:"disks,omitempty"`
}

type keyedGroup struct {
	key   string
	group HardwareGroup
}

// hardware groups the loaded machines (a role under load, not a generator)
// by identity: biggest first, equal counts by identity, so one stand reads
// one way.
func hardware(machines []MachineReport, loaded func(role string) bool) []keyedGroup {
	index := map[string]int{}

	var groups []keyedGroup

	for i := range machines {
		machine := &machines[i]
		if loaded != nil && !loaded(machine.Role) {
			continue
		}

		key := machine.key()
		if at, found := index[key]; found {
			groups[at].group.Count++

			continue
		}

		index[key] = len(groups)
		groups = append(groups, keyedGroup{key: key, group: machine.readable()})
	}

	slices.SortFunc(groups, func(a, b keyedGroup) int {
		if a.group.Count != b.group.Count {
			return b.group.Count - a.group.Count
		}

		return strings.Compare(a.key, b.key)
	})

	return groups
}

// HardwareGroups is the stand's loaded machines in readable groups, in the
// fingerprint's order.
func HardwareGroups(machines []MachineReport, loaded func(role string) bool) []HardwareGroup {
	groups := hardware(machines, loaded)
	out := make([]HardwareGroup, 0, len(groups))

	for _, g := range groups {
		out = append(out, g.group)
	}

	return out
}

// HardwareKey is the stand's fingerprint (design §10.3): the loaded
// machines in groups of equal identity, biggest first, as
// "{count}x{model}|{vendor}|{sockets}/{cores}/{threads}|{numa}|{vcpu}c{ram}g|{disks}:{platform}"
// joined by "+". A machine whose facts are not read is a group of its
// class alone.
func HardwareKey(machines []MachineReport, loaded func(role string) bool) string {
	groups := hardware(machines, loaded)
	parts := make([]string, 0, len(groups))

	for _, g := range groups {
		parts = append(parts, fmt.Sprintf("%dx%s", g.group.Count, g.key))
	}

	return strings.Join(parts, "+")
}

// EffectiveClass is the class of the loaded roles: the highest their
// machines reach; empty without a calibration.
func EffectiveClass(machines []MachineReport, loaded func(role string) bool) string {
	best, rank := "", -1

	for i := range machines {
		machine := &machines[i]
		if machine.Calib == nil || (loaded != nil && !loaded(machine.Role)) {
			continue
		}

		if machine.Calib.Index > rank {
			best, rank = machine.Calib.EffectiveClass, machine.Calib.Index
		}
	}

	return best
}

// Noise is the run's noise: the steal the loaded machines saw while the
// test ran.
type Noise struct {
	StealP95 float64 `json:"steal_p95"`
	Noisy    bool    `json:"noisy"`
}

// readable is a group of one: what the agent reported, else what was ordered.
func (m MachineReport) readable() HardwareGroup {
	group := HardwareGroup{Count: 1, VCPU: m.VCPU, RAMGB: int(m.RAMGB), Platform: m.Platform, Disks: m.DiskClasses}
	if m.Facts != nil {
		group.Model, group.VCPU, group.RAMGB = m.Facts.Model, m.Facts.VCPU, m.Facts.orderedRAMGB()
	}

	return group
}

// orderedRAMGB is the memory the machine was ordered with, in whole GB: the
// kernel reports what it kept of it (31.34 of 32), a little less and by a
// few kilobytes different between equal machines, so the next whole GB is
// the machine's and the same for all of them.
func (f *MachineFacts) orderedRAMGB() int {
	return int(math.Ceil(f.RAMGB))
}

func (m MachineReport) key() string {
	identity := fmt.Sprintf("%s|%dc%gg", m.Size, m.VCPU, m.RAMGB)
	if m.Facts != nil {
		// The memory reads as ordered: equal machines are one hardware.
		identity = fmt.Sprintf("%s|%s|%d/%d/%d|%d|%dc%dg",
			m.Facts.Model, m.Facts.Vendor, m.Facts.Sockets, m.Facts.CoresPerSocket, m.Facts.ThreadsPerCore, m.Facts.NUMANodes,
			m.Facts.VCPU, m.Facts.orderedRAMGB())
	}

	return fmt.Sprintf("%s|%s:%s", identity, strings.Join(m.DiskClasses, ","), m.Platform)
}

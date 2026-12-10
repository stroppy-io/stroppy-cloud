package activities

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/docker/docker/api/types/container"
	dockerlib "github.com/graphene-ci/library/docker"
	agentflow "github.com/graphene-ci/pipeline/pkg/flow/agent"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/graphene-ci/temporal-entity/pkg/entclient"
	"github.com/graphene-ci/temporal-entity/pkg/entity"
	"go.temporal.io/sdk/activity"

	"github.com/stroppy-io/stroppy-cloud/pipelines/agentfacts"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Wire names of the machines' measurement activities: the host's /proc/stat
// and an agent's facts.
const (
	NameHostStat     = "stroppy.host.stat"
	NameMachineFacts = "stroppy.agent.facts"
)

// hostNetwork is the host's network: the probes' own; a gigabit is a
// billion bits.
const (
	hostNetwork    = "host"
	bitsPerGigabit = 1e9
)

// calibDir is where the calibration writes when the stand gives no data
// disk: a scratch directory on the boot disk, which the bind mount creates.
const calibDir = "/var/tmp/stroppy-calib"

// Seconds are the tools' durations (design §10.2): the core's configuration.
type Seconds struct {
	CPU      int `json:"cpu"`
	Memory   int `json:"memory"`
	DiskRand int `json:"disk_rand"`
	DiskSeq  int `json:"disk_seq"`
}

// CalibJob is the calibration container's spec on a machine: the image's
// entrypoint runs the tools on the path given (a data disk's mount, or a
// scratch directory) and prints one JSON object per line,
// {"metric": "...", "value": N}.
func CalibJob(image, path string, seconds Seconds) dockerlib.JobSpec {
	if path == "" {
		path = calibDir
	}

	return dockerlib.JobSpec{
		Name: "stroppy-calib",
		Config: &container.Config{
			Image: image,
			Env: []string{
				"CALIB_PATH=" + path, "CALIB_CPU=" + strconv.Itoa(seconds.CPU),
				"CALIB_MEMORY=" + strconv.Itoa(seconds.Memory), "CALIB_DISK_RAND=" + strconv.Itoa(seconds.DiskRand),
				"CALIB_DISK_SEQ=" + strconv.Itoa(seconds.DiskSeq),
			},
		},
		Host: &container.HostConfig{Binds: []string{path + ":" + path}, NetworkMode: "none"},
	}
}

// IperfServerJob is iperf3's server on a machine for a while: the probe's
// other end, ended by its own timeout so nothing is left behind.
func IperfServerJob(image string, seconds int) dockerlib.JobSpec {
	return dockerlib.JobSpec{
		Name: "stroppy-iperf-server",
		Config: &container.Config{
			Image: image,
			Cmd:   []string{"timeout", strconv.Itoa(seconds), "iperf3", "-s"},
		},
		Host: &container.HostConfig{NetworkMode: hostNetwork},
	}
}

// IperfJob is the bandwidth probe from one machine to another: iperf3's
// client for a few seconds, its answer as JSON on stdout.
func IperfJob(image, host string, port, seconds int) dockerlib.JobSpec {
	return dockerlib.JobSpec{
		Name: "stroppy-iperf",
		Config: &container.Config{
			Image: image,
			Cmd:   []string{"iperf3", "-c", host, "-p", strconv.Itoa(port), "-t", strconv.Itoa(seconds), "-J"},
		},
		Host: &container.HostConfig{NetworkMode: hostNetwork},
	}
}

// Calib is what the tools measured on a machine.
type Calib struct {
	CPUST    float64 `json:"cpu_st"`
	CPUMT    float64 `json:"cpu_mt"`
	MemGBps  float64 `json:"mem_gbps"`
	DiskIOPS float64 `json:"disk_iops"`
	DiskMBps float64 `json:"disk_mbps"`
}

// ErrCalib is a measurement that did not produce its numbers.
var ErrCalib = errors.New("calibration: the tools did not answer")

// ParseCalib reads the tools' output.
func ParseCalib(stdout string) (Calib, error) {
	values := map[string]float64{}

	scanner := bufio.NewScanner(strings.NewReader(stdout))
	for scanner.Scan() {
		var line struct {
			Metric string  `json:"metric"`
			Value  float64 `json:"value"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			return Calib{}, fmt.Errorf("%w: %q", ErrCalib, scanner.Text())
		}

		values[line.Metric] = line.Value
	}

	result := Calib{CPUST: values["cpu_st"], CPUMT: values["cpu_mt"], MemGBps: values["mem_gbps"]}
	result.DiskIOPS, result.DiskMBps = values["disk_iops"], values["disk_mbps"]

	for metric, value := range map[string]float64{
		"cpu_st": result.CPUST, "cpu_mt": result.CPUMT, "mem_gbps": result.MemGBps,
		"disk_iops": result.DiskIOPS, "disk_mbps": result.DiskMBps,
	} {
		if _, found := values[metric]; !found || value == 0 {
			return Calib{}, fmt.Errorf("%w: no %s", ErrCalib, metric)
		}
	}

	return result, nil
}

// ParseGbps reads iperf3's JSON answer: the sum received, in Gbit per second.
func ParseGbps(stdout string) (float64, error) {
	var answer struct {
		End struct {
			Sum struct {
				BitsPerSecond float64 `json:"bits_per_second"`
			} `json:"sum_received"`
		} `json:"end"`
	}

	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		return 0, fmt.Errorf("%w: iperf3: %w", ErrCalib, err)
	}

	if answer.End.Sum.BitsPerSecond <= 0 {
		return 0, fmt.Errorf("%w: iperf3 measured nothing", ErrCalib)
	}

	return answer.End.Sum.BitsPerSecond / bitsPerGigabit, nil
}

// FactsRequest names the agent whose machine's identity is read.
type FactsRequest struct {
	Agent string `json:"agent"`
}

// AgentRecord reads an agent's record: what the entity answers to a
// describe.
type AgentRecord func(ctx context.Context, agent string) (agentflow.State, error)

// ErrFacts is a machine's identity the activity could not read.
var ErrFacts = errors.New("machine facts")

// MachineFacts reads a machine's identity from its agent's record on
// Temporal: the inventory the agent reported at hello is on the record, so
// the read asks Temporal and not the machine. It runs on the run's worker.
func MachineFacts(ctx context.Context, req FactsRequest) (spec.MachineFacts, error) {
	return IdentityOf(ctx, req, agentOnTemporal)
}

// agentOnTemporal is the agent's record as Temporal serves it: the entity's
// describe query through the worker's client.
func agentOnTemporal(ctx context.Context, agent string) (agentflow.State, error) {
	records := entclient.Bind(agentflow.Definition(agentflow.Options{}), activity.GetClient(ctx), "")

	state, err := pipeline.AwaitRecord(ctx, records, string(agentflow.Kind), entity.ResourceID(agent))
	if err != nil {
		return agentflow.State{}, fmt.Errorf("agent record: %w", err)
	}

	return state, nil
}

// IdentityOf is the machine's identity as its agent's record states it.
func IdentityOf(ctx context.Context, req FactsRequest, record AgentRecord) (spec.MachineFacts, error) {
	state, err := record(ctx, req.Agent)
	if err != nil {
		return spec.MachineFacts{}, fmt.Errorf("%w: agent %s: %w", ErrFacts, req.Agent, err)
	}

	if state.Facts == nil {
		return spec.MachineFacts{}, fmt.Errorf("%w: agent %s reported no inventory", ErrFacts, req.Agent)
	}

	return agentfacts.FromAgent(state.Facts), nil
}

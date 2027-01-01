// Package packruntest answers, on Graphene's pipelinetest, what a
// stroppy-pack-run workflow asks of the world: the registry (a closure
// served from memory, fetched by the real FetchClosure body against an
// in-process HTTP server), the machines (a file system and a program per
// agent), the containers' readiness and images, the provider's config, the
// network and the metrics API. The cloud itself — machines that turn
// Ready, agents that connect, docker — stays with the test: k8stest,
// dockertest and pipelinetest's own declarations.
package packruntest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/id"
	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/graphene-ci/pipeline/pkg/ref"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/jsonomit"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Options is what the world answers.
type Options struct {
	// Tenant is the area the registry serves: the run's own.
	Tenant string
	// Token is the registry token the registry expects of the run.
	Token string
	// Closure is served by its digest; nil: the registry knows no closure.
	Closure *spec.Closure
	// RegistryURL is a real registry to fetch from (the server under test);
	// empty: an in-process one serving Closure.
	RegistryURL string
	// RegistryDown makes the registry unreachable: the fetch itself fails.
	RegistryDown bool
	// Metric answers a metric condition; nil: no condition ever holds.
	Metric func(query string) (float64, bool)
	// Command answers a host program with its exit code and output tail;
	// nil: every program exits 0.
	Command func(agent id.AgentId, argv []string) (int, string)
	// Health is a container's readiness: an error fails its wait for good;
	// nil: every container is ready at once.
	Health func(container string) error
	// Containers is a container's state when the run asks after its stand;
	// nil: every container is up since it was deployed.
	Containers func(ctx workflow.Context, container string) (activities.ContainerState, error)
	// Probe answers one probed path; nil: every path is ok.
	Probe func(agent id.AgentId, target activities.NetTarget) activities.NetPairResult
	// PullsFail makes every image pull fail.
	PullsFail error
	// JobHang makes the jobs it names run until the run cancels their
	// activity; nil: every job ends at once.
	JobHang func(name string) bool
	// JobFail is the Docker daemon's refusal of a job by name; nil: every
	// job runs.
	JobFail func(name string) error
	// Calib answers the tools for a machine: the numbers, or false when the
	// tools fail to answer; nil: a fixed measurement, 1500 events per thread.
	Calib func(machine string) (activities.Calib, bool)
	// Stat answers /proc/stat on a machine, call by call; nil: idle jiffies
	// only, so the steal is zero.
	Stat func(machine string) activities.CPUStat
	// Facts answers a machine's identity, by the name of its agent's
	// machine; nil: a generic VM.
	Facts func(machine string) spec.MachineFacts
	// Bandwidth is what the iperf3 probe measures, in Gbit per second;
	// nil: 10.
	Bandwidth func(from, to string) float64
	// Collector is the executor's local OTLP intake as its agent answers
	// it, host:port; empty: the executor has no door and nothing exports.
	Collector string
}

// Command is a program the stand ran on a machine, as it was given: no
// shell, the argv verbatim.
type Command struct {
	Agent string
	Argv  []string
}

// Job is a container the run started, as it was given to the daemon.
type Job struct {
	Image string
	Env   []string
}

// World is the simulated world of one run.
type World struct {
	opts     Options
	mu       sync.Mutex
	files    map[string]map[string]string
	commands []Command
	pulls    []string
	healths  []string
	probes   int
	registry *httptest.Server
	// statCalls counts /proc/stat readings per machine for the stock answer.
	statCalls map[string]uint64
	// jobs are the containers the run started, with their environment.
	jobs []Job
	// stopped are the hanging jobs the run canceled, in order.
	stopped []string
}

// Install registers the activities of stroppy-pack-run: the run queue's
// and the agents'. Call it after pipelinetest.Install and before the
// workflow runs; Close when the test ends.
func Install(sim *pipelinetest.World, opts Options) *World {
	world := &World{opts: opts, files: map[string]map[string]string{}, statCalls: map[string]uint64{}}
	if opts.RegistryURL == "" {
		world.registry = httptest.NewServer(http.HandlerFunc(world.serveClosure))
	}

	installRegistry(sim, world)
	installMachines(sim, world)
	installFiles(sim, world)
	installMachineFiles(sim, world)
	installHealth(sim, world)
	installStand(sim, world)
	installMeasurement(sim, world)
	installNoise(sim, world)

	return world
}

// installRegistry answers the registry door and the metrics API: the run
// queue's own activities.
func installRegistry(sim *pipelinetest.World, world *World) {
	fetcher := activities.NewClosureFetcher(func(context.Context, string) (string, error) { return world.opts.Token, nil })

	pipelinetest.Handle1(
		sim, activities.NameClosureFetch,
		func(_ workflow.Context, req activities.FetchClosureRequest) (activities.FetchClosureResult, error) {
			req.Registry.URL = world.registryURL()

			return fetcher.FetchClosure(context.Background(), req)
		},
	)

	pipelinetest.Handle1(
		sim, activities.NameMetricQuery,
		func(_ workflow.Context, req activities.MetricQueryRequest) (activities.MetricQueryResult, error) {
			if world.opts.Metric == nil {
				return activities.MetricQueryResult{}, nil
			}

			if value, found := world.opts.Metric(req.Query); found {
				return activities.MetricQueryResult{Samples: []activities.Sample{{Value: value, Metric: req.Labels}}}, nil
			}

			return activities.MetricQueryResult{}, nil
		},
	)

	// A wait on a metric asks the same Victoria in the test's time until the
	// condition holds, as the activity does on a worker.
	pipelinetest.Handle1(
		sim, activities.NameMetricAwait,
		func(ctx workflow.Context, req activities.MetricAwaitRequest) (activities.MetricAwaitResult, error) {
			for {
				value, found := metricOf(world, req.Query)

				if found && req.Holds(value) {
					if req.Hold > 0 && workflow.Sleep(ctx, req.Hold) != nil {
						return activities.MetricAwaitResult{}, ctx.Err()
					}

					// The hold is the condition's all the way through.
					if value, found = metricOf(world, req.Query); found && req.Holds(value) {
						return activities.MetricAwaitResult{Value: value, Held: true}, nil
					}
				}

				// No limit is set: the wait ends when its condition holds or
				// its context does.
				if req.Limit <= 0 {
					if workflow.Sleep(ctx, awaitTick) != nil {
						return activities.MetricAwaitResult{}, ctx.Err()
					}

					continue
				}

				if workflow.Sleep(ctx, req.Limit) != nil {
					return activities.MetricAwaitResult{}, ctx.Err()
				}

				return activities.MetricAwaitResult{Value: value}, nil
			}
		},
	)
}

// awaitTick is how often a simulated wait with no limit asks its Victoria.
const awaitTick = time.Second

// metricOf is what the world's Victoria answers a query now.
func metricOf(world *World, query string) (float64, bool) {
	if world.opts.Metric == nil {
		return 0, false
	}

	return world.opts.Metric(query)
}

// installMachines answers what runs on a machine: programs, files, the
// container health, the network probes.
func installMachines(sim *pipelinetest.World, world *World) {
	pipelinetest.Handle1(sim, activities.NameHostPrep,
		func(workflow.Context, activities.HostPrepRequest) (activities.HostPrepResult, error) {
			return activities.HostPrepResult{}, nil
		})

	pipelinetest.Handle1(
		sim, activities.NameHostCommand,
		func(ctx workflow.Context, req activities.HostCommandRequest) (activities.HostCommandResult, error) {
			agent := pipelinetest.Agent(ctx)

			world.mu.Lock()
			world.commands = append(world.commands, Command{Agent: string(agent), Argv: req.Argv})
			world.mu.Unlock()

			if emulated, ok := emulateHostTool(req.Argv); ok {
				return emulated, nil
			}

			if world.opts.Command != nil {
				code, tail := world.opts.Command(agent, req.Argv)

				return activities.HostCommandResult{ExitCode: code, Tail: tail}, nil
			}

			return activities.HostCommandResult{}, nil
		},
	)

	pipelinetest.Handle1(
		sim, activities.NameNetProbe,
		func(ctx workflow.Context, req activities.NetProbeRequest) (activities.NetProbeResult, error) {
			world.mu.Lock()
			world.probes++
			world.mu.Unlock()

			agent := pipelinetest.Agent(ctx)
			out := activities.NetProbeResult{}

			for _, target := range req.Targets {
				pair := activities.NetPairResult{
					NetTarget: target, Outcome: activities.NetOK, LatencyMs: probeLatencyMs, Attempts: 1,
				}
				if world.opts.Probe != nil {
					pair = world.opts.Probe(agent, target)
				}

				out.Pairs = append(out.Pairs, pair)
			}

			return out, nil
		},
	)

	pipelinetest.Handle1(
		sim, activities.NameNetSnapshot,
		func(ctx workflow.Context, req activities.NetSnapshotRequest) (activities.NetSnapshotResult, error) {
			// The snapshot is a file of the machine, as the agent writes it:
			// the run uploads it from there.
			path := "/ws/netdiag/" + req.Label + ".txt"
			world.SetFile(pipelinetest.Agent(ctx), path, "# "+req.Machine+"\n# "+strings.Join(req.Context, "\n# ")+"\n")

			return activities.NetSnapshotResult{Path: path, Commands: snapshotCommands}, nil
		},
	)
}

// installMachineFiles answers what a machine's own file is to the run: a
// file a run saved from a machine is uploaded from this world's files, not
// from pipelinetest's fixtures, and measured here too.
func installMachineFiles(sim *pipelinetest.World, world *World) {
	// The files a run wrote are this world's: an artifact saved from a
	// machine's file is uploaded from here, not from pipelinetest's fixtures.
	pipelinetest.Handle1(
		sim, "graphene.blob.upload-file",
		func(ctx workflow.Context, path string) (ref.BlobRef, error) {
			content, found := world.File(pipelinetest.Agent(ctx), path)
			if !found {
				return ref.BlobRef{}, fmt.Errorf("%s: %w", path, ErrNoSuchFile)
			}

			return sim.PutBlob([]byte(content)), nil
		},
	)

	pipelinetest.Handle1(
		sim, activities.NameFileDigest,
		func(ctx workflow.Context, req activities.FileDigestRequest) (activities.FileDigestResult, error) {
			content, found := world.File(pipelinetest.Agent(ctx), req.Path)
			if !found {
				return activities.FileDigestResult{}, fmt.Errorf("%s: %w", req.Path, ErrNoSuchFile)
			}

			sum := sha256.Sum256([]byte(content))

			return activities.FileDigestResult{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content))}, nil
		},
	)
}

// installFiles answers the file operations of a machine.
func installFiles(sim *pipelinetest.World, world *World) {
	pipelinetest.Handle1(
		sim, activities.NameFileRead,
		func(ctx workflow.Context, req activities.FileReadRequest) (activities.FileReadResult, error) {
			content, found := world.File(pipelinetest.Agent(ctx), req.Path)
			if !found {
				if req.MissingOK {
					return activities.FileReadResult{Missing: true}, nil
				}

				return activities.FileReadResult{}, fmt.Errorf("%s: %w", req.Path, ErrNoSuchFile)
			}

			// As the agent's own activity does: the members the run omits go
			// on the machine, and a file the engine cannot carry is named.
			if len(req.Omit) > 0 {
				reduced, err := jsonomit.Omit([]byte(content), req.Omit)
				if err != nil {
					return activities.FileReadResult{}, err
				}

				content = string(reduced)
			}

			result := activities.FileReadResult{Content: content}
			if !activities.PayloadFits(result) {
				return activities.FileReadResult{TooLarge: true, Size: int64(len(content))}, nil
			}

			return result, nil
		},
	)

	pipelinetest.Handle1(
		sim, activities.NameFileWrite,
		func(ctx workflow.Context, req activities.HostWriteRequest) (activities.HostWriteResult, error) {
			agent := string(pipelinetest.Agent(ctx))

			world.mu.Lock()
			defer world.mu.Unlock()

			paths := make([]string, 0, len(req.Files))
			for path, content := range req.Files {
				if world.files[agent] == nil {
					world.files[agent] = map[string]string{}
				}

				world.files[agent][path] = content
				paths = append(paths, path)
			}

			sort.Strings(paths)

			return activities.HostWriteResult{Paths: paths}, nil
		},
	)
}

// installHealth answers a container's readiness and the network probes.
func installHealth(sim *pipelinetest.World, world *World) {
	pipelinetest.Handle1(
		sim, activities.NameWaitHealthy,
		func(_ workflow.Context, req activities.WaitHealthyRequest) (activities.WaitHealthyResult, error) {
			world.mu.Lock()
			world.healths = append(world.healths, req.Container)
			world.mu.Unlock()

			if world.opts.Health != nil {
				if err := world.opts.Health(req.Container); err != nil {
					return activities.WaitHealthyResult{}, temporal.NewNonRetryableApplicationError(err.Error(), "not_ready", err)
				}
			}

			return activities.WaitHealthyResult{Attempts: 1}, nil
		},
	)

	pipelinetest.Handle1(
		sim, activities.NameContainerStates,
		func(ctx workflow.Context, req activities.ContainerStatesRequest) (activities.ContainerStatesResult, error) {
			result := activities.ContainerStatesResult{}

			for _, name := range req.Containers {
				state := activities.ContainerState{Container: name, Running: true}

				if world.opts.Containers != nil {
					answered, err := world.opts.Containers(ctx, name)
					if err != nil {
						return activities.ContainerStatesResult{}, err
					}

					state = answered
				}

				result.States = append(result.States, state)
			}

			return result, nil
		},
	)
}

// installStand answers the platform's own steps around a stand: images,
// the provider's config, the containers' files.
func installStand(sim *pipelinetest.World, world *World) {
	pipelinetest.Handle1(
		sim, activities.NamePullImage,
		func(_ workflow.Context, req activities.PullImageRequest) (activities.PullImageResult, error) {
			world.mu.Lock()
			world.pulls = append(world.pulls, req.Image)
			world.mu.Unlock()

			return activities.PullImageResult{Image: req.Image}, world.opts.PullsFail
		},
	)

	pipelinetest.Handle1(
		sim, activities.NameWriteFiles,
		func(_ workflow.Context, req activities.WriteFilesRequest) (activities.WriteFilesResult, error) {
			paths := make([]string, 0, len(req.Files))
			for _, file := range req.Files {
				paths = append(paths, "/ws/containers/"+file.Path)
			}

			result := activities.WriteFilesResult{Paths: paths}
			if req.OutputDir != "" {
				result.Output = "/ws/containers/" + req.OutputDir
			}

			return result, nil
		},
	)

	pipelinetest.Handle1(
		sim, activities.NameResolveYandexImages,
		func(_ workflow.Context, req activities.ResolveYandexImagesRequest) (activities.ResolveYandexImagesResult, error) {
			images := make(map[string]string, len(req.Images))
			for _, family := range req.Images {
				// A Yandex image id: fd and 20 lowercase characters, as the pipeline checks.
				images[family] = "fd8sim" + fmt.Sprintf("%014x", len(family))
			}

			return activities.ResolveYandexImagesResult{Images: images}, nil
		},
	)

	pipelinetest.Handle1(
		sim, activities.NameEnsureProviderConfig,
		func(_ workflow.Context, req activities.EnsureProviderConfigRequest) (activities.EnsureProviderConfigResult, error) {
			return activities.EnsureProviderConfigResult{SecretName: req.Name, Applied: true, RouteTableID: "rt-sim"}, nil
		},
	)
}

// ErrNoSuchFile is a read of a file the machine does not have.
var ErrNoSuchFile = errors.New("no such file")

// What a healthy network looks like: every path answers in under half a
// millisecond; a snapshot runs ten commands.
const (
	probeLatencyMs   = 0.4
	snapshotCommands = 10
)

// Close stops the in-process registry, if there is one.
func (w *World) Close() {
	if w.registry != nil {
		w.registry.Close()
	}
}

// registryURL is where the run fetches its closure from.
func (w *World) registryURL() string {
	if w.opts.RegistryURL != "" {
		return w.opts.RegistryURL
	}

	return w.registry.URL
}

// serveClosure is the registry's closures door: the tenant's token only,
// the one closure by its digest, the document as the server sends it.
func (w *World) serveClosure(writer http.ResponseWriter, req *http.Request) {
	if w.opts.RegistryDown {
		http.Error(writer, "registry down", http.StatusBadGateway)

		return
	}

	prefix := fmt.Sprintf("/api/v1/t/%s/packs/closures/", url.PathEscape(w.opts.Tenant))

	authorized := req.Header.Get("Authorization") == "Bearer "+w.opts.Token
	if req.Method != http.MethodGet || !strings.HasPrefix(req.URL.Path, prefix) || !authorized {
		http.Error(writer, `{"code":"unauthenticated"}`, http.StatusUnauthorized)

		return
	}

	// A world that holds no closure knows none.
	if w.opts.Closure == nil {
		http.Error(writer, `{"code":"not_found"}`, http.StatusNotFound)

		return
	}

	digest, err := w.opts.Closure.Digest()
	if err != nil || strings.TrimPrefix(req.URL.Path, prefix) != digest {
		http.Error(writer, `{"code":"not_found"}`, http.StatusNotFound)

		return
	}

	writer.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(writer).Encode(w.opts.Closure); err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
	}
}

// File is a machine's file by path.
func (w *World) File(agent id.AgentId, path string) (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	content, found := w.files[string(agent)][path]

	return content, found
}

// SetFile puts a file on a machine before anything reads it: what a tool
// of the workload left there.
func (w *World) SetFile(agent id.AgentId, path, content string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.files[string(agent)] == nil {
		w.files[string(agent)] = map[string]string{}
	}

	w.files[string(agent)][path] = content
}

// Files are the files the stand wrote on its machines: agent -> path -> content.
func (w *World) Files() map[string]map[string]string {
	w.mu.Lock()
	defer w.mu.Unlock()

	out := map[string]map[string]string{}
	for agent, files := range w.files {
		out[agent] = map[string]string{}
		for path, content := range files {
			out[agent][path] = content
		}
	}

	return out
}

// Commands are the programs the stand ran, in order.
func (w *World) Commands() []Command {
	w.mu.Lock()
	defer w.mu.Unlock()

	return append([]Command(nil), w.commands...)
}

// Pulls are the images pulled, in order.
func (w *World) Pulls() []string {
	w.mu.Lock()
	defer w.mu.Unlock()

	return append([]string(nil), w.pulls...)
}

// Healths are the containers waited for, in order.
func (w *World) Healths() []string {
	w.mu.Lock()
	defer w.mu.Unlock()

	return append([]string(nil), w.healths...)
}

// The measurement's stock answers: a vCPU of the reference platform scores
// 1500 events per second on one thread; a probe reads 10 Gbit per second;
// every /proc/stat reading adds a hundred idle jiffies and no steal.
const (
	referenceEvents = 1500
	probeGbps       = 10
	idleJiffies     = 100
	bitsPerGigabit  = 1e9
	// The stock machine: 8 vCPU, 32 GB, a disk of 10000 IOPS.
	stockVCPU     = 8
	stockRAMGB    = 32
	stockMemGBps  = 20
	stockDiskIOPS = 10000
	stockDiskMBps = 500
)

// runPrefix is the start of an agent's name: a run names the agents of its
// machines <run>-<machine>.
var runPrefix = regexp.MustCompile(`^[0-9a-f]{8}$`)

// machineOf is the machine an agent serves.
func machineOf(agent string) string {
	if len(agent) > 9 && agent[8] == '-' && runPrefix.MatchString(agent[:8]) {
		return agent[9:]
	}

	return agent
}

// installNoise answers a stretch of steal in the test's time, as the
// activity reads it on a machine.
func installNoise(sim *pipelinetest.World, world *World) {
	pipelinetest.Handle1(
		sim, activities.NameNoiseSample,
		func(ctx workflow.Context, req activities.NoiseSampleRequest) (activities.NoiseSampleResult, error) {
			machine := string(pipelinetest.Agent(ctx))
			out := activities.NoiseSampleResult{Steals: []float64{}}
			previous := world.statOf(machine)

			for passed := time.Duration(0); passed < req.Span; {
				wait := min(req.Span-passed, req.Interval)
				if workflow.Sleep(ctx, wait) != nil {
					return activities.NoiseSampleResult{}, ctx.Err()
				}

				passed += wait

				current := world.statOf(machine)

				if steal, err := activities.StealPct(previous, current); err == nil {
					out.Steals = append(out.Steals, steal)
				}

				previous = current
			}

			return out, nil
		})
}

// statOf is a machine's /proc/stat: the test's own answer, or a hundred
// idle jiffies and no steal per reading.
func (w *World) statOf(machine string) activities.CPUStat {
	if w.opts.Stat != nil {
		return w.opts.Stat(machine)
	}

	w.mu.Lock()
	w.statCalls[machine]++
	calls := w.statCalls[machine]
	w.mu.Unlock()

	return activities.CPUStat{Idle: calls * idleJiffies}
}

// installMeasurement answers the calibration: the tools' container by its
// job name, the iperf3 probes, /proc/stat and the agents' facts.
func installMeasurement(sim *pipelinetest.World, world *World) {
	pipelinetest.Handle1(
		sim, activities.NameHostStat,
		func(ctx workflow.Context, _ activities.StatRequest) (activities.CPUStat, error) {
			return world.statOf(string(pipelinetest.Agent(ctx))), nil
		})

	pipelinetest.Handle1(
		sim, activities.NameMachineFacts,
		func(_ workflow.Context, req activities.FactsRequest) (spec.MachineFacts, error) {
			if world.opts.Facts != nil {
				return world.opts.Facts(machineOf(req.Agent)), nil
			}

			return spec.MachineFacts{
				Model: "Intel Xeon Platinum 8272", Vendor: "GenuineIntel", Sockets: 1, CoresPerSocket: stockVCPU, ThreadsPerCore: 1,
				VCPU: stockVCPU, RAMGB: stockRAMGB, Kernel: "6.8.0", SystemVendor: "Yandex Cloud", Virtualized: true,
			}, nil
		})
	pipelinetest.Handle1(
		sim, activities.NameCollector,
		func(_ workflow.Context, _ activities.CollectorRequest) (activities.CollectorResult, error) {
			if world.opts.Collector == "" {
				return activities.CollectorResult{}, nil
			}

			_, port, _ := net.SplitHostPort(world.opts.Collector)

			return activities.CollectorResult{Loopback: world.opts.Collector, Bridge: net.JoinHostPort(intakeBridge, port)}, nil
		})
	sim.Handle("docker.job", func(ctx workflow.Context, args []any) (any, error) {
		var job dockerlib.JobSpec
		if err := pipelinetest.Decode(args, 0, &job); err != nil {
			return nil, fmt.Errorf("docker.job: %w", err)
		}

		world.mu.Lock()
		world.jobs = append(world.jobs, Job{Image: job.Config.Image, Env: job.Config.Env})
		world.mu.Unlock()

		if world.opts.JobFail != nil {
			if err := world.opts.JobFail(job.Name); err != nil {
				return nil, err
			}
		}

		if world.opts.JobHang != nil && world.opts.JobHang(job.Name) {
			// As the agent's job does: it ends when its activity is
			// canceled, not by itself.
			_ = workflow.Await(ctx, func() bool { return ctx.Err() != nil })

			world.mu.Lock()
			world.stopped = append(world.stopped, job.Name)
			world.mu.Unlock()

			return dockerlib.JobReport{}, ctx.Err()
		}

		switch job.Name {
		case "stroppy-calib":
			return dockerlib.JobReport{Stdout: world.calibLines(string(pipelinetest.Agent(ctx)))}, nil
		case "stroppy-iperf":
			bits := fmt.Sprintf(`{"end":{"sum_received":{"bits_per_second":%.3e}}}`, world.bandwidth()*bitsPerGigabit)

			return dockerlib.JobReport{Stdout: bits}, nil
		default:
			return dockerlib.JobReport{}, nil
		}
	})
}

// StoppedJobs are the hanging containers the run stopped by canceling
// their activity, in order.
func (w *World) StoppedJobs() []string {
	w.mu.Lock()
	defer w.mu.Unlock()

	return append([]string(nil), w.stopped...)
}

// Jobs are the containers the run started so far, in order.
func (w *World) Jobs() []Job {
	w.mu.Lock()
	defer w.mu.Unlock()

	return append([]Job{}, w.jobs...)
}

// intakeBridge is the docker bridge address of a simulated intake: the
// same port on docker's default gateway.
const intakeBridge = "172.17.0.1"

// calibLines is the tools' output for a machine: the stock measurement, or
// the world's own.
func (w *World) calibLines(machine string) string {
	calib := activities.Calib{
		CPUST: referenceEvents, CPUMT: referenceEvents, MemGBps: stockMemGBps,
		DiskIOPS: stockDiskIOPS, DiskMBps: stockDiskMBps,
	}

	if w.opts.Calib != nil {
		measured, answered := w.opts.Calib(machine)
		if !answered {
			return "sysbench: error\n"
		}

		calib = measured
	}

	return fmt.Sprintf(`{"metric":"cpu_st","value":%.3f}
{"metric":"cpu_mt","value":%.3f}
{"metric":"mem_gbps","value":%.3f}
{"metric":"disk_iops","value":%.3f}
{"metric":"disk_mbps","value":%.3f}
`, calib.CPUST, calib.CPUMT, calib.MemGBps, calib.DiskIOPS, calib.DiskMBps)
}

// bandwidth is what a probe reads.
func (w *World) bandwidth() float64 {
	if w.opts.Bandwidth != nil {
		return w.opts.Bandwidth("", "")
	}

	return probeGbps
}

// emulateHostTool answers the tools the platform's own host steps read
// from: readlink resolves a path to itself, findmnt names the first
// directory of a path as its mount point, mkdir and test succeed.
func emulateHostTool(argv []string) (activities.HostCommandResult, bool) {
	if len(argv) == 0 {
		return activities.HostCommandResult{}, false
	}

	last := argv[len(argv)-1]

	switch argv[0] {
	case "readlink":
		return activities.HostCommandResult{Tail: last + "\n"}, true
	case "findmnt":
		return activities.HostCommandResult{Tail: firstDirectory(last) + "\n"}, true
	case "mkdir", "test":
		return activities.HostCommandResult{}, true
	}

	return activities.HostCommandResult{}, false
}

// firstDirectory is the first directory of an absolute path.
func firstDirectory(p string) string {
	if i := strings.Index(p[1:], "/"); i >= 0 {
		return p[:i+1]
	}

	return p
}

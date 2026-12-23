package packrun

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/library/docker/dockertest"
	"github.com/graphene-ci/library/k8s/k8stest"
	"github.com/graphene-ci/pipeline/pkg/id"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/graphene-ci/pipeline/pkg/ref"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// simDeadlock is the wall time a workflow task of a simulation may take
// before Temporal's deadlock detector fires. The production default is one
// second; a virtual-time run under a loaded race runner takes longer per
// turn, and a real blocking call still fails, at the environment's own test
// timeout.
const simDeadlock = 10 * time.Second

// Simulated runs of the whole stroppy-pack-run workflow on Graphene's
// pipelinetest: machines turn Ready and agents connect through k8stest,
// containers are dockertest records, the registry, the machines' files
// and programs and the metrics API are packruntest's world. No cloud, no
// docker daemon, no Temporal server.

// The simulation's calibration: the reference platform's vCPU scores 1500
// events per second on one thread; a steal p95 past five percent is noise.
const (
	referenceVCPU = 1500
	noisySteal    = 5
)

const (
	simTenant = "acme"
	simRunID  = "8f1c3f2a-0000-4000-8000-000000000001"
	simToken  = "stc_run_secret"
	// agentConnects is how long a machine takes to boot and its agent to
	// reach the server after the VM runs.
	agentConnects = 75 * time.Second
)

const stdSrc = `
def release(v):
    return struct(image = "ghcr.io/stroppy-io/stroppy:" + v, version = v)
def progress(step):
    return None
stroppy = struct(release = release, progress = progress, LOAD_DATA = "load_data", RUN = "run")
`

const localesSrc = `{"title":"x","inputs.warehouses":"w","steps.run":"run","measures.tps":"tps","files.report":"r","failures.broken":"b"}`

// defaultStep is the test module's step: ten seconds planned.
const defaultStep = `s_run = step("run", expected = seconds(10))`

// xModule is xSrc with its step declared the given way.
func xModule(body, stepDecl string) string {
	return strings.Replace(xSrc(body), defaultStep, stepDecl, 1)
}

// xSrc is the package's test module around a run body: one machine with a
// service on it, one step, one measure, one file, one failure.
func xSrc(body string) string {
	return `
load("stroppy/std@v0/stroppy.star", "stroppy")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = seconds(10))
tps = measure("tps", unit = "reqps", better = "higher")
report = file("report")
broken = failure("broken", params = ["check"])
def stand(i, env):
    db = role("db", count = 1)
    svc = service("svc", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"])
    return [db, svc, link(db, svc)]
def run(ctx, i, st):
` + body + `
x = test("acme/x", "0.1.0", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], files = [report], failures = [broken], run = run)
`
}

// stdPack is the manifest of the package the simulated tests load.
const stdPack = `pack(name = "stroppy/std", version = "0.12.0", abi = 1)`

// atVersion is a test's source at the version given.
func atVersion(source, ver string) string {
	return strings.Replace(source, `"acme/x", "0.1.0"`, fmt.Sprintf(`"acme/x", %q`, ver), 1)
}

// packOf is the closure of acme/x@v0 (the version given) on stroppy/std.
func packOf(t *testing.T, pkgVersion, body, stepDecl string) *spec.Closure {
	t.Helper()

	document := &spec.Closure{Modules: map[string]spec.ClosureModule{}}
	for addr, set := range map[string]struct {
		version string
		files   map[string]string
	}{
		"acme/x@v0":      {pkgVersion, map[string]string{"test.star": atVersion(xModule(body, stepDecl), pkgVersion), "locales/en.json": localesSrc, "locales/ru.json": localesSrc}},
		"stroppy/std@v0": {"0.12.0", map[string]string{"pack.star": stdPack, "stroppy.star": stdSrc}},
	} {
		files := map[string]spec.ClosureFile{}
		for name, content := range set.files {
			sum := sha256.Sum256([]byte(content))
			files[name] = spec.ClosureFile{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content)), Content: []byte(content)}
		}

		document.Modules[addr] = spec.ClosureModule{Version: set.version, Files: files}
	}

	return document
}

// simInput is the run's input: yandex, one subnet, the registry and limits
// with room for the simulation's clocks.
func simInput(digest, pkgVersion string) spec.PackRun {
	return spec.PackRun{
		RunID: simRunID, Tenant: simTenant,
		Provider: spec.Provider{
			Kind:              spec.ProviderYandex,
			Settings:          json.RawMessage(`{"cloud_id":"b1glku4lgd6gabcdefgh","folder_id":"b1gia87mbaomkfvsleds","zone":"ru-central1-d","network":{"kind":"create"}}`),
			CredentialsSecret: "yc-sa-key", ProviderConfigName: "t-acme",
		},
		Network:  spec.Network{Subnets: []spec.Subnet{{Zone: "ru-central1-d", CIDR: "10.130.0.0/28"}}},
		Registry: spec.Registry{URL: "https://registry.test", TokenSecret: "pack-token"},
		Closure:  spec.ClosureRef{SHA256: digest},
		Test:     "acme/x@" + pkgVersion, Inputs: map[string]any{"warehouses": 4},
		Observability: spec.Observability{Labels: map[string]string{spec.ScopeRun: simRunID, spec.ScopeNamespace: "t-" + simTenant}},
		Machines:      spec.MachineDefaults{Image: "ubuntu-2404-lts", DiskType: "network-ssd", Zone: "ru-central1-d"},
		// The launch's machine for every role the simulated packages declare.
		Binding: spec.Binding{Machines: map[string]spec.MachineBinding{
			"db": {VCPU: 8, RAMGB: 32}, "runner": {VCPU: 8, RAMGB: 32},
		}},
		Lineup: spec.DefaultLineup(),
		Calibration: spec.Calibration{
			Image: "registry.stroppy.io/stroppy-io/calib:1", Version: "1", ReferenceVCPU: referenceVCPU, StealThreshold: noisySteal, IntervalMS: 5_000,
			Seconds: spec.CalibSeconds{CPU: 5, Memory: 5, DiskRand: 10, DiskSeq: 5},
		},
		MetricsURL: "https://vm.test",
		Limits: spec.PackLimits{
			RunTimeoutMS: 3_600_000, ProgressIntervalMS: 5_000,
			MaxSteps: 1_000_000, MaxRecords: 1_000, MaxMachines: 4,
		},
	}
}

// sim is one simulated run's world.
type sim struct {
	w       *pipelinetest.World
	world   *packruntest.World
	objects *k8stest.Objects
	events  []string
	// onEvent is told every milestone as it is emitted.
	onEvent func(env *testsuite.TestWorkflowEnvironment, name string)
	// payloads are the milestones' payloads, in the order they were emitted.
	payloads []emitted
	// attached are the containers the run attached to by name.
	attached []string
}

func newSim(t *testing.T, closure *spec.Closure, opts packruntest.Options) *sim {
	t.Helper()

	var suite testsuite.WorkflowTestSuite
	w := pipelinetest.Install(t, suite.NewTestWorkflowEnvironment())
	s := &sim{w: w, objects: k8stest.Install(w)}
	dockertest.Install(w, "28.5.2")

	opts.Tenant, opts.Token, opts.Closure = simTenant, simToken, closure
	s.world = packruntest.Install(w, opts)
	t.Cleanup(s.world.Close)

	w.Handle(events.ActivityName, func(_ workflow.Context, args []any) (any, error) {
		var req struct {
			Name    string          `json:"name"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := pipelinetest.Decode(args, 0, &req); err != nil {
			return nil, err
		}

		s.events = append(s.events, req.Name)
		s.payloads = append(s.payloads, emitted{Name: req.Name, Payload: req.Payload})
		if s.onEvent != nil {
			s.onEvent(s.w.Env, req.Name)
		}

		return struct{}{}, nil
	})

	converge(w, s.objects)

	return s
}

// converge makes every declared Crossplane object Ready in virtual time
// and connects every declared agent: nothing here knows the names a stand
// produces, the world reports each record as it is declared.
func converge(w *pipelinetest.World, objects *k8stest.Objects) {
	machines := 0
	w.OnDeclare(func(r pipelinetest.Resource) {
		name := string(r.Ref)
		switch {
		case strings.HasPrefix(name, "agent/"):
			agent := id.AgentId(strings.TrimPrefix(name, "agent/"))
			w.Env.RegisterDelayedCallback(func() { w.Connect(agent) }, agentConnects)
		case strings.HasPrefix(name, "k8s."):
			kind, _, _ := strings.Cut(name, "/")
			delay, ip := 3*time.Second, ""
			switch {
			case strings.HasSuffix(kind, ".Instance"):
				machines++
				delay, ip = 40*time.Second, fmt.Sprintf("10.130.0.%d", 9+machines)
			case strings.HasSuffix(kind, ".Disk"):
				delay = 8 * time.Second
			}

			live := readyObject(name, ip)
			w.Env.RegisterDelayedCallback(func() { _ = objects.Set(r.Ref, live) }, delay)
		}
	})
}

// readyObject is the observed status of a converged object.
func readyObject(name, ip string) map[string]any {
	short := name[strings.LastIndexByte(name, '/')+1:]
	at := map[string]any{
		"id": "sim-" + short, "status": "running", "instanceState": "running",
		"ydbFullEndpoint": "grpcs://ydb.serverless.yandexcloud.net:2135/?database=/ru-central1/b1gsim/" + short,
	}
	if ip != "" {
		at["networkInterface"] = []any{map[string]any{"ipAddress": ip}}
		at["privateIp"] = ip
	}

	return map[string]any{"status": map[string]any{
		"conditions": []any{map[string]any{"type": "Ready", "status": "True", "reason": "Available"}},
		"atProvider": at,
	}}
}

// execute runs the workflow to its end and reads the result: the workflow's
// own, or the partial one the failure carries in its details.
func (s *sim) execute(t *testing.T, in spec.PackRun, before func(*testsuite.TestWorkflowEnvironment)) (spec.PackResult, error) {
	t.Helper()

	if before != nil {
		before(s.w.Env)
	}

	s.w.Env.ExecuteWorkflow(pipelinetest.Workflow(s.w, PipelineID, Run), &in)

	var result spec.PackResult

	werr := s.w.Env.GetWorkflowError()
	if werr == nil {
		require.NoError(t, s.w.Env.GetWorkflowResult(&result))

		return result, nil
	}

	var app *temporal.ApplicationError
	if errors.As(werr, &app) {
		_ = app.Details(&result)
	}

	var panicked *temporal.PanicError
	if errors.As(werr, &panicked) {
		t.Logf("workflow panic:\n%s", panicked.StackTrace())
	}

	for level, err := 0, werr; err != nil && level < 6; level++ {
		t.Logf("workflow error level %d %T: %.200s", level, err, err.Error())
		err = errors.Unwrap(err)
	}

	return result, werr
}

// typedFailure is the failure of a failed run, read from the partial result
// the failure carries in its details (Temporal keeps nothing else of the
// error's own type).
func typedFailure(t *testing.T, result spec.PackResult) *spec.Failure {
	t.Helper()
	require.NotNil(t, result.Failure, "a failed run carries its failure in the result")

	return result.Failure
}

// rowValue is a measure's recorded value.
func rowValue(result spec.PackResult, measure string) float64 {
	for _, row := range result.Rows {
		if row.Measure == measure {
			return row.Value
		}
	}

	return 0
}

// hasEvent tells whether a milestone was emitted.
func (s *sim) hasEvent(name string) bool {
	for _, event := range s.events {
		if event == name {
			return true
		}
	}

	return false
}

// emitted is a milestone with the JSON of its payload.
type emitted struct {
	Name    string
	Payload json.RawMessage
}

// payloadOf is the payload of the first milestone of that name, decoded.
func (s *sim) payloadOf(t *testing.T, name string) map[string]any {
	t.Helper()

	for _, event := range s.payloads {
		if event.Name != name {
			continue
		}

		var out map[string]any
		require.NoError(t, json.Unmarshal(event.Payload, &out))

		return out
	}

	require.FailNow(t, "the milestone was not emitted", name)

	return nil
}

// lastPayloadOf is the last payload of a milestone: a later report
// replaces an earlier one.
func (s *sim) lastPayloadOf(t *testing.T, name string) map[string]any {
	t.Helper()

	for i := len(s.payloads) - 1; i >= 0; i-- {
		if s.payloads[i].Name != name {
			continue
		}

		var out map[string]any
		require.NoError(t, json.Unmarshal(s.payloads[i].Payload, &out))

		return out
	}

	require.FailNow(t, "the milestone was not emitted", name)

	return nil
}

// requireSnapshots asserts the network snapshots a network.checked report
// names: one per machine, under the label, each a stored artifact.
func requireSnapshots(t *testing.T, s *sim, checked map[string]any, label string, machines ...string) {
	t.Helper()

	snaps, ok := checked["snapshots"].([]any)
	require.True(t, ok, "the snapshots: %v", checked["snapshots"])

	got := make([]string, 0, len(snaps))

	for _, raw := range snaps {
		snap, isMap := raw.(map[string]any)
		require.True(t, isMap)

		machine, _ := snap["machine"].(string)
		if snap["artifact"] != "artifact/"+spec.SnapshotArtifactName(simRunID, label, machine) {
			continue
		}

		_, stored := s.w.Resource(ref.OwnerRef(snap["artifact"].(string)))
		require.True(t, stored, "artifact of %s", machine)

		got = append(got, machine)
	}

	require.ElementsMatch(t, machines, got)
}

// machineNames are the names of the run's machines.
func machineNames(result spec.PackResult) []string {
	names := make([]string, 0, len(result.Machines))
	for _, machine := range result.Machines {
		names = append(names, machine.Name)
	}

	return names
}

// liveInstances are the VMs still there.
func (s *sim) liveInstances() []string {
	var out []string
	for _, r := range s.w.Resources() {
		if strings.Contains(string(r.Ref), ".Instance/") && r.Phase != "deleted" {
			out = append(out, string(r.Ref))
		}
	}

	return out
}

// stoodResources are the resources handed to a stand.
func (s *sim) stoodResources(owner string) []string {
	var out []string
	for _, r := range s.w.Resources() {
		if strings.HasPrefix(string(r.Owner), owner) {
			out = append(out, string(r.Ref))
		}
	}

	return out
}

// omitReport is stroppy's report on a machine: a histogram per stream under
// every metric; machineReport is a file a run saves from its machine.
const (
	omitReport    = `{"schema":4,"metrics":{"q1":{"average":12.5,"series":[{"a":1}]},"q2":{"series":[]}},"runs":[{"name":"main","secret":"s"}]}`
	machineReport = "the report, as stroppy wrote it"
)

// blobText is the text of the blob a saved file's record points to.
func blobText(t *testing.T, s *sim, file spec.FileRef) string {
	t.Helper()

	res, ok := s.w.Resource(ref.OwnerRef("artifact/" + file.Name))
	require.True(t, ok, "the saved file is a record of Graphene")

	var state pipeline.ArtifactState
	require.NoError(t, json.Unmarshal(res.State, &state))

	data, ok := s.w.Blob(state.Blob)
	require.True(t, ok, "the bytes are in the blob store")

	return string(data)
}

const happyBody = `    r = ctx.container(st.db.first(), "ghcr.io/stroppy-io/tool:1", args = ["--version"], step = s_run)
    if not r.ok:
        ctx.fail(broken, check = "exit %d" % r.exit_code)
    ctx.record(values = {tps: 42.0})
    ctx.save(report, content = "done\n")`

// Every scenario of a pack run: the phases, the typed failures with their
// positions, the data a non-zero exit is, the cancellation, the
// kept stand and the refusal of a bound stand.
func TestSimulatedPackRun(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		version string
		body    string
		opts    func() packruntest.Options
		input   func(in *spec.PackRun)
		before  func(env *testsuite.TestWorkflowEnvironment)
		onEvent func(env *testsuite.TestWorkflowEnvironment, name string)
		check   func(t *testing.T, s *sim, result spec.PackResult, werr error)
		// seed puts on a machine what no primitive of the run wrote.
		seed func(s *sim)
	}{
		{
			// A file is read without what no measure needs: its machine takes
			// the members out before the text travels; the file itself keeps
			// everything.
			name: "a file is read without the members the run omits", version: "0.1.0",
			body: `    ctx.files.write(st.db.first(), {"/ws/out/report.json": '{"schema":4,"metrics":{"q1":{"average":12.5,"series":[{"a":1}]},"q2":{"series":[]}},"runs":[{"name":"main","secret":"s"}]}'})
    read = ctx.file.read(st.db.first(), "/ws/out/report.json", omit = ["metrics.*.series", "runs.*.secret"])
    whole = ctx.file.read(st.db.first(), "/ws/out/report.json")
    ctx.save(report, content = {"answer": json.decode(read.text), "whole": json.decode(whole.text)})`,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				require.Len(t, result.Files, 1)

				var saved struct {
					Answer json.RawMessage `json:"answer"`
					Whole  json.RawMessage `json:"whole"`
				}
				require.NoError(t, json.Unmarshal([]byte(blobText(t, s, result.Files[0])), &saved))
				require.JSONEq(t, `{"schema":4,"metrics":{"q1":{"average":12.5},"q2":{}},"runs":[{"name":"main"}]}`, string(saved.Answer))
				require.JSONEq(t, omitReport, string(saved.Whole), "only the answer lost members")
			},
		},
		{
			// A saved file is a machine's own: it leaves the machine as it
			// is, with the digest and size its machine measured; the run's
			// content never carries it.
			name: "a saved file is a machine's file", version: "0.1.0",
			body: `    ctx.files.write(st.db.first(), {"/ws/out/report.json": "the report, as stroppy wrote it"})
    ctx.save(report, m = st.db.first(), path = "/ws/out/report.json")`,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				require.Len(t, result.Files, 1)
				file := result.Files[0]
				require.Equal(t, "report", file.Key)
				require.Equal(t, int64(len(machineReport)), file.Size)
				require.Equal(t, fileDigest(machineReport), file.SHA256)

				res, ok := s.w.Resource(ref.OwnerRef("artifact/" + file.Name))
				require.True(t, ok, "the machine's file is a record of Graphene")
				require.Equal(t, ref.OwnerRef("stand/"+PipelineID), res.Owner, "handed to the stand")
				require.Equal(t, machineReport, blobText(t, s, file))
			},
		},
		{
			// A file to store is content, or a machine and a path together.
			name: "a save without content names a machine and a path", version: "0.1.0",
			body: `    ctx.save(report, m = st.db.first())`,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailurePackage, failure.Type)
				require.Equal(t, spec.FailEval, failure.Key)
				require.ErrorContains(t, errors.New(failure.Error), "machine and a path")
				require.Empty(t, result.Files)
			},
		},
		{
			// The run's bound is the only time bound: past it the hanging
			// container stops at once, its activity canceled, and the run ends in
			// run_timeout at the step it was in.
			name: "the run's bound stops a hanging container", version: "0.1.0",
			body: `    ctx.container(st.db.first(), "ghcr.io/stroppy-io/tool:1", args = ["--version"], step = s_run)`,
			opts: func() packruntest.Options {
				return packruntest.Options{JobHang: func(name string) bool { return strings.Contains(name, "-ctx-") }}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailureTimeout, failure.Type)
				require.Equal(t, spec.FailRunTimeout, failure.Key)
				require.Equal(t, "run", failure.Step)
				require.Len(t, s.world.StoppedJobs(), 1, "the container was canceled, not left running")
			},
		},
		{
			// A file the engine cannot carry as an answer is refused by name:
			// sent as it is, Temporal refuses the payload itself, the call
			// cannot report its failure, and the activity is retried without
			// end (the report of a full TPC-H on the cloud).
			name: "a file the engine cannot carry is refused by name", version: "0.1.0",
			body: `    read = ctx.file.read(st.db.first(), "/ws/out/big.json")
    ctx.save(report, content = "refused: " + read.error if not read.ok else read.text)`,
			seed: func(s *sim) {
				s.world.SetFile(id.AgentId("db-1"), "/ws/out/big.json", strings.Repeat("a", spec.MaxPayloadBytes+1))
			},
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				require.Nil(t, result.Failure)
				require.Len(t, result.Files, 1)
				require.Equal(t, int64(len("refused: too_large")), result.Files[0].Size)
			},
		},
		{
			// The bytes of a saved file are an activity's argument.
			name: "a saved file the engine cannot carry fails the run by name", version: "0.1.0",
			body: `    ctx.save(report, content = "x" * 2000000)`,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailurePlatform, failure.Type)
				require.Equal(t, spec.FailTooLarge, failure.Key)
				require.Equal(t, map[string]string{
					"what": "saved file", "limit": "2097152",
					"size": strconv.Itoa(activities.PayloadSize([]byte(strings.Repeat("x", 2000000)))),
				}, failure.Params)
				require.Empty(t, result.Files)
			},
		},
		{
			name: "files the engine cannot carry never travel to a machine", version: "0.1.0",
			body: `    ctx.files.write(st.db.first(), {"/tmp/big.txt": "x" * 2200000})`,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailTooLarge, failure.Key)
				require.Equal(t, map[string]string{
					"what": "files", "limit": "2097152",
					"size": strconv.Itoa(activities.PayloadSize(activities.HostWriteRequest{
						Files: map[string]string{"/tmp/big.txt": strings.Repeat("x", 2200000)},
					})),
				}, failure.Params)
				for _, files := range s.world.Files() {
					require.NotContains(t, files, "/tmp/big.txt")
				}
			},
		},
		{
			name: "a file of a container the engine cannot carry never travels", version: "0.1.0",
			body: `    ctx.container(st.db.first(), "ghcr.io/stroppy-io/tool:1", args = ["--version"], files = {"/etc/big.txt": "x" * 2200000}, step = s_run)`,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailTooLarge, failure.Key)
				require.Equal(t, "container files", failure.Params["what"])
				require.Equal(t, "2097152", failure.Params["limit"])
				for _, job := range s.world.Jobs() {
					require.NotEqual(t, "ghcr.io/stroppy-io/tool:1", job.Image, "the container ran without its file")
				}
			},
		},
		{
			// Every machine of the run reports its host: node_exporter reads
			// the host's root through a read-only mount and the executor
			// scrapes it, as the old compiler did on every machine.
			name: "every machine runs the platform's node exporter", version: "0.1.0", body: happyBody,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				require.NotEmpty(t, result.Machines)
				require.Contains(t, s.world.Pulls(), spec.NodeExporterImage)

				for _, machine := range result.Machines {
					name := spec.ContainerName(simRunID, machine.Name+"-"+spec.NodeExporterKey)
					res, ok := s.w.Resource(ref.OwnerRef(string(dockerlib.ContainerKind) + "/" + name))
					require.True(t, ok, "no node exporter on %s", machine.Name)
					require.Equal(t, spec.NodeExporterKey, res.Labels[kindService])

					var declared dockerlib.Spec
					require.NoError(t, json.Unmarshal(res.Spec, &declared))
					require.Equal(t, spec.NodeExporterImage, declared.Config.Image)
					require.Equal(t, "http://127.0.0.1:9100/metrics", declared.Scrape)
					require.Contains(t, declared.Config.Cmd, "--path.rootfs=/host")
					require.Contains(t, declared.Config.Cmd, "--web.listen-address=127.0.0.1:9100", "loopback only")
					require.Equal(t, "host", string(declared.Host.NetworkMode))
					require.Len(t, declared.Host.Mounts, 1)
					require.Equal(t, "/", declared.Host.Mounts[0].Source)
					require.Equal(t, "/host", declared.Host.Mounts[0].Target)
					require.True(t, declared.Host.Mounts[0].ReadOnly)
				}
			},
		},
		{
			name: "happy path", version: "0.1.0", body: happyBody,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				require.Nil(t, result.Failure)
				require.Equal(t, "acme/x@0.1.0", result.Test)
				require.Len(t, result.Steps, 1)
				require.Equal(t, "run", result.Steps[0].Key)
				require.False(t, result.Steps[0].TimedOut)
				require.InDelta(t, 42.0, rowValue(result, "tps"), 1e-9)
				require.Len(t, result.Files, 1)
				require.Equal(t, "report", result.Files[0].Key)
				require.Equal(t, int64(5), result.Files[0].Size)

				// The stand was deployed: the service's image pulled, its
				// health waited for; the tool ran as a container.
				require.ElementsMatch(t, []string{"ghcr.io/stroppy-io/svc:1", spec.NodeExporterImage, "ghcr.io/stroppy-io/tool:1"}, s.world.Pulls())
				require.Len(t, s.world.Healths(), 1)
				require.True(t, strings.HasSuffix(s.world.Healths()[0], "svc"), s.world.Healths()[0])

				t.Logf("last events: %v", s.events[max(0, len(s.events)-10):])
				t.Logf("pulls: %v healths: %v", s.world.Pulls(), s.world.Healths())

				// Milestones in order: deploy and netcheck before the step,
				// the tool's window closed before the measure and the file
				// it produced, teardown last.
				require.Equal(t, events.PhaseStarted, s.events[0])
				require.True(t, s.hasEvent(PlatformDeploy))
				require.True(t, before(s.events, PlatformDeploy, StepStarted))
				require.True(t, before(s.events, PlatformNetcheck, StepStarted))
				require.True(t, before(s.events, StepFinished, MeasureRecorded))
				require.True(t, before(s.events, StepFinished, FileSaved))
				require.True(t, s.hasEvent(PlatformTeardown))

				// Every machine leaves its final snapshot (kernel warnings,
				// disks, network at the end) before it goes.
				requireSnapshots(t, s, s.lastPayloadOf(t, events.NetworkChecked), "final", machineNames(result)...)

				// The machines are gone.
				require.Empty(t, s.liveInstances())
			},
		},
		{
			// A package's own snapshot is an artifact reported with the
			// run's connectivity, numbered in the run.
			name: "a package snapshot is an artifact", version: "0.1.0",
			body: `    ctx.snapshot(st.db.first())
    ctx.sleep(seconds(0), step = s_run)`,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				requireSnapshots(t, s, s.lastPayloadOf(t, events.NetworkChecked), "snapshot1", "db-1")
			},
		},
		{
			name: "non-zero exit is data", version: "0.1.0",
			body: `    r = ctx.command(st.db.first(), ["sync; touch /pwned"], step = s_run)
    ctx.record(values = {tps: float(r.exit_code)})`,
			opts: func() packruntest.Options {
				return packruntest.Options{Command: func(_ id.AgentId, argv []string) (int, string) {
					if argv[0] == "sync; touch /pwned" {
						return 3, "partial output"
					}

					return 0, ""
				}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				// One program, one argument: what would be code to a shell
				// stayed one argument.
				require.Len(t, s.world.Commands(), 1)
				require.Equal(t, []string{"sync; touch /pwned"}, s.world.Commands()[0].Argv)
				require.InDelta(t, 3.0, rowValue(result, "tps"), 1e-9)
			},
		},
		{
			name: "ctx.fail is a test failure at its step", version: "0.1.0",
			body: `    ctx.sleep(seconds(0), step = s_run)
    ctx.fail(broken, check = "bad state")`,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailureTest, failure.Type)
				require.Equal(t, "broken", failure.Key)
				require.Equal(t, map[string]string{"check": "bad state"}, failure.Params)
				require.Equal(t, "run", failure.Step)
				require.Equal(t, "acme/x@0.1.0/test.star", failure.Position.File)
				require.Positive(t, failure.Position.Line)
				// The partial result repeats the failure; the stand is gone.
				require.Equal(t, failure, result.Failure)
				require.True(t, s.hasEvent(PlatformTeardown))

				// Every machine of the failed run is snapshotted first: what
				// the failure cannot name (an OOM kill, a dropped link).
				requireSnapshots(t, s, s.lastPayloadOf(t, events.NetworkChecked), "failure", machineNames(result)...)
				require.Empty(t, s.liveInstances())
			},
		},
		{
			name: "ctx.fail with a cause is a tool failure", version: "0.1.0",
			body: `    r = ctx.command(st.db.first(), ["check"], step = s_run)
    if not r.ok:
        ctx.fail(broken, cause = r)`,
			opts: func() packruntest.Options {
				return packruntest.Options{Command: func(_ id.AgentId, _ []string) (int, string) { return 2, "" }}
			},
			check: func(t *testing.T, _ *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailureTool, failure.Type)
				require.Equal(t, "broken", failure.Key)
				require.NotNil(t, failure.Cause)
				require.Equal(t, 2, failure.Cause.ExitCode)
				require.Equal(t, failure, result.Failure)
			},
		},
		{
			name: "a package error names its position", version: "0.1.0",
			body: `    ctx.sleep(seconds(0), step = s_run)
    x = 1 / 0`,
			check: func(t *testing.T, _ *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailurePackage, failure.Type)
				require.Equal(t, "acme/x@0.1.0/test.star", failure.Position.File)
				require.Positive(t, failure.Position.Line)
				require.Contains(t, failure.Error, "division by zero")
				require.Equal(t, failure, result.Failure)
			},
		},
		{
			// A path that does not pass ends the deploy, and the milestone
			// names the path as the server reads it: the machine that
			// dialed, the machine it dialed, the port and the outcome. The
			// test's container on the database machine is the source.
			name: "a link that does not pass ends the deploy", version: "0.1.0", body: happyBody,
			opts: func() packruntest.Options {
				return packruntest.Options{Probe: func(agent id.AgentId, target activities.NetTarget) activities.NetPairResult {
					// The test's container on the database machine dials the tool's
					// service there; its agent is named after the run.
					if !strings.HasSuffix(string(agent), "-db-1") {
						return activities.NetPairResult{NetTarget: target, Outcome: activities.NetOK, LatencyMs: 1, Attempts: 1}
					}

					return activities.NetPairResult{NetTarget: target, Outcome: activities.NetRefused, Error: "dial tcp: connection refused"}
				}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()

				failure := typedFailure(t, result)
				require.Equal(t, spec.FailurePlatform, failure.Type)
				require.Equal(t, spec.FailLink, failure.Key)

				checked := s.payloadOf(t, events.NetworkChecked)
				require.EqualValues(t, 1, checked["failed"])
				pairs, ok := checked["pairs"].([]any)
				require.True(t, ok, "the failed paths: %v", checked["pairs"])
				require.Len(t, pairs, 1)
				pair, ok := pairs[0].(map[string]any)
				require.True(t, ok)
				require.Equal(t, "db-1", pair["from"])
				require.Equal(t, "db-1", pair["to"])
				require.EqualValues(t, 22, pair["port"], "a role's machines are dialed on ssh")
				require.Equal(t, "refused", pair["outcome"])

				// Both ends of the failed path are snapshotted, and each
				// snapshot is an artifact the stand keeps: the machines go with
				// the run.
				requireSnapshots(t, s, s.lastPayloadOf(t, events.NetworkChecked), "probe", "db-1")
			},
		},
		{
			// The daemon's refusal of the test's own container is the
			// platform's failure under its own key, not a fault of the
			// package's code.
			name: "a job the daemon refuses is a platform failure", version: "0.1.0", body: happyBody,
			opts: func() packruntest.Options {
				return packruntest.Options{JobFail: func(string) error {
					return errors.New("create local container: Conflict. The container name is already in use")
				}}
			},
			check: func(t *testing.T, _ *sim, result spec.PackResult, werr error) {
				t.Helper()

				failure := typedFailure(t, result)
				require.Equal(t, spec.FailurePlatform, failure.Type)
				require.Equal(t, spec.FailDeploy, failure.Key)
				require.Equal(t, "run", failure.Step)
				require.Contains(t, failure.Error, "already in use")
			},
		},
		{
			// A container of the run is told where its telemetry goes by the
			// standard environment: the executor's local OTLP intake.
			name: "a container gets the executor's intake", version: "0.1.0", body: happyBody,
			opts: func() packruntest.Options { return packruntest.Options{Collector: "127.0.0.1:43127"} },
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				require.Equal(t, packruntest.Job{Image: "ghcr.io/stroppy-io/tool:1", Env: []string{
					"OTEL_RESOURCE_ATTRIBUTES=stroppy_run_id=" + simRunID + ",stroppy_tenant=" + simTenant + ",stroppy_machine=db-1,stroppy_step=run",
					"OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:43127",
				}}, s.world.Jobs()[len(s.world.Jobs())-1])
			},
		},
		{
			// An executor without a door has no intake: nothing is exported.
			name: "no intake exports nothing", version: "0.1.0", body: happyBody,
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				for _, job := range s.world.Jobs() {
					require.NotContains(t, job.Env, "OTEL_EXPORTER_OTLP_ENDPOINT=")
				}
			},
		},
		{
			// A run whose input names a collector exports there: the intake
			// is for runs that name none. The export headers a 0.7 run
			// carried reach no container: a credential is the installation's.
			name: "the run's own collector wins over the intake", version: "0.1.0", body: happyBody,
			opts: func() packruntest.Options { return packruntest.Options{Collector: "127.0.0.1:43127"} },
			input: func(in *spec.PackRun) {
				in.Observability.OTLPEndpoint = "https://otel.example"
				in.Observability.OTLPHeaders = "authorization=Bearer t"
			},
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				require.Equal(t, packruntest.Job{Image: "ghcr.io/stroppy-io/tool:1", Env: []string{
					"OTEL_RESOURCE_ATTRIBUTES=stroppy_run_id=" + simRunID + ",stroppy_tenant=" + simTenant + ",stroppy_machine=db-1,stroppy_step=run",
					"OTEL_EXPORTER_OTLP_ENDPOINT=https://otel.example",
				}}, s.world.Jobs()[len(s.world.Jobs())-1])
			},
		},
		{
			// A tool that takes its exporter from a config file (stroppy) reads
			// the collector through ctx.
			name: "the collector is the package's to read", version: "0.1.0",
			body: `    ctx.save(report, content = ctx.collector(st.db.first()).endpoint)`,
			opts: func() packruntest.Options { return packruntest.Options{Collector: "127.0.0.1:43127"} },
			check: func(t *testing.T, _ *sim, result spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				require.Len(t, result.Files, 1)
				require.Equal(t, int64(len("http://127.0.0.1:43127")), result.Files[0].Size)
			},
		},
		{
			name: "service never ready", version: "0.1.0", body: happyBody,
			opts: func() packruntest.Options {
				return packruntest.Options{Health: func(container string) error {
					if strings.HasSuffix(container, "svc") {
						return errors.New("not healthy")
					}

					return nil
				}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailurePlatform, failure.Type)
				require.Equal(t, spec.FailServiceNotReady, failure.Key)
				require.Equal(t, failure, result.Failure)
				// The step never started.
				require.False(t, s.hasEvent(StepStarted))
			},
		},
		{
			name: "registry down", version: "0.1.0", body: happyBody,
			opts: func() packruntest.Options { return packruntest.Options{RegistryDown: true} },
			check: func(t *testing.T, s *sim, result spec.PackResult, _ error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailurePlatform, failure.Type)
				require.Equal(t, spec.FailClosure, failure.Key)
				// Nothing was provisioned.
				require.Empty(t, s.w.Resources())
			},
		},
		{
			name:    "cancel while sleeping is not a run timeout",
			version: "0.1.0",
			body: `    ctx.sleep(seconds(600), step = s_run)
    ctx.record(values = {tps: 7.0})`,
			onEvent: func(env *testsuite.TestWorkflowEnvironment, name string) {
				if name == StepStarted {
					env.RegisterDelayedCallback(env.CancelWorkflow, time.Second)
				}
			},
			check: func(t *testing.T, s *sim, _ spec.PackResult, werr error) {
				t.Helper()
				var canceled *temporal.CanceledError
				require.ErrorAs(t, werr, &canceled)
				require.Empty(t, s.liveInstances())
			},
		},
		{
			name:    "run deadline still reports a timeout",
			version: "0.1.0",
			body:    `    ctx.sleep(seconds(600), step = s_run)`,
			input:   func(in *spec.PackRun) { in.Limits.RunTimeoutMS = (2 * time.Minute).Milliseconds() },
			check: func(t *testing.T, _ *sim, result spec.PackResult, _ error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailureTimeout, failure.Type)
				require.Equal(t, spec.FailRunTimeout, failure.Key)
			},
		},
		{
			name: "keep hands the stand over", version: "0.1.0", body: happyBody,
			input: func(in *spec.PackRun) { in.Keep = spec.Duration(30 * time.Minute) },
			check: func(t *testing.T, s *sim, _ spec.PackResult, werr error) {
				t.Helper()
				require.NoError(t, werr)
				require.NotEmpty(t, s.stoodResources("stand/"))
				require.True(t, s.hasEvent(events.StandKept))
			},
		},
		{
			name: "a bound stand is refused", version: "0.1.0", body: happyBody,
			input: func(in *spec.PackRun) {
				in.Binding = spec.Binding{Stands: map[string]spec.StandBinding{"db": {Stand: "stand-old", Machines: []string{"old-1"}}}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult, werr error) {
				t.Helper()
				failure := typedFailure(t, result)
				require.Equal(t, spec.FailRefused, failure.Key)
				require.NotNil(t, failure.Refusal)
				require.Equal(t, RefusalStandNotBound, failure.Refusal.Key)
				require.Equal(t, failure.Refusal, result.Refusal)
				require.Empty(t, s.w.Resources())
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			closure := packOf(t, c.version, c.body, defaultStep)
			digest, err := closure.Digest()
			require.NoError(t, err)

			var opts packruntest.Options
			if c.opts != nil {
				opts = c.opts()
			}

			s := newSim(t, closure, opts)
			s.onEvent = c.onEvent
			if c.seed != nil {
				c.seed(s)
			}
			in := simInput(digest, c.version)
			if c.input != nil {
				c.input(&in)
			}

			result, werr := s.execute(t, in, c.before)
			c.check(t, s, result, werr)
		})
	}
}

// before tells whether one milestone came before another.
func before(events []string, first, second string) bool {
	seen := false
	for _, event := range events {
		if event == first {
			seen = true
		}

		if event == second {
			return seen
		}
	}

	return false
}

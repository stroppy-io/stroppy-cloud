package packrun

import (
	"strings"
	"testing"
	"time"

	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/id"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The stand of the scenarios: two database-tier machines with facts and
// addresses, one of them keeping the service the package declares.
const labStand = "perf-lab"

func labMachines() []spec.BroughtMachine {
	return []spec.BroughtMachine{
		{
			Name: "pg-1", Labels: map[string]string{"tier": "db"}, IP: "10.0.0.11",
			Facts:    &spec.MachineFacts{Model: "Intel Xeon Platinum 8272", Vendor: "GenuineIntel", VCPU: 8, RAMGB: 32, Virtualized: true},
			Services: []spec.BroughtService{{Name: "old-pg", Key: "svc", Image: "ghcr.io/stroppy-io/svc:1"}},
		},
		{Name: "pg-2", Labels: map[string]string{"tier": "db"}, IP: "10.0.0.12", Facts: &spec.MachineFacts{VCPU: 8, RAMGB: 32}},
	}
}

// seedStand supplies the stand's agents as foreign records — what
// AttachAgent recognizes — connected, with their facts' digest.
func (s *sim) seedStand(machines []spec.BroughtMachine) {
	for _, machine := range machines {
		state := pipeline.AgentState{AgentConnected: true, Addresses: []string{machine.IP}}
		if machine.Facts != nil {
			state.FactsDigest = "facts/" + machine.Name
		}

		s.w.SeedAgent(id.AgentId(machine.Name), machine.Labels, state)
	}

	s.w.Stand(labStand)
	s.w.Handle("docker.attach", func(_ workflow.Context, args []any) (any, error) {
		var name string
		if err := pipelinetest.Decode(args, 0, &name); err != nil {
			return nil, err
		}

		s.attached = append(s.attached, name)

		return dockerlib.Info{Id: "kept-" + name}, nil
	})
}

// A role bound to the stand's machines runs on them (the package's db
// role counts one machine): nothing is created for it, the facts are read, and the service on a reused machine is
// attached to what the stand keeps.
func TestSimulatedPackRunStands(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		body  string
		bind  func(in *spec.PackRun)
		seed  []spec.BroughtMachine
		check func(t *testing.T, s *sim, result spec.PackResult)
	}{
		{
			name: "a bound role runs on the stand's machines",
			body: happyBody,
			seed: labMachines(),
			bind: func(in *spec.PackRun) {
				in.Stands = map[string]spec.BroughtStand{labStand: {ID: labStand, Machines: labMachines()}}
				in.Binding = spec.Binding{Stands: map[string]spec.StandBinding{"db": {Stand: labStand, Machines: []string{"pg-1"}}}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult) {
				t.Helper()

				require.Len(t, result.Steps, 1, "the test ran")
				byName := map[string]spec.MachineReport{}
				for _, machine := range result.Machines {
					byName[machine.Name] = machine
				}
				require.Contains(t, byName, "pg-1")
				require.Equal(t, "Intel Xeon Platinum 8272", byName["pg-1"].Facts.Model, "the brought machine's facts were read")
				// The package's only role is the brought one: the fingerprint is its
				// identity, as the agent reported it.
				require.Equal(t, "1xIntel Xeon Platinum 8272|GenuineIntel|0/0/0|0|8c32g|:standard-v3", result.Hardware)
			},
		},
		{
			// The run that deployed the stand left its node exporter there:
			// its port is taken, the next run attaches to it.
			name: "a brought machine's kept node exporter is attached",
			body: happyBody,
			seed: labMachines(),
			bind: func(in *spec.PackRun) {
				machines := labMachines()
				machines[0].Services = append(machines[0].Services,
					spec.BroughtService{Name: "old-exporter", Key: spec.NodeExporterKey, Image: spec.NodeExporterImage})
				in.Stands = map[string]spec.BroughtStand{labStand: {ID: labStand, Machines: machines}}
				in.Binding = spec.Binding{Stands: map[string]spec.StandBinding{"db": {Stand: labStand, Machines: []string{"pg-1"}}}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult) {
				t.Helper()

				require.Len(t, result.Steps, 1, "the test ran")
				require.Contains(t, s.attached, "old-exporter")
				for _, r := range s.w.Resources() {
					require.NotContains(t, string(r.Ref), "pg-1-"+spec.NodeExporterKey, "no second exporter on the kept one's port")
				}
			},
		},
		{
			name: "a reused service attaches to the kept container",
			body: happyBody,
			seed: labMachines(),
			bind: func(in *spec.PackRun) {
				in.Stands = map[string]spec.BroughtStand{labStand: {ID: labStand, Machines: labMachines()}}
				in.Binding = spec.Binding{Stands: map[string]spec.StandBinding{"db": {Stand: labStand, Machines: []string{"pg-1"}, Reuse: true}}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult) {
				t.Helper()

				require.Equal(t, []string{"old-pg"}, s.attached)
				for _, health := range s.world.Healths() {
					require.NotContains(t, health, "svc", "the kept service is not started again")
				}
			},
		},
		{
			name: "a mismatching kept service refuses the run",
			body: happyBody,
			seed: labMachines(),
			bind: func(in *spec.PackRun) {
				machines := labMachines()
				machines[0].Services[0].Image = "ghcr.io/stroppy-io/svc:2"
				in.Stands = map[string]spec.BroughtStand{labStand: {ID: labStand, Machines: machines}}
				in.Binding = spec.Binding{Stands: map[string]spec.StandBinding{"db": {Stand: labStand, Machines: []string{"pg-1"}, Reuse: true}}}
			},
		},
		{
			name: "an arbitrary command on a brought machine dirties the result",
			body: `    ctx.command(st.db.first(), ["uname", "-a"], step = s_run)`,
			seed: labMachines(),
			bind: func(in *spec.PackRun) {
				in.Stands = map[string]spec.BroughtStand{labStand: {ID: labStand, Machines: labMachines()}}
				in.Binding = spec.Binding{Stands: map[string]spec.StandBinding{"db": {Stand: labStand, Machines: []string{"pg-1"}}}}
			},
			check: func(t *testing.T, _ *sim, result spec.PackResult) {
				t.Helper()

				require.Equal(t, []spec.Dirty{{Machine: "pg-1", Step: "run", Command: "uname -a"}}, result.Dirty)
			},
		},
		{
			name: "a command on a created machine is no dirt",
			body: `    ctx.command(st.db.first(), ["uname", "-a"], step = s_run)`,
			check: func(t *testing.T, _ *sim, result spec.PackResult) {
				t.Helper()

				require.Empty(t, result.Dirty)
			},
		},
		{
			name: "a kept run hands its stand to the named stand",
			body: happyBody,
			bind: func(in *spec.PackRun) {
				in.Keep, in.KeepStand = spec.Duration(time.Hour), "tpcc-lab"
			},
			check: func(t *testing.T, s *sim, _ spec.PackResult) {
				t.Helper()

				require.NotEmpty(t, s.stoodResources("stand/tpcc-lab"))
			},
		},
		{
			name: "ssh machines join a stand",
			body: "",
			bind: func(in *spec.PackRun) {
				in.Test = ""
				in.Stand = &spec.StandOp{ID: labStand, Machines: []spec.SSHMachine{
					{Name: "px-1", Address: "10.0.0.5:22", User: "ubuntu", KeySecret: "px-key", TrustFirstHostKey: true},
					{Name: "px-2", Address: "10.0.0.6:22", User: "ubuntu", KeySecret: "px-key", TrustFirstHostKey: true, DataDir: "/srv/data"},
				}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult) {
				t.Helper()

				require.NotEmpty(t, s.stoodResources("stand/"+labStand))
				require.Empty(t, result.Machines, "enrolling creates no machine of the run")

				labels := map[string]map[string]string{}
				for _, r := range s.w.Resources() {
					if name, ok := strings.CutPrefix(string(r.Ref), "agent/"); ok {
						labels[name] = r.Labels
					}
				}

				require.NotContains(t, labels["px-1"], spec.DataDirLabel, "no data directory was given")
				require.Equal(t, "/srv/data", labels["px-2"][spec.DataDirLabel], "the owner's data directory rides on the agent record")
			},
		},
		{
			name: "a test's stand is deployed without a run",
			body: happyBody,
			bind: func(in *spec.PackRun) {
				in.Stand = &spec.StandOp{ID: labStand, Deploy: true}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult) {
				t.Helper()

				require.False(t, s.hasEvent(StepStarted), "no run")
				require.NotEmpty(t, s.stoodResources("stand/"+labStand))
				require.Empty(t, result.Steps)
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			closure := packOf(t, "0.1.0", c.body, defaultStep)
			digest, err := closure.Digest()
			require.NoError(t, err)

			s := newSim(t, closure, packruntest.Options{Facts: func(machine string) spec.MachineFacts {
				for _, m := range labMachines() {
					if m.Name == machine && m.Facts != nil {
						return *m.Facts
					}
				}

				return spec.MachineFacts{}
			}})
			if c.seed != nil {
				s.seedStand(c.seed)
			} else {
				s.w.Stand(labStand)
				s.w.Stand("tpcc-lab")
			}

			in := simInput(digest, "0.1.0")
			if c.bind != nil {
				c.bind(&in)
			}

			result, werr := s.execute(t, in, nil)
			if c.name == "a mismatching kept service refuses the run" {
				require.Error(t, werr)
				require.Equal(t, RefusalSpecMismatch, result.Refusal.Key)

				return
			}

			require.NoError(t, werr)
			c.check(t, s, result)
		})
	}
}

package spec

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A run names a test, or does something to a stand: enroll machines over
// ssh, or deploy on it. Nothing of the two is no run.
func TestPackRunStandOp(t *testing.T) {
	t.Parallel()

	enroll := validRun()
	enroll.Test = ""
	enroll.Stand = &StandOp{ID: "perf-lab", Machines: []SSHMachine{{Name: "px-1", Address: "10.0.0.5:22", User: "ubuntu", KeySecret: "px-key", TrustFirstHostKey: true}}}
	require.NoError(t, enroll.Validate(), "an enrollment reads no closure")

	enroll.Stand.Machines[0].DataDir = "/srv/stroppy"
	require.NoError(t, enroll.Validate(), "the owner gives the platform a data directory")

	deploy := validRun()
	deploy.Stand = &StandOp{ID: "perf-lab", Deploy: true}
	require.NoError(t, deploy.Validate())

	neither := validRun()
	neither.Test = ""
	require.ErrorIs(t, neither.Validate(), ErrTestAddress)

	for name, op := range map[string]StandOp{
		"no stand":            {Deploy: true},
		"nothing to do":       {ID: "perf-lab"},
		"no address":          {ID: "perf-lab", Machines: []SSHMachine{{Name: "px-1", User: "u", KeySecret: "k", TrustFirstHostKey: true}}},
		"no trust rule":       {ID: "perf-lab", Machines: []SSHMachine{{Name: "px-1", Address: "a:22", User: "u", KeySecret: "k"}}},
		"two trust rules":     {ID: "perf-lab", Machines: []SSHMachine{{Name: "px-1", Address: "a:22", User: "u", KeySecret: "k", HostKey: "ssh-ed25519 AAA", TrustFirstHostKey: true}}},
		"a system data dir":   {ID: "perf-lab", Machines: []SSHMachine{{Name: "px-1", Address: "a:22", User: "u", KeySecret: "k", TrustFirstHostKey: true, DataDir: "/var/lib/x"}}},
		"a relative data dir": {ID: "perf-lab", Machines: []SSHMachine{{Name: "px-1", Address: "a:22", User: "u", KeySecret: "k", TrustFirstHostKey: true, DataDir: "data"}}},
	} {
		require.ErrorIs(t, op.Validate(), ErrStand, name)
	}
}

// A kept run may name the stand its records go to; without a keep it may not.
func TestPackRunKeepStand(t *testing.T) {
	t.Parallel()

	run := validRun()
	run.KeepStand = "tpcc-lab"
	run.Keep = Duration(time.Hour)
	require.NoError(t, run.Validate())

	run.Keep = 0
	require.ErrorIs(t, run.Validate(), ErrStand)
}

// A stand's machine is found by name.
func TestBroughtStandMachine(t *testing.T) {
	t.Parallel()

	stand := BroughtStand{ID: "perf-lab", Machines: []BroughtMachine{{Name: "pg-1", IP: "10.0.0.11"}, {Name: "px-1", IP: "10.0.0.12"}}}
	machine, found := stand.Machine("px-1")
	require.True(t, found)
	require.Equal(t, "10.0.0.12", machine.IP)
	_, found = stand.Machine("nope")
	require.False(t, found)
}

// validRun is a run the interpreter accepts: a test with every input set.
func validRun() PackRun {
	return PackRun{
		RunID: "8f1c3f2a-0000-4000-8000-000000000001", Tenant: "acme", Test: "acme/x@v0/0.1.0/x",
		Closure: ClosureRef{SHA256: "sha256:" + strings.Repeat("0", 64)}, Registry: Registry{URL: "https://cloud.test", TokenSecret: "t"},
		Machines: MachineDefaults{Image: "ubuntu-2404-lts", DiskType: "network-ssd", Zone: "ru-central1-d"},
		Lineup:   DefaultLineup(),
		Limits:   PackLimits{RunTimeoutMS: 60_000, StepTimeoutFactor: 1.5, ProgressIntervalMS: 1_000, PauseTimeoutMS: 1_000, MaxSteps: 1, MaxRecords: 1, MaxMachines: 8},
	}
}

// A data directory is a clean absolute path of its own, outside the
// system directories: where a disk mounts, or what an owner gives.
func TestValidMountPoint(t *testing.T) {
	t.Parallel()

	cases := []struct {
		path string
		ok   bool
	}{
		{"/data", true},
		{"/srv/stroppy-data", true},
		{"/mnt/nvme0/stroppy", true},
		{"", false},
		{"/", false},
		{"data", false},
		{"/data/", false},
		{"/data/../etc", false},
		{"/data disk", false},
		{"/etc", false},
		{"/etc/stroppy", false},
		{"/var/lib/data", false},
		{"/home/u/data", false},
		{"/usr", false},
	}

	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			t.Parallel()

			err := ValidMountPoint(c.path)
			if c.ok {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrMountPoint)
			}
		})
	}
}

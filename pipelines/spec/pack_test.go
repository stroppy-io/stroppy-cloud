package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func digestOf(content []byte) string {
	sum := sha256.Sum256(content)

	return hex.EncodeToString(sum[:])
}

func closure() *Closure {
	return &Closure{Modules: map[string]ClosureModule{
		"acme/x@v0": {Version: "0.1.0", Files: map[string]ClosureFile{
			"pack.star": {SHA256: digestOf([]byte("pack(...)")), Size: 9, Content: []byte("pack(...)")},
		}},
		"stroppy/std@v0": {Version: "0.12.0", Files: map[string]ClosureFile{
			"pack.star": {SHA256: digestOf([]byte("std")), Size: 3, Content: []byte("std")},
			"std.star":  {SHA256: digestOf([]byte("x = 1")), Size: 5, Content: []byte("x = 1")},
		}},
	}}
}

// rewrite replaces one file of a closure: a struct in a map is assigned
// whole, never through its field.
func rewrite(c *Closure, addr, name string, change func(*ClosureFile)) {
	mod := c.Modules[addr]
	file := mod.Files[name]
	change(&file)
	mod.Files[name] = file
	c.Modules[addr] = mod
}

func TestClosureDigestIgnoresContent(t *testing.T) {
	t.Parallel()

	first := closure()
	second := closure()
	rewrite(second, "acme/x@v0", "pack.star", func(f *ClosureFile) { f.Content = []byte("tampered") })

	digest, err := first.Digest()
	require.NoError(t, err)
	other, err := second.Digest()
	require.NoError(t, err)
	require.Equal(t, digest, other)
	require.Len(t, digest, len("sha256:")+64)
	require.Equal(t, []string{"acme/x@v0", "stroppy/std@v0"}, first.Addresses())
}

func TestClosureVerify(t *testing.T) {
	t.Parallel()

	require.NoError(t, closure().Verify())

	tampered := closure()
	rewrite(tampered, "acme/x@v0", "pack.star", func(f *ClosureFile) { f.Content = []byte("other") })
	require.ErrorContains(t, tampered.Verify(), "acme/x@v0/pack.star: content does not match its hash")

	sized := closure()
	rewrite(sized, "stroppy/std@v0", "std.star", func(f *ClosureFile) { f.Size = 4 })
	require.ErrorContains(t, sized.Verify(), "size 4 does not match 5 bytes")
}

// The closure document travels to a run as one result of an activity: its
// size is the document with its content, and the limit is a fraction of the
// two mebibytes the engine takes, the envelope's room included.
func TestClosureSizeCountsContent(t *testing.T) {
	t.Parallel()

	size, err := closure().Size()
	require.NoError(t, err)
	require.Greater(t, size, len("pack(...)")+len("std")+len("x = 1"))
	require.Less(t, size, MaxClosureBytes)

	content := make([]byte, MaxClosureBytes)
	big := &Closure{Modules: map[string]ClosureModule{
		"acme/x@v0": {Version: "0.1.0", Files: map[string]ClosureFile{
			"data.bin": {SHA256: digestOf(content), Size: int64(len(content)), Content: content},
		}},
	}}
	size, err = big.Size()
	require.NoError(t, err)
	require.Greater(t, size, MaxClosureBytes)
	require.Less(t, MaxClosureBytes, 2<<20, "the engine refuses a payload past two mebibytes")
}

func TestStepLimit(t *testing.T) {
	t.Parallel()

	limits := PackLimits{RunTimeoutMS: 60_000, StepTimeoutFactor: 3, StepTimeoutSlackMS: 600_000, ProgressIntervalMS: 15_000, MaxSteps: 1000, MaxRecords: 100, MaxMachines: 100}

	cases := []struct {
		name     string
		expected time.Duration
		want     time.Duration
	}{
		{"no expectation: the run alone bounds the step", 0, 0},
		{"expected times the factor plus the slack", 2 * time.Minute, 16 * time.Minute},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, c.want, limits.StepLimit(c.expected))
		})
	}

	require.Equal(t, time.Minute, limits.RunTimeout())
	require.Equal(t, 15*time.Second, limits.ProgressInterval())
	require.NoError(t, limits.Validate())
}

func TestLimitsValidate(t *testing.T) {
	t.Parallel()

	base := PackLimits{RunTimeoutMS: 1, StepTimeoutFactor: 1, ProgressIntervalMS: 1, MaxSteps: 1, MaxRecords: 1, MaxMachines: 1}

	cases := map[string]func(PackLimits) PackLimits{
		"no run timeout":       func(l PackLimits) PackLimits { l.RunTimeoutMS = 0; return l },
		"factor under one":     func(l PackLimits) PackLimits { l.StepTimeoutFactor = 0.5; return l },
		"negative slack":       func(l PackLimits) PackLimits { l.StepTimeoutSlackMS = -1; return l },
		"no progress interval": func(l PackLimits) PackLimits { l.ProgressIntervalMS = 0; return l },
		"no steps":             func(l PackLimits) PackLimits { l.MaxSteps = 0; return l },
		"no records":           func(l PackLimits) PackLimits { l.MaxRecords = 0; return l },
		"no machines":          func(l PackLimits) PackLimits { l.MaxMachines = 0; return l },
	}

	for name, break_ := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Error(t, break_(base).Validate())
		})
	}
}

func TestPackRunValidate(t *testing.T) {
	t.Parallel()

	good := PackRun{
		RunID: "8f1c3f2a-0000-4000-8000-000000000001", Tenant: "acme", Test: "stroppy/postgres-tpcc@v0/0.4.0/tpcc",
		Closure:  ClosureRef{SHA256: "sha256:" + digestOf([]byte("closure"))},
		Registry: Registry{URL: "https://cloud.stroppy.io", TokenSecret: "pack-run-8f1c3f2a"},
		Machines: MachineDefaults{Image: "ubuntu-2404-lts", DiskType: "network-ssd", Zone: "ru-central1-d"}, Lineup: DefaultLineup(),
		Limits: PackLimits{RunTimeoutMS: 1, StepTimeoutFactor: 1, ProgressIntervalMS: 1, MaxSteps: 1, MaxRecords: 1, MaxMachines: 1},
	}
	require.NoError(t, good.Validate())

	address, err := good.Address()
	require.NoError(t, err)
	require.Equal(t, TestAddress{Module: "stroppy/postgres-tpcc@v0", Version: "0.4.0", Key: "tpcc"}, address)

	cases := map[string]func(PackRun) PackRun{
		"no run id":           func(r PackRun) PackRun { r.RunID = ""; return r },
		"no tenant":           func(r PackRun) PackRun { r.Tenant = ""; return r },
		"digest without sha":  func(r PackRun) PackRun { r.Closure.SHA256 = "abc"; return r },
		"no registry url":     func(r PackRun) PackRun { r.Registry.URL = ""; return r },
		"no token secret":     func(r PackRun) PackRun { r.Registry.TokenSecret = ""; return r },
		"test without key":    func(r PackRun) PackRun { r.Test = "stroppy/std@v0/0.12.0"; return r },
		"test without major":  func(r PackRun) PackRun { r.Test = "stroppy/std/0.12.0/s"; return r },
		"limits missing":      func(r PackRun) PackRun { r.Limits = PackLimits{}; return r },
		"no machine defaults": func(r PackRun) PackRun { r.Machines = MachineDefaults{}; return r },
	}

	for name, break_ := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := break_(good)
			require.Error(t, run.Validate())
		})
	}
}

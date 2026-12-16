package packrun

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// The machines are measured beside the pulls: the stock answer is one
// reference vCPU per thread, so the stand's machine (8 vCPU) is worth 800 —
// the class m — and its identity from the agent's facts is the fingerprint.
func TestSimulatedPackRunCalibration(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		body  string
		opts  func() packruntest.Options
		input func(in *spec.PackRun)
		check func(t *testing.T, s *sim, result spec.PackResult)
	}{
		{
			name: "a machine is measured, placed on the ladder and fingerprinted",
			opts: func() packruntest.Options {
				return packruntest.Options{
					Calib: func(string) (activities.Calib, bool) {
						return activities.Calib{CPUST: referenceVCPU, CPUMT: referenceVCPU * 8, MemGBps: 20, DiskIOPS: 10000, DiskMBps: 500}, true
					},
					// The identity the run's agent answers for its machine, and
					// for that machine only.
					Facts: func(machine string) spec.MachineFacts {
						if machine != "db-1" {
							return spec.MachineFacts{}
						}

						return spec.MachineFacts{
							Model: "AMD EPYC 7371", Vendor: "AuthenticAMD", Sockets: 1, CoresPerSocket: 8, ThreadsPerCore: 1, NUMANodes: 1,
							VCPU: 8, RAMGB: 32, Kernel: "6.8.0", SystemVendor: "Yandex Cloud", Virtualized: true,
						}
					},
				}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult) {
				t.Helper()

				require.Len(t, result.Machines, 1)
				machine := result.Machines[0]
				require.Equal(t, "db-1", machine.Name)
				require.Equal(t, "m", machine.Size)
				require.Equal(t, 8, machine.VCPU)
				require.InDelta(t, 32, machine.RAMGB, 0)
				require.Equal(t, "standard-v3", machine.Platform)
				require.NotNil(t, machine.Calib)
				require.Equal(t, "1", machine.Calib.Version)
				require.False(t, machine.Calib.Cached)
				require.InDelta(t, referenceVCPU*8, machine.Calib.CPUMT, 1e-9)
				require.Equal(t, 800, machine.Calib.Index)
				require.Equal(t, "m", machine.Calib.EffectiveClass)
				require.Equal(t, "m", result.Class)
				// The identity is the agent's record, read through the run's
				// worker, and the fingerprint is built of it.
				require.Equal(t, &spec.MachineFacts{
					Model: "AMD EPYC 7371", Vendor: "AuthenticAMD", Sockets: 1, CoresPerSocket: 8, ThreadsPerCore: 1, NUMANodes: 1,
					VCPU: 8, RAMGB: 32, Kernel: "6.8.0", SystemVendor: "Yandex Cloud", Virtualized: true,
				}, machine.Facts)
				require.Equal(t, "1xAMD EPYC 7371|AuthenticAMD|1/8/1|1|8c32g|:standard-v3", result.Hardware)
				require.Equal(t, []spec.HardwareGroup{{Count: 1, Model: "AMD EPYC 7371", VCPU: 8, RAMGB: 32, Platform: "standard-v3"}}, result.HardwareGroups)
				require.True(t, s.hasEvent(MachineMeasured))
				require.True(t, s.hasEvent(PlatformCalibrate))
			},
		},
		{
			name: "a machine the stand already measured is not measured again",
			opts: stockCalib(1),
			input: func(in *spec.PackRun) {
				in.Calibs = map[string]spec.Calib{"db-1": {Version: "1", CPUST: referenceVCPU, CPUMT: referenceVCPU * 32, Index: 3200, EffectiveClass: "xl"}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult) {
				t.Helper()

				machine := result.Machines[0]
				require.True(t, machine.Calib.Cached)
				require.Equal(t, 3200, machine.Calib.Index)
				require.Equal(t, "xl", result.Class)
				require.False(t, s.hasEvent(MachineMeasured), "the cache's measurement is not measured")
			},
		},
		{
			name: "a machine that cannot be measured runs on, unmeasured",
			opts: func() packruntest.Options {
				return packruntest.Options{Calib: func(string) (activities.Calib, bool) {
					return activities.Calib{}, false
				}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult) {
				t.Helper()

				require.Nil(t, result.Machines[0].Calib)
				require.Empty(t, result.Class)
				require.Len(t, result.Steps, 1, "the test ran")
				require.False(t, s.hasEvent(MachineMeasured))
			},
		},
		{
			// Ten percent of the jiffies between the readings are steal:
			// past the five percent threshold, the run is a noisy neighbor.
			// The steal is sampled in stretches of one activity each: the
			// test's twelve seconds ask for two, where a reading a time
			// would have asked for three.
			name: "a noisy machine marks the run noisy",
			body: slowBody,
			opts: func() packruntest.Options {
				calls := map[string]int{}
				return packruntest.Options{Stat: func(machine string) activities.CPUStat {
					calls[machine]++
					return activities.CPUStat{Idle: uint64(90 * calls[machine]), Steal: uint64(10 * calls[machine])}
				}}
			},
			check: func(t *testing.T, s *sim, result spec.PackResult) {
				t.Helper()

				require.True(t, result.Noise.Noisy)
				require.InDelta(t, 10, result.Noise.StealP95, 0.2)
				require.InDelta(t, 10, result.Machines[0].StealP95, 0.2)

				stretches := 0
				for _, call := range s.w.Calls() {
					if call.Name == activities.NameNoiseSample {
						stretches++
					}
				}
				require.Equal(t, 2, stretches, "the run's history learns a stretch, not a reading")
			},
		},
		{
			name: "a quiet machine is no noise",
			check: func(t *testing.T, _ *sim, result spec.PackResult) {
				t.Helper()

				require.False(t, result.Noise.Noisy)
				require.Zero(t, result.Noise.StealP95)
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var opts packruntest.Options
			if c.opts != nil {
				opts = c.opts()
			}

			body := happyBody
			if c.body != "" {
				body = c.body
			}

			closure := packOf(t, "0.1.0", body, defaultStep)
			digest, err := closure.Digest()
			require.NoError(t, err)

			s := newSim(t, closure, opts)
			in := simInput(digest, "0.1.0")
			if c.input != nil {
				c.input(&in)
			}

			result, werr := s.execute(t, in, nil)
			require.NoError(t, werr)
			c.check(t, s, result)
		})
	}
}

// stockCalib is the world's answer: the given all-threads score, the rest
// as a healthy machine of the reference platform.
func stockCalib(cpuMT float64) func() packruntest.Options {
	return func() packruntest.Options {
		return packruntest.Options{Calib: func(string) (activities.Calib, bool) {
			return activities.Calib{CPUST: referenceVCPU, CPUMT: cpuMT, MemGBps: 20, DiskIOPS: 10000, DiskMBps: 500}, true
		}}
	}
}

// slowBody keeps the step open long enough for the noise poller to read
// the machine twice.
const slowBody = `    ctx.sleep(d = seconds(12), step = s_run)`

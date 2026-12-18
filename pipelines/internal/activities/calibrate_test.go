package activities

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// The tools' lines are the calibration; a missing one is no calibration.
func TestParseCalib(t *testing.T) {
	t.Parallel()

	calib, err := ParseCalib(`{"metric":"cpu_st","value":1500}
{"metric":"cpu_mt","value":12000}
{"metric":"mem_gbps","value":9.5}
{"metric":"disk_iops","value":5000}
{"metric":"disk_mbps","value":300}`)
	require.NoError(t, err)
	require.InDelta(t, 1500, calib.CPUST, 1e-9)
	require.InDelta(t, 12000, calib.CPUMT, 1e-9)
	require.InDelta(t, 9.5, calib.MemGBps, 1e-9)
	require.InDelta(t, 5000, calib.DiskIOPS, 1e-9)
	require.InDelta(t, 300, calib.DiskMBps, 1e-9)

	_, err = ParseCalib(`{"metric":"cpu_st","value":1500}`)
	require.ErrorIs(t, err, ErrCalib)

	_, err = ParseCalib("sysbench: error\n")
	require.ErrorIs(t, err, ErrCalib)
}

// iperf3's answer is read as Gbit per second; nothing measured is refused.
func TestParseGbps(t *testing.T) {
	t.Parallel()

	gbps, err := ParseGbps(`{"end":{"sum_received":{"bits_per_second":9.5e9}}}`)
	require.NoError(t, err)
	require.InDelta(t, 9.5, gbps, 1e-9)

	_, err = ParseGbps(`{"end":{"sum_received":{"bits_per_second":0}}}`)
	require.ErrorIs(t, err, ErrCalib)

	_, err = ParseGbps("not json")
	require.ErrorIs(t, err, ErrCalib)
}

// The jobs carry what the tools need: the path, the durations, no network
// for the tools and the host's network for the probes.
func TestCalibJob(t *testing.T) {
	t.Parallel()

	job := CalibJob("registry.stroppy.io/stroppy-io/calib:1", "", Seconds{CPU: 5, Memory: 5, DiskRand: 10, DiskSeq: 5})
	require.Equal(t, "stroppy-calib", job.Name)
	require.Equal(t, "registry.stroppy.io/stroppy-io/calib:1", job.Config.Image)
	require.ElementsMatch(t, []string{
		"CALIB_PATH=/var/tmp/stroppy-calib", "CALIB_CPU=5", "CALIB_MEMORY=5", "CALIB_DISK_RAND=10", "CALIB_DISK_SEQ=5",
	}, job.Config.Env)
	require.Equal(t, "none", string(job.Host.NetworkMode))
	require.Equal(t, []string{"/var/tmp/stroppy-calib:/var/tmp/stroppy-calib"}, job.Host.Binds)

	iperf := IperfJob("calib:1", "10.0.0.5", 5201, 5)
	require.Equal(t, []string{"iperf3", "-c", "10.0.0.5", "-p", "5201", "-t", "5", "-J"}, []string(iperf.Config.Cmd))
	require.Equal(t, "host", string(iperf.Host.NetworkMode))

	server := IperfServerJob("calib:1", 20)
	require.Equal(t, []string{"timeout", "20", "iperf3", "-s"}, []string(server.Config.Cmd))
	require.Equal(t, "host", string(server.Host.NetworkMode))
}

// The steal is the hypervisor's share of the jiffies between two readings.
func TestStealPct(t *testing.T) {
	t.Parallel()

	before := CPUStat{User: 100, Idle: 940}
	after := CPUStat{User: 100, Idle: 1880, Steal: 60}
	pct, err := StealPct(before, after)
	require.NoError(t, err)
	require.InDelta(t, 6.0, pct, 1e-9)

	_, err = StealPct(before, before)
	require.ErrorIs(t, err, ErrStat)
}

// /proc/stat is read from the machine's root; a file without the cpu line
// is not one.
func TestReadStat(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GRAPHENE_MACHINE_ROOT", root)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "proc"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "proc", "stat"), []byte("cpu  10 0 5 800 2 0 1 20 0 0\ncpu0 1 0 0 80 0 0 0 2 0 0\n"), 0o644))

	stat, err := ReadStat(t.Context())
	require.NoError(t, err)
	require.Equal(t, uint64(20), stat.Steal)
	require.Equal(t, uint64(838), stat.Total())

	require.NoError(t, os.WriteFile(filepath.Join(root, "proc", "stat"), []byte("intr 1\n"), 0o644))
	_, err = ReadStat(t.Context())
	require.ErrorIs(t, err, ErrStat)
}

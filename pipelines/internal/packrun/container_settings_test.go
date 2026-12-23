package packrun

import (
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/go-units"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// createdMachine is a machine of a role with one data disk, created by the
// platform.
func createdMachine() *bind.Machine {
	return &bind.Machine{
		Name: "db-1", Role: &abi.Role{Key: "db", Disks: []*abi.DiskDecl{{Key: "data", Mount: "/data"}}},
	}
}

// A declared service's settings land on the host configuration as the
// platform resolves them: the host side of a mount is a directory under the
// mount point of the role's disk, one rlimit soft and hard, /dev/shm in
// bytes, only the security option that strengthens, the restart policy a service
// asked for, and rotated logs.
func TestApplyContainerSettings(t *testing.T) {
	t.Parallel()

	host := &container.HostConfig{NetworkMode: "host"}
	err := applyContainerSettings(host, &abi.Service{
		Key: "postgres", Restart: "always", ShmSizeMB: 512,
		Mounts:      map[string]string{"/var/lib/postgresql/data": "data/pg", "/etc/postgresql": "data/conf"},
		Ulimits:     map[string]int64{"nofile": 1048576, "nproc": 4096},
		SecurityOpt: []string{"no-new-privileges"},
	}, createdMachine())
	require.NoError(t, err)

	require.Equal(t, []string{"/data/stroppy/conf:/etc/postgresql", "/data/stroppy/pg:/var/lib/postgresql/data"}, host.Binds)
	require.Equal(t, container.RestartPolicyAlways, host.RestartPolicy.Name)
	require.Equal(t, []*units.Ulimit{
		{Name: "nofile", Soft: 1048576, Hard: 1048576}, {Name: "nproc", Soft: 4096, Hard: 4096},
	}, host.Ulimits)
	require.Equal(t, int64(512)<<bitsPerMB, host.ShmSize)
	require.Equal(t, []string{"no-new-privileges"}, host.SecurityOpt)
	require.Equal(t, containerLogs(), host.LogConfig)
}

// A service that names no policy comes back after a crash or a Docker
// restart, but not after the platform stops it; its logs rotate, so a
// multi-day run cannot fill the machine's disk with them.
func TestApplyContainerSettingsDefaults(t *testing.T) {
	t.Parallel()

	host := &container.HostConfig{NetworkMode: "host"}
	require.NoError(t, applyContainerSettings(host, &abi.Service{Key: "postgres"}, createdMachine()))

	require.Equal(t, container.RestartPolicyUnlessStopped, host.RestartPolicy.Name)
	require.Equal(t, container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "100m", "max-file": "5"}}, host.LogConfig)
}

// A job never restarts, and its mount resolves like a service's.
func TestApplyContainerSettingsJob(t *testing.T) {
	t.Parallel()

	host := &container.HostConfig{NetworkMode: "host"}
	require.NoError(t, applyContainerSettings(host, &abi.Job{Key: "seed", Mounts: map[string]string{"/d": "data/d"}}, createdMachine()))

	require.Equal(t, []string{"/data/stroppy/d:/d"}, host.Binds)
	require.Empty(t, host.RestartPolicy.Name)
	require.Equal(t, containerLogs(), host.LogConfig)
	require.Empty(t, host.Ulimits)
	require.Empty(t, host.SecurityOpt)
	require.Zero(t, host.ShmSize)
}

// The last line before the container: what the declaration refused is
// refused again here — a mount the role lacks, a mount on a brought
// machine, a weakening security option, a shared memory over the cap.
func TestApplyContainerSettingsRefused(t *testing.T) {
	t.Parallel()

	brought := createdMachine()
	brought.Brought = &spec.BroughtMachine{Name: "pg-1"}

	cases := []struct {
		name     string
		declared any
		machine  *bind.Machine
		want     error
	}{
		{"a mount the role lacks", &abi.Service{Mounts: map[string]string{"/d": "other/d"}}, createdMachine(), ErrMount},
		{"a mount on a brought machine", &abi.Service{Mounts: map[string]string{"/d": "data/d"}}, brought, ErrMount},
		{"no role bound", &abi.Service{Mounts: map[string]string{"/d": "data/d"}}, &bind.Machine{}, ErrMount},
		{"weakening on a brought machine", &abi.Service{SecurityOpt: []string{"seccomp=unconfined"}}, brought, bind.ErrDedicatedContainer},
		{"a shared memory over the cap", &abi.Service{ShmSizeMB: abi.MaxShmMB + 1}, createdMachine(), ErrShmSize},
		{"unlimited memory on a brought machine", &abi.Service{Ulimits: map[string]int64{"memlock": -1}}, brought, bind.ErrDedicatedContainer},
		{"an unlimited ulimit", &abi.Service{Ulimits: map[string]int64{"nofile": -1}}, createdMachine(), ErrUlimit},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			host := &container.HostConfig{NetworkMode: "host"}
			err := applyContainerSettings(host, c.declared, c.machine)
			require.ErrorIs(t, err, c.want)
			require.Empty(t, host.Binds, "nothing is bound of a refused container")
		})
	}
}

// The plan of a machine's mounts: the platform's root under the disk's
// mount point, created and proven the mount point of the data disk; then
// each leaf created and proven a real directory at the very path written.
func TestMountPlan(t *testing.T) {
	t.Parallel()

	plan, err := mountPlan(map[string]string{"/a": "data/conf", "/b": "data/pg"}, createdMachine())
	require.NoError(t, err)
	require.Equal(t, []mountCheck{
		{argv: []string{"mkdir", "-p", "-m", "0755", "/data/stroppy"}},
		{argv: []string{"findmnt", "-n", "-o", "TARGET", "-T", "/data/stroppy"}, want: "/data"},
		{argv: []string{"mkdir", "-p", "-m", "0755", "/data/stroppy/conf"}},
		{argv: []string{"test", "-d", "/data/stroppy/conf"}},
		{argv: []string{"test", "!", "-L", "/data/stroppy/conf"}},
		{argv: []string{"readlink", "-f", "/data/stroppy/conf"}, want: "/data/stroppy/conf"},
		{argv: []string{"mkdir", "-p", "-m", "0755", "/data/stroppy/pg"}},
		{argv: []string{"test", "-d", "/data/stroppy/pg"}},
		{argv: []string{"test", "!", "-L", "/data/stroppy/pg"}},
		{argv: []string{"readlink", "-f", "/data/stroppy/pg"}, want: "/data/stroppy/pg"},
	}, plan)
}

// On a brought machine the owner's data directory takes the disk's place:
// it is proven a real directory at the very path given, and each disk of
// the role gets its own directory under the platform's root there.
func TestMountPlanBrought(t *testing.T) {
	t.Parallel()

	brought := createdMachine()
	brought.Brought = &spec.BroughtMachine{Name: "pg-1", DataDir: "/srv/data"}

	plan, err := mountPlan(map[string]string{"/b": "data/pg"}, brought)
	require.NoError(t, err)
	require.Equal(t, []mountCheck{
		{argv: []string{"test", "-d", "/srv/data"}},
		{argv: []string{"readlink", "-f", "/srv/data"}, want: "/srv/data"},
		{argv: []string{"mkdir", "-p", "-m", "0755", "/srv/data/stroppy/data/pg"}},
		{argv: []string{"test", "-d", "/srv/data/stroppy/data/pg"}},
		{argv: []string{"test", "!", "-L", "/srv/data/stroppy/data/pg"}},
		{argv: []string{"readlink", "-f", "/srv/data/stroppy/data/pg"}, want: "/srv/data/stroppy/data/pg"},
	}, plan)

	source, err := mountSource("data/pg", brought)
	require.NoError(t, err)
	require.Equal(t, "/srv/data/stroppy/data/pg", source)
}

// A plan is refused, never planned, for a disk the role lacks or a brought
// machine without a data directory from its owner.
func TestMountPlanRefused(t *testing.T) {
	t.Parallel()

	_, err := mountPlan(map[string]string{"/d": "other/d"}, createdMachine())
	require.ErrorIs(t, err, ErrMount)

	brought := createdMachine()
	brought.Brought = &spec.BroughtMachine{Name: "pg-1"}

	_, err = mountPlan(map[string]string{"/d": "data/d"}, brought)
	require.ErrorIs(t, err, ErrMount)

	_, err = mountPlan(map[string]string{"/d": "data/d"}, &bind.Machine{})
	require.ErrorIs(t, err, ErrMount)
}

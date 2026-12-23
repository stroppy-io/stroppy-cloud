package decl

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// settingsSrc declares a service with every container setting a package may
// ask for, and a job with the ones a job may have. A mount names a disk of
// the role and a path under it; the platform names the host side.
const settingsSrc = `
r = role("db", disks = [disk("data", need = 10, mount = "/data")])
svc = service("postgres", on = r.first(), image = "postgres:17",
              mounts = {"/var/lib/postgresql/data": "data/pg", "/etc/postgresql": "data/conf"},
              restart = "always", ulimits = {"nofile": 1048576, "nproc": 4096},
              shm_size_mb = 512, security_opt = ["no-new-privileges"])
seed = job("seed", on = r.rest(), image = "postgres:17", cmd = ["true"],
           mounts = {"/d": "data/d"}, ulimits = {"nofile": 1024}, shm_size_mb = 64)
`

// execErr evaluates a package file that must fail, and answers its error.
func execErr(t *testing.T, src string) error {
	t.Helper()

	thread := &starlark.Thread{Name: "test"}
	_, err := starlark.ExecFileOptions(testDialect(), thread, "x.star", src, predeclared(t))
	require.Error(t, err)

	return err
}

// A service's and a job's container settings are read as they were declared.
func TestContainerSettingsDeclared(t *testing.T) {
	t.Parallel()

	g := exec(t, settingsSrc)

	svc, ok := builtins.AsPayload[*abi.Service](g["svc"])
	require.True(t, ok)
	require.Equal(t, map[string]string{"/var/lib/postgresql/data": "data/pg", "/etc/postgresql": "data/conf"}, svc.Mounts)
	require.Equal(t, restartAlways, svc.Restart)
	require.Equal(t, map[string]int64{"nofile": 1048576, "nproc": 4096}, svc.Ulimits)
	require.Equal(t, int64(512), svc.ShmSizeMB)
	require.Equal(t, []string{noNewPrivileges}, svc.SecurityOpt)

	seed, ok := builtins.AsPayload[*abi.Job](g["seed"])
	require.True(t, ok)
	require.Equal(t, map[string]string{"/d": "data/d"}, seed.Mounts)
	require.Equal(t, map[string]int64{"nofile": 1024}, seed.Ulimits)
	require.Equal(t, int64(64), seed.ShmSizeMB)
	require.Empty(t, seed.SecurityOpt)
}

// A setting a package may not have is refused where it is declared: no
// host path of its own, no traversal, no bind options, nothing that weakens
// the container, no disk over the machine's system.
func TestContainerSettingsRefused(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want error
	}{
		{"a host path of its own", `
r = role("db", disks = [disk("data", need = 10, mount = "/data")])
svc = service("db", on = r.first(), image = "x", mounts = {"/d": "/data/pg"})
`, errMountDisk},
		{"a traversal", `
r = role("db", disks = [disk("data", need = 10, mount = "/data")])
svc = service("db", on = r.first(), image = "x", mounts = {"/d": "data/../etc"})
`, errMountPath},
		{"an unclean path", `
r = role("db", disks = [disk("data", need = 10, mount = "/data")])
svc = service("db", on = r.first(), image = "x", mounts = {"/d": "data//pg"})
`, errMountPath},
		{"a bind option in the path", `
r = role("db", disks = [disk("data", need = 10, mount = "/data")])
svc = service("db", on = r.first(), image = "x", mounts = {"/d": "data/pg:ro"})
`, errMountPath},
		{"a relative container path", `
r = role("db", disks = [disk("data", need = 10, mount = "/data")])
svc = service("db", on = r.first(), image = "x", mounts = {"relative": "data"})
`, errMountTarget},
		{"the root as the container path", `
r = role("db", disks = [disk("data", need = 10, mount = "/data")])
svc = service("db", on = r.first(), image = "x", mounts = {"/": "data"})
`, errMountTarget},
		{"an unmanaged security option", `
r = role("db")
svc = service("db", on = r.first(), image = "x", security_opt = ["label=disable"])
`, errSecurityOpt},
		{"a shared memory over the cap", `
r = role("db")
svc = service("db", on = r.first(), image = "x", shm_size_mb = 262145)
`, errShmSize},
		{"a negative shared memory", `
r = role("db")
svc = service("db", on = r.first(), image = "x", shm_size_mb = -1)
`, errShmSize},
		{"an ulimit without a name", `
r = role("db")
svc = service("db", on = r.first(), image = "x", ulimits = {"": 1})
`, errUlimitName},
		{"an ulimit not on the list", `
r = role("db")
svc = service("db", on = r.first(), image = "x", ulimits = {"core": -1})
`, errUlimitName},
		{"an unlimited ulimit", `
r = role("db")
svc = service("db", on = r.first(), image = "x", ulimits = {"nofile": -1})
`, errUlimitValue},
		{"an ulimit over the cap", `
r = role("db")
svc = service("db", on = r.first(), image = "x", ulimits = {"nofile": 2000000})
`, errUlimitValue},
		{"a space in the path under the disk", `
r = role("db", disks = [disk("data", need = 10, mount = "/data")])
svc = service("db", on = r.first(), image = "x", mounts = {"/d": "data/my dir"})
`, errMountPath},
		{"a disk mount point with a space", `
r = role("db", disks = [disk("data", need = 10, mount = "/data disk")])
svc = service("db", on = r.first(), image = "x")
`, spec.ErrMountPoint},
		{"an unknown restart policy", `
r = role("db")
svc = service("db", on = r.first(), image = "x", restart = "never")
`, errRestartPolicy},
		{"a disk over the system", `
r = role("db", disks = [disk("data", need = 10, mount = "/etc/stroppy")])
svc = service("db", on = r.first(), image = "x")
`, spec.ErrMountPoint},
		{"the root as a disk's mount", `
r = role("db", disks = [disk("data", need = 10, mount = "/")])
svc = service("db", on = r.first(), image = "x")
`, spec.ErrMountPoint},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, execErr(t, c.src), c.want)
		})
	}
}

// servicesOf reads the services of a stand's plain form.
func servicesOf(t *testing.T, plain map[string]any) []map[string]any {
	t.Helper()

	switch services := plain["services"].(type) {
	case []any:
		out := make([]map[string]any, 0, len(services))
		for _, service := range services {
			switch entry := service.(type) {
			case map[string]any:
				out = append(out, entry)
			default:
				t.Fatalf("a service of the plain form is %T, not a mapping", service)
			}
		}

		return out
	default:
		t.Fatalf("the plain form's services are %T, not a list", plain["services"])

		return nil
	}
}

// A stand's plain form carries the settings a container declared, and
// nothing for one that declared none: a stand without them keeps its
// golden as it was.
func TestStandPlainContainerSettings(t *testing.T) {
	t.Parallel()

	g := exec(t, settingsSrc+`plain = service("plain", on = r.all(), image = "x")`+"\n")

	svc, ok := builtins.AsPayload[*abi.Service](g["svc"])
	require.True(t, ok)
	plain, ok := builtins.AsPayload[*abi.Service](g["plain"])
	require.True(t, ok)

	services := servicesOf(t, StandPlain(&abi.Stand{Services: []*abi.Service{svc, plain}}, nil))
	require.Len(t, services, 2)

	require.Equal(t, svc.Mounts, services[0]["mounts"])
	require.Equal(t, restartAlways, services[0]["restart"])
	require.Equal(t, svc.Ulimits, services[0]["ulimits"])
	require.Equal(t, int64(512), services[0]["shm_size_mb"])
	require.Equal(t, []string{noNewPrivileges}, services[0]["security_opt"])

	for _, key := range []string{"mounts", "restart", "ulimits", "shm_size_mb", "security_opt"} {
		_, has := services[1][key]
		require.False(t, has, "a service without settings carries no %s", key)
	}
}

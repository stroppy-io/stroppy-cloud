package packrun

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/machine"
	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const workspaceTestImage = "busybox:latest"

func TestSimulatedPackRuntimeWorkspaceSync(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())

	testRuntimeWorkspace(t, `r = ctx.container(m, image, args = argv, files = files, out = "/out")`)
}

func TestSimulatedPackRuntimeWorkspaceAsync(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())

	testRuntimeWorkspace(t, `r = ctx.wait.done(ctx.start(m, image, args = argv, files = files, out = "/out"))`)
}

func testRuntimeWorkspace(t *testing.T, call string) {
	t.Helper()

	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), simDeadlock)
	defer cancel()

	if _, err := cli.ImageInspect(ctx, workspaceTestImage); err != nil {
		t.Skipf("requires local Docker with %s already cached: %v", workspaceTestImage, err)
	}

	body := fmt.Sprintf(`
    ctx.sleep(seconds(0), step = s_run)
    m = st.db.first()
    image = %q
    argv = ["sh", "/job.sh"]
    files = {"/job.sh": "set -eu\nif (echo ignored >> /job.sh) 2>/dev/null; then exit 1; fi\nprintf '%%s\\n' 'quoted: \"value\"' > /out/report.txt\n"}
    %s
    if not r.ok:
        fail("container exited with " + str(r.exit_code))
    first = r.out
    f = ctx.file.read(m, first + "/report.txt")
    if not f.ok or f.text != 'quoted: "value"\n':
        fail("report bytes do not match")
    %s
    if r.out == first or not ctx.file.read(m, r.out + "/report.txt").ok:
        fail("output must belong to this invocation")
    absent = ctx.file.read(m, r.out + "/missing.json")
    if absent.ok or absent.text != "" or absent.error == "":
        fail("absent report is not a failed file result")
    ctx.save(report, f.text)
`, workspaceTestImage, call, call)
	closure := packOf(t, "0.1.0", body, defaultStep)
	s, in := workspaceSim(t, closure)
	pipelinetest.Handle1(s.w, "docker.job", func(_ workflow.Context, job dockerlib.JobSpec) (dockerlib.JobReport, error) {
		if job.Config.Image != workspaceTestImage {
			return dockerlib.JobReport{}, nil
		}
		return runWorkspaceTestContainer(t.Context(), cli, job)
	})

	result, err := s.execute(t, in, nil)
	require.NoError(t, err)
	require.Len(t, result.Files, 1)
}

func TestSimulatedPackDeployCallbacks(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())

	stand := `
def stand(i, env):
    db = role("db", count = 1, size = "m", disks = [disk("data", gb = 10, mount = "/data")])
    svc = service("svc", on = db.first(), image = "ghcr.io/stroppy-io/svc:1",
                  entrypoint = ["/bin/sh", "-c"],
                  cmd = lambda m: [m.role, m.disk("data").mount],
                  env = lambda m: {"ROLE": m.role, "DISK": m.disk("data").mount},
                  files = lambda m: {"/config": m.role + "\n" + m.disk("data").mount + "\n"},
                  ready = lambda m: [m.role, m.disk("data").mount], ready_interval = seconds(20), ready_attempts = 100)
    init = job("init", on = db.first(), image = "ghcr.io/stroppy-io/svc:1",
               entrypoint = ["/bin/sh", "-c"], cmd = ["true"], after = [svc])
    return [db, svc, init, link(db, svc)]
`
	closure := mountClosure("0.1.0", mountModule(stand))
	s, in := workspaceSim(t, closure)

	var declared struct {
		Config container.Config `json:"config"`
	}
	var decodeErr error
	s.w.OnDeclare(func(resource pipelinetest.Resource) {
		if strings.HasSuffix(string(resource.Ref), "-db-1-svc") {
			decodeErr = json.Unmarshal(resource.Spec, &declared)
		}
	})

	var init container.Config
	pipelinetest.Handle1(s.w, "docker.job", func(_ workflow.Context, job dockerlib.JobSpec) (dockerlib.JobReport, error) {
		if strings.HasSuffix(job.Name, "-db-1-init") {
			init = *job.Config
		}

		return dockerlib.JobReport{}, nil
	})

	var readiness activities.WaitHealthyRequest

	pipelinetest.Handle1(s.w, activities.NameWaitHealthy, func(_ workflow.Context, req activities.WaitHealthyRequest) (activities.WaitHealthyResult, error) {
		readiness = req

		return activities.WaitHealthyResult{Attempts: 1}, nil
	})

	_, err := s.execute(t, in, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"db", "/data"}, readiness.Cmd)
	require.Equal(t, 20*time.Second, readiness.Interval)
	require.Equal(t, 100, readiness.Retries)
	require.NoError(t, decodeErr)
	require.Equal(t, []string{"/bin/sh", "-c"}, []string(declared.Config.Entrypoint))
	require.Equal(t, []string{"db", "/data"}, []string(declared.Config.Cmd))
	require.Contains(t, declared.Config.Env, "ROLE=db")
	require.Contains(t, declared.Config.Env, "DISK=/data")
	require.Equal(t, []string{"/bin/sh", "-c"}, []string(init.Entrypoint))
	require.Equal(t, []string{"true"}, []string(init.Cmd))

	files, err := filepath.Glob(filepath.Join(machine.Workspace(), "containers", "*", "files", "config"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.FileExists(t, files[0])
	data, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.Equal(t, "db\n/data\n", string(data))
}

func workspaceSim(t *testing.T, closure *spec.Closure) (*sim, spec.PackRun) {
	t.Helper()

	digest, err := closure.Digest()
	require.NoError(t, err)
	s := newSim(t, closure, packruntest.Options{})
	in := simInput(digest, "0.1.0")
	in.Calibration = spec.Calibration{}

	pipelinetest.Handle1(s.w, activities.NameWriteFiles, func(_ workflow.Context, req activities.WriteFilesRequest) (activities.WriteFilesResult, error) {
		return activities.WriteFiles(t.Context(), req)
	})
	pipelinetest.Handle1(s.w, activities.NameFileRead, func(_ workflow.Context, req activities.FileReadRequest) (activities.FileReadResult, error) {
		return (activities.HostFS{}).ReadFile(t.Context(), req)
	})

	return s, in
}

// Sends the workflow's spec to Docker unchanged except for network isolation.
// Image creation uses the cached image and cannot pull from a registry.
func runWorkspaceTestContainer(ctx context.Context, cli *client.Client, job dockerlib.JobSpec) (dockerlib.JobReport, error) {
	ctx, cancel := context.WithTimeout(ctx, simDeadlock/2)
	defer cancel()

	host := *job.Host
	host.NetworkMode = "none"
	for _, entry := range host.Mounts {
		if !strings.HasPrefix(entry.Source, machine.Workspace()+"/") {
			return dockerlib.JobReport{}, fmt.Errorf("mount source %q: %w", entry.Source, os.ErrInvalid)
		}
	}
	for _, bind := range host.Binds {
		source, _, _ := strings.Cut(bind, ":")
		if !strings.HasPrefix(source, machine.Workspace()+"/") {
			return dockerlib.JobReport{}, fmt.Errorf("bind source %q: %w", source, os.ErrInvalid)
		}
	}

	// A run cut short by its deadline (a loaded -race run) can leave its
	// container behind; the next run of the test takes the same name.
	_ = cli.ContainerRemove(ctx, job.Name, container.RemoveOptions{Force: true})

	created, err := cli.ContainerCreate(ctx, job.Config, &host, nil, nil, job.Name)
	if err != nil {
		return dockerlib.JobReport{}, fmt.Errorf("create local container: %w", err)
	}

	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), simDeadlock/2)
		defer stop()

		_ = cli.ContainerRemove(cleanup, created.ID, container.RemoveOptions{Force: true})
	}()

	if err := cli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
		return dockerlib.JobReport{}, fmt.Errorf("start local container: %w", err)
	}

	done, failed := cli.ContainerWait(ctx, created.ID, container.WaitConditionNotRunning)
	select {
	case status := <-done:
		return dockerlib.JobReport{ExitCode: int(status.StatusCode), LogPath: "/docker/job.log"}, nil
	case err := <-failed:
		return dockerlib.JobReport{}, fmt.Errorf("wait for local container: %w", err)
	case <-ctx.Done():
		return dockerlib.JobReport{}, fmt.Errorf("wait for local container: %w", ctx.Err())
	}
}

func TestSimulatedSSHIdentityMounts(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())
	stand := `
def stand(i, env):
    db = role("db", size = "s")
    svc = service("svc", on=db, image="ghcr.io/stroppy-io/svc:1", ssh_group="cluster", ssh_dir="/etc/cluster/ssh")
    return [db, svc]
`
	s, in := workspaceSim(t, mountClosure("0.1.0", mountModule(stand)))
	pipelinetest.Handle1(s.w, activities.NameWorkspaceSSHIdentity,
		func(_ workflow.Context, name string) (activities.SSHIdentity, error) {
			return activities.WorkspaceSSHIdentity(t.Context(), name)
		})

	var declared string
	s.w.OnDeclare(func(resource pipelinetest.Resource) {
		if strings.HasSuffix(string(resource.Ref), "-db-1-svc") {
			declared = string(resource.Spec)
		}
	})

	_, err := s.execute(t, in, nil)
	require.NoError(t, err)
	require.Contains(t, declared, "/etc/cluster/ssh/id_ed25519")
	require.Contains(t, declared, "/etc/cluster/ssh/id_ed25519.pub")
	require.Contains(t, declared, "/etc/cluster/ssh/authorized_keys")
	require.NotContains(t, declared, "OPENSSH PRIVATE KEY")
	private := filepath.Join(machine.Workspace(), "ssh-identities", "cluster", "id_ed25519")
	require.FileExists(t, private)
	info, err := os.Stat(private)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

// A TLS group: the node's service gets ca.crt, node.crt and node.key, the
// client job ca.crt and client.root.*; the private keys stay in the
// machine's workspace and only their paths reach the container spec.
func TestSimulatedTLSMounts(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())
	stand := `
def stand(i, env):
    db = role("db", size = "s")
    svc = service("svc", on=db, image="ghcr.io/stroppy-io/svc:1", tls=tls("cluster", "/certs"))
    init = job("init", on=db, image="ghcr.io/stroppy-io/svc:1", cmd=["true"], after=[svc], tls=tls("cluster", "/certs", user="root"))
    return [db, svc, init]
`
	s, in := workspaceSim(t, mountClosure("0.1.0", mountModule(stand)))
	installTLS(t, s)

	declared := map[string]string{}
	s.w.OnDeclare(func(resource pipelinetest.Resource) {
		if strings.HasSuffix(string(resource.Ref), "-db-1-svc") {
			declared["-db-1-svc"] = string(resource.Spec)
		}
	})
	pipelinetest.Handle1(s.w, "docker.job", func(_ workflow.Context, job dockerlib.JobSpec) (dockerlib.JobReport, error) {
		if strings.HasSuffix(job.Name, "-db-1-init") {
			spec, err := json.Marshal(job)
			declared["-db-1-init"] = string(spec)

			return dockerlib.JobReport{}, err
		}

		return dockerlib.JobReport{}, nil
	})

	result, err := s.execute(t, in, nil)
	require.NoError(t, err)
	require.Nil(t, result.Failure, "%+v", result.Failure)
	for _, file := range []string{"/certs/ca.crt", "/certs/node.crt", "/certs/node.key"} {
		require.Contains(t, declared["-db-1-svc"], file)
	}
	for _, file := range []string{"/certs/ca.crt", "/certs/client.root.crt", "/certs/client.root.key"} {
		require.Contains(t, declared["-db-1-init"], file)
	}
	for _, spec := range declared {
		require.NotContains(t, spec, "PRIVATE KEY")
	}
	key := filepath.Join(machine.Workspace(), "tls", "cluster", "node.key")
	info, err := os.Stat(key)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

// installTLS runs the TLS activities of the simulation on the test's own
// workspace: a group gets a real authority and real certificates.
func installTLS(t *testing.T, s *sim) {
	t.Helper()

	pipelinetest.Handle1(s.w, activities.NameTLSAuthority,
		func(_ workflow.Context, group string) (activities.TLSAuthority, error) {
			return activities.TLSEnsureAuthority(t.Context(), group)
		})
	pipelinetest.Handle1(s.w, activities.NameTLSKey,
		func(_ workflow.Context, req activities.TLSKeyRequest) (activities.TLSKey, error) {
			return activities.TLSEnsureKey(t.Context(), req)
		})
	pipelinetest.Handle1(s.w, activities.NameTLSSign,
		func(_ workflow.Context, req activities.TLSSignRequest) (activities.TLSCertificate, error) {
			return activities.TLSSign(t.Context(), req)
		})
}

// A declared file under a TLS member's directory is refused before the
// container is created: the platform mounts its own certificates there.
func TestSimulatedTLSFileOverlapRefused(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())
	stand := `
def stand(i, env):
    db = role("db", size = "s")
    svc = service("svc", on=db, image="ghcr.io/stroppy-io/svc:1", files={"/certs/node.key": "own"}, tls=tls("cluster", "/certs"))
    return [db, svc]
`
	s, in := workspaceSim(t, mountClosure("0.1.0", mountModule(stand)))
	installTLS(t, s)

	_, err := s.execute(t, in, nil)
	require.ErrorContains(t, err, `TLS file target "/certs/node.key" overlaps a declared file`)
}

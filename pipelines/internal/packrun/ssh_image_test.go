package packrun

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/docker/docker/api/types/container"
	dockermount "github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/client"
	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/machine"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
)

func TestLocalMPPImageConsumesWorkspaceIdentity(t *testing.T) {
	const image = "registry.stroppy.io/stroppy-io/greenplum:7.1.0"
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), simDeadlock)
	defer cancel()
	if _, err := cli.ImageInspect(ctx, image); err != nil {
		t.Skipf("requires the locally cached image %s: %v", image, err)
	}

	workspace := t.TempDir()
	t.Setenv(machine.EnvWorkspace, workspace)
	identity, err := activities.WorkspaceSSHIdentity(ctx, "greenplum")
	require.NoError(t, err)
	line, err := authorizedIdentity("127.0.0.1", identity.PublicKey, false)
	require.NoError(t, err)
	publicKey := filepath.Join(workspace, "id_ed25519.pub")
	authorizedKeys := filepath.Join(workspace, "authorized_keys")
	require.NoError(t, os.WriteFile(publicKey, []byte(identity.PublicKey), 0o600))
	require.NoError(t, os.WriteFile(authorizedKeys, []byte(line), 0o600))

	var mounts []dockermount.Mount
	for _, file := range []string{identity.PrivatePath, publicKey, authorizedKeys} {
		mounts = append(mounts, dockermount.Mount{
			Type: dockermount.TypeBind, Source: file, Target: "/etc/mpp/ssh/" + filepath.Base(file), ReadOnly: true,
		})
	}

	result, err := runWorkspaceTestContainer(ctx, cli, dockerlib.JobSpec{
		Config: &container.Config{Image: image, Cmd: []string{
			"bash", "-ec",
			`test "$(runuser -u gpadmin -- ssh -o BatchMode=yes -o ConnectTimeout=5 127.0.0.1 id -un)" = gpadmin`,
		}},
		Host: &container.HostConfig{Mounts: mounts},
	})
	require.NoError(t, err)
	require.Zero(t, result.ExitCode)
}

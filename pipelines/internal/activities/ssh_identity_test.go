package activities

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/graphene-ci/pipeline/pkg/machine"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestWorkspaceSSHIdentity(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv(machine.EnvWorkspace, workspace)

	first, err := WorkspaceSSHIdentity(t.Context(), "cluster-a")
	require.NoError(t, err)
	require.Equal(t, filepath.Join(workspace, "ssh-identities", "cluster-a", "id_ed25519"), first.PrivatePath)
	info, err := os.Stat(first.PrivatePath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	private, err := os.ReadFile(first.PrivatePath)
	require.NoError(t, err)
	signer, err := ssh.ParsePrivateKey(private)
	require.NoError(t, err)
	require.Equal(t, string(ssh.MarshalAuthorizedKey(signer.PublicKey())), first.PublicKey)

	retried, err := WorkspaceSSHIdentity(t.Context(), "cluster-a")
	require.NoError(t, err)
	require.Equal(t, first, retried)
	other, err := WorkspaceSSHIdentity(t.Context(), "cluster-b")
	require.NoError(t, err)
	require.NotEqual(t, first.PublicKey, other.PublicKey)
}

func TestWorkspaceSSHIdentityRejectsUnsafeName(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())
	for _, name := range []string{"", "../outside", "/outside", "some/path"} {
		_, err := WorkspaceSSHIdentity(t.Context(), name)
		require.Error(t, err, name)
	}
}

func TestWorkspaceSSHIdentityConcurrentRetries(t *testing.T) {
	t.Setenv(machine.EnvWorkspace, t.TempDir())

	const attempts = 8
	type outcome struct {
		identity SSHIdentity
		err      error
	}
	results := make(chan outcome, attempts)
	for range attempts {
		go func() {
			identity, err := WorkspaceSSHIdentity(t.Context(), "cluster-a")
			results <- outcome{identity: identity, err: err}
		}()
	}

	first := <-results
	require.NoError(t, first.err)
	for range attempts - 1 {
		next := <-results
		require.NoError(t, next.err)
		require.Equal(t, first.identity, next.identity)
	}
	entries, err := os.ReadDir(filepath.Dir(first.identity.PrivatePath))
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

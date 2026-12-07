package activities

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/graphene-ci/pipeline/pkg/machine"
	"github.com/stretchr/testify/require"
)

func TestWriteFilesJobWorkspace(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv(machine.EnvWorkspace, workspace)

	const content = "[config]\nkey = \"value\"\n"

	req := WriteFilesRequest{
		Dir: "containers", OutputDir: "job/out",
		Files: []WorkspaceFile{{Path: "job/files/config", Content: content, Mode: "0600"}},
	}
	written, err := WriteFiles(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(workspace, "containers", "job", "out"), written.Output)
	require.DirExists(t, written.Output)
	require.Len(t, written.Paths, 1)
	file, err := os.Stat(written.Paths[0])
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), file.Mode().Perm())
	got, err := os.ReadFile(written.Paths[0])
	require.NoError(t, err)
	require.Equal(t, content, string(got))

	retry, err := WriteFiles(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, written, retry)
}

func TestWriteFilesJobWorkspaceRefusesOutsidePaths(t *testing.T) {
	workspace, outside := t.TempDir(), t.TempDir()
	t.Setenv(machine.EnvWorkspace, workspace)

	require.NoError(t, os.Symlink(outside, filepath.Join(workspace, "redirect")))

	for _, tc := range []struct {
		name string
		req  WriteFilesRequest
	}{
		{"absolute base", WriteFilesRequest{Dir: outside, OutputDir: "out"}},
		{"absolute output", WriteFilesRequest{Dir: "containers", OutputDir: filepath.Join(outside, "out")}},
		{"traversal", WriteFilesRequest{Dir: "containers", OutputDir: "../../out"}},
		{"directory symlink", WriteFilesRequest{Dir: "redirect", OutputDir: "out"}},
		{"input symlink", WriteFilesRequest{Dir: "redirect", Files: []WorkspaceFile{{Path: "config", Content: "do not write"}}}},
	} {
		_, err := WriteFiles(t.Context(), tc.req)
		require.Error(t, err, tc.name)
		files, err := os.ReadDir(outside)
		require.NoError(t, err, tc.name)
		require.Empty(t, files, tc.name)
	}
}

func TestHostFSReadFileMissingOutcome(t *testing.T) {
	t.Parallel()

	fs := HostFS{Root: t.TempDir()}
	require.NoError(t, os.Mkdir(filepath.Join(fs.Root, "directory"), directoryMode))

	missing, err := fs.ReadFile(t.Context(), FileReadRequest{Path: "/absent", MissingOK: true})
	require.NoError(t, err)
	require.Equal(t, FileReadResult{Missing: true}, missing)

	_, err = fs.ReadFile(t.Context(), FileReadRequest{Path: "/absent"})
	require.ErrorIs(t, err, os.ErrNotExist)

	failed, err := fs.ReadFile(t.Context(), FileReadRequest{Path: "/directory", MissingOK: true})
	require.Error(t, err)
	require.False(t, failed.Missing)
}

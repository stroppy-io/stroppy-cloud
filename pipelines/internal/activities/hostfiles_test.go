package activities

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// The files land under the machine's root, written in path order.
func TestHostFSWriteFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	fs := HostFS{Root: root}

	got, err := fs.WriteFiles(context.Background(), HostWriteRequest{Files: map[string]string{
		"/etc/stroppy/b.conf": "b", "/etc/stroppy/a.conf": "a", "/data/x/report.json": "{}",
	}})
	require.NoError(t, err)
	require.Equal(t, []string{"/data/x/report.json", "/etc/stroppy/a.conf", "/etc/stroppy/b.conf"}, got.Paths)

	for path, want := range map[string]string{"/etc/stroppy/a.conf": "a", "/etc/stroppy/b.conf": "b", "/data/x/report.json": "{}"} {
		content, err := os.ReadFile(filepath.Join(root, path))
		require.NoError(t, err)
		require.Equal(t, want, string(content))
	}

	// A path under a file cannot be made.
	_, err = fs.WriteFiles(context.Background(), HostWriteRequest{Files: map[string]string{"/etc/stroppy/a.conf/child": "x"}})
	require.ErrorContains(t, err, "write /etc/stroppy/a.conf/child")
}

func TestHostFSReadFile(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	fs := HostFS{Root: root}

	require.NoError(t, os.MkdirAll(filepath.Join(root, "etc"), directoryMode))
	require.NoError(t, os.WriteFile(filepath.Join(root, "etc", "note"), []byte("whole text"), fileMode))

	got, err := fs.ReadFile(context.Background(), FileReadRequest{Path: "/etc/note"})
	require.NoError(t, err)
	require.Equal(t, "whole text", got.Content)
	require.False(t, got.Truncated)

	cut, err := fs.ReadFile(context.Background(), FileReadRequest{Path: "/etc/note", MaxBytes: 4})
	require.NoError(t, err)
	require.Equal(t, "whol", cut.Content)
	require.True(t, cut.Truncated)

	_, err = fs.ReadFile(context.Background(), FileReadRequest{Path: "/etc/absent"})
	require.ErrorContains(t, err, "read /etc/absent")
}

// Without a root the paths are the host's own (the recording pass).
func TestHostFSWithoutRoot(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "note")
	require.NoError(t, os.WriteFile(file, []byte("plain"), fileMode))

	got, err := HostFS{}.ReadFile(context.Background(), FileReadRequest{Path: file})
	require.NoError(t, err)
	require.Equal(t, "plain", got.Content)
}

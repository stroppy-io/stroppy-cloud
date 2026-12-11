package activities

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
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
	require.False(t, got.Missing, got.TooLarge)

	_, err = fs.ReadFile(context.Background(), FileReadRequest{Path: "/etc/absent"})
	require.ErrorContains(t, err, "read /etc/absent")
}

// A file the engine cannot carry as an answer is refused by name with its
// size: sent as it is, Temporal would refuse the payload itself, the call
// could not even report its failure, and the activity would be retried
// without end (the full TPC-H report did exactly that on the cloud).
func TestHostFSReadFileRefusesWhatTheEngineCannotCarry(t *testing.T) {
	t.Parallel()

	report := filepath.Join(t.TempDir(), "data", "report.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(report), directoryMode))
	fs := HostFS{Root: filepath.Dir(filepath.Dir(report))}

	write := func(content string) FileReadResult {
		require.NoError(t, os.WriteFile(report, []byte(content), fileMode))

		got, err := fs.ReadFile(t.Context(), FileReadRequest{Path: "/data/report.json", MissingOK: true})
		require.NoError(t, err)

		return got
	}

	asLargeAsAPayload := write(strings.Repeat("a", spec.MaxPayloadBytes))
	require.True(t, asLargeAsAPayload.TooLarge)
	require.Equal(t, int64(spec.MaxPayloadBytes), asLargeAsAPayload.Size)
	require.Empty(t, asLargeAsAPayload.Content)

	// Small as text, larger than a payload once escaped.
	escaped := write(strings.Repeat(`"`, spec.MaxPayloadBytes/2+1))
	require.True(t, escaped.TooLarge)
	require.Empty(t, escaped.Content)

	// A report of a megabyte travels.
	travels := write(strings.Repeat("a", 1<<20))
	require.False(t, travels.TooLarge)
	require.Len(t, travels.Content, 1<<20)
}

// Bytes travel as base64, four characters for three: a saved file is
// refused before twice less than a payload of text would be.
func TestPayloadFits(t *testing.T) {
	t.Parallel()

	require.True(t, PayloadFits(HostWriteRequest{Files: map[string]string{"/etc/a": strings.Repeat("a", 1000)}}))
	require.True(t, PayloadFits([]byte(strings.Repeat("a", spec.MaxPayloadBytes/2))))
	require.False(t, PayloadFits([]byte(strings.Repeat("a", spec.MaxPayloadBytes*3/4+16))))
	require.False(t, PayloadFits(FileReadRequest{Path: strings.Repeat("p", spec.MaxPayloadBytes)}))
	require.Equal(t, len(`{"Files":{"/etc/a":"aaa"}}`), PayloadSize(HostWriteRequest{Files: map[string]string{"/etc/a": "aaa"}}))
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

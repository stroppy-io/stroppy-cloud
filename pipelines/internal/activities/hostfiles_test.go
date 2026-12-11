package activities

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/jsonomit"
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

// A report is read without what no measure needs: the histogram of every
// stream. The machine takes them out before the text travels, so a report
// that was too large to answer fits.
func TestHostFSReadFileOmitsMembers(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	fs := HostFS{Root: root}
	report := `{"schema":4,"metrics":{"q1":{"average":12.5,"bounds":[1,2],"series":[{"a":1}]},"q2":{"series":[]}},"runs":[{"name":"main"}]}`
	require.NoError(t, os.MkdirAll(filepath.Join(root, "data"), directoryMode))
	require.NoError(t, os.WriteFile(filepath.Join(root, "data", "report.json"), []byte(report), fileMode))

	got, err := fs.ReadFile(t.Context(), FileReadRequest{Path: "/data/report.json", Omit: []string{"metrics.*.series"}})
	require.NoError(t, err)
	require.JSONEq(t, `{"schema":4,"metrics":{"q1":{"average":12.5,"bounds":[1,2]},"q2":{}},"runs":[{"name":"main"}]}`, got.Content)
	require.False(t, got.TooLarge)

	// A path that is not one of the package's is refused before the file is
	// touched: nothing is dropped by a typo.
	_, err = fs.ReadFile(t.Context(), FileReadRequest{Path: "/data/report.json", Omit: []string{"metrics.*"}})
	require.ErrorIs(t, err, jsonomit.ErrPattern)

	// What is not JSON cannot lose members.
	require.NoError(t, os.WriteFile(filepath.Join(root, "data", "plain.txt"), []byte("text"), fileMode))
	_, err = fs.ReadFile(t.Context(), FileReadRequest{Path: "/data/plain.txt", Omit: []string{"a.b"}})
	require.ErrorContains(t, err, "not JSON")

	// Too large as it is, an answer without its heavy member.
	huge := `{"kept":"x","heavy":"` + strings.Repeat("a", spec.MaxPayloadBytes) + `"}`
	require.NoError(t, os.WriteFile(filepath.Join(root, "data", "huge.json"), []byte(huge), fileMode))
	asIs, err := fs.ReadFile(t.Context(), FileReadRequest{Path: "/data/huge.json"})
	require.NoError(t, err)
	require.True(t, asIs.TooLarge)

	light, err := fs.ReadFile(t.Context(), FileReadRequest{Path: "/data/huge.json", Omit: []string{"heavy"}})
	require.NoError(t, err)
	require.JSONEq(t, `{"kept":"x"}`, light.Content)
}

// Digest is a machine file's sha256 and size: what the run's result names
// for a file it saved from a machine without carrying its bytes.
func TestHostFSDigest(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	fs := HostFS{Root: root}
	content := "the report, as stroppy wrote it\n"
	require.NoError(t, os.MkdirAll(filepath.Join(root, "out"), directoryMode))
	require.NoError(t, os.WriteFile(filepath.Join(root, "out", "report.json"), []byte(content), fileMode))

	got, err := fs.Digest(t.Context(), FileDigestRequest{Path: "/out/report.json"})
	require.NoError(t, err)
	sum := sha256.Sum256([]byte(content))
	require.Equal(t, FileDigestResult{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content))}, got)

	_, err = fs.Digest(t.Context(), FileDigestRequest{Path: "/out/absent.json"})
	require.ErrorContains(t, err, "digest /out/absent.json")
}

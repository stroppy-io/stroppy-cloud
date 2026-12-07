package activities

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// The exit code is data; the tail is the end of the output.
func TestHostCommand(t *testing.T) {
	t.Parallel()

	got, err := HostCommand(context.Background(), HostCommandRequest{Argv: []string{"echo", "hello world"}})
	require.NoError(t, err)
	require.Zero(t, got.ExitCode)
	require.Equal(t, "hello world\n", got.Tail)

	failed, err := HostCommand(context.Background(), HostCommandRequest{Argv: []string{"sh", "-c", "echo oops >&2; exit 3"}})
	require.NoError(t, err)
	require.Equal(t, 3, failed.ExitCode)
	require.Contains(t, failed.Tail, "oops")

	_, err = HostCommand(context.Background(), HostCommandRequest{})
	require.ErrorIs(t, err, ErrArgvEmpty)
}

// The working directory is on the machine: a relative path resolves in it.
func TestHostCommandDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "note.txt"), []byte("from the dir\n"), 0o644))

	got, err := HostCommand(context.Background(), HostCommandRequest{Argv: []string{"cat", "note.txt"}, Dir: dir})
	require.NoError(t, err)
	require.Zero(t, got.ExitCode)
	require.Equal(t, "from the dir\n", got.Tail)
}

// No shell: a word that would be code to a shell is a word. Each case is
// echoed back literally and the planted file is never created.
func TestHostCommandHasNoShell(t *testing.T) {
	t.Parallel()

	planted := filepath.Join(t.TempDir(), "pwned")

	cases := map[string]string{
		"command substitution": "$(id)",
		"backticks":            "`id`",
		"variable":             "$HOME",
		"single quote":         "a'b",
		"double quote":         `a"b`,
		"newline":              "a\nb",
		"empty":                "",
		"semicolon":            "x; touch " + planted,
		"and":                  "x && touch " + planted,
		"pipe":                 "x | touch " + planted,
	}

	for name, word := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := HostCommand(context.Background(), HostCommandRequest{Argv: []string{"printf", "%s", word}})
			require.NoError(t, err)
			require.Zero(t, got.ExitCode)
			require.Equal(t, word, got.Tail)

			_, err = os.Stat(planted)
			require.ErrorIs(t, err, os.ErrNotExist, "the planted file must not exist")
		})
	}
}

// A directory given like code stays a directory name (and is not found).
func TestHostCommandDirIsNotCode(t *testing.T) {
	t.Parallel()

	got, err := HostCommand(context.Background(), HostCommandRequest{Argv: []string{"pwd"}, Dir: "$(id)"})
	require.NoError(t, err)
	require.NotZero(t, got.ExitCode)
}

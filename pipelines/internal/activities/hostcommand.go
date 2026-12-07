package activities

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/graphene-ci/pipeline/pkg/machine"
	"github.com/graphene-ci/pipeline/pkg/obs"
)

// NameHostCommand is the wire name of HostCommand.
const NameHostCommand = "stroppy.host.command"

// commandTailBytes is how much of a command's output travels back.
const commandTailBytes = 16 * 1024

// ErrArgvEmpty is a command line with no words.
var ErrArgvEmpty = errors.New("argv is empty")

// HostCommandRequest is one command line on the machine this body runs on
// (chrooted from the agent's container): ctx.command's result. There is
// no shell: a word is a word, whatever it contains.
type HostCommandRequest struct {
	Argv []string `json:"argv"`
	// Dir is the working directory on the machine ("" = the agent's).
	Dir string `json:"dir,omitempty"`
}

// HostCommandResult is the outcome: the exit code is data, the tail is
// the end of the output (every line is logged as it runs).
type HostCommandResult struct {
	ExitCode int    `json:"exit_code"`
	Tail     string `json:"tail,omitempty"`
}

// HostCommand runs the argv on the machine and returns its outcome; a
// non-zero exit is data, not an error. The program is exec'd directly
// through the machine's command helper; a working directory is env's -C,
// so no value ever reaches a shell.
func HostCommand(ctx context.Context, req HostCommandRequest) (HostCommandResult, error) {
	if len(req.Argv) == 0 {
		return HostCommandResult{}, ErrArgvEmpty
	}

	argv := req.Argv
	if req.Dir != "" {
		argv = append([]string{"env", "-C", req.Dir}, argv...)
	}

	tail, err := obs.RunTail(ctx, machine.Command(ctx, argv[0], argv[1:]...), commandTailBytes)

	result := HostCommandResult{Tail: tail}

	var exit *exec.ExitError
	if errors.As(err, &exit) {
		result.ExitCode = exit.ExitCode()

		return result, nil
	}

	if err != nil {
		return result, fmt.Errorf("command: %w", err)
	}

	return result, nil
}

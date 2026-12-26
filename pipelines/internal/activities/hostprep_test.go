package activities

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/graphene-ci/pipeline/pkg/machine"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A step that prints nothing for minutes (mkfs of a large disk) still says
// it is alive, so a machine that went silent is told from a slow one.
func TestHostPrepBeatsWhileTheScriptIsSilent(t *testing.T) {
	t.Setenv(machine.EnvRoot, "")

	seen := filepath.Join(t.TempDir(), "third-beat")

	every, on, beat := heartbeatEvery, heartbeatsOn, heartbeat

	t.Cleanup(func() { heartbeatEvery, heartbeatsOn, heartbeat = every, on, beat })

	var beats atomic.Int32

	heartbeatEvery = 10 * time.Millisecond
	heartbeatsOn = func(context.Context) bool { return true }
	heartbeat = func(context.Context, ...any) {
		if beats.Add(1) == 3 {
			_ = os.WriteFile(seen, nil, 0o600)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	_, err := HostPrep(ctx, HostPrepRequest{
		Kind: spec.HostPrepDisks, Content: "while [ ! -e '" + seen + "' ]; do sleep 0.01; done",
	})
	require.NoError(t, err)
	require.GreaterOrEqual(t, beats.Load(), int32(3))
}

// The script's own refusal repeats word for word: it is the answer.
func TestHostPrepRefusalIsNotRetried(t *testing.T) {
	t.Setenv(machine.EnvRoot, "")

	_, err := HostPrep(t.Context(), HostPrepRequest{
		Kind: spec.HostPrepDisks, Content: "echo refusing to format >&2; exit 1",
	})
	require.ErrorContains(t, err, "refusing to format")

	var refusal *temporal.ApplicationError

	require.ErrorAs(t, err, &refusal)
	require.True(t, refusal.NonRetryable())
}

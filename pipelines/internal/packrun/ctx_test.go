package packrun

import (
	"testing"
	"time"

	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

func TestActivitySourceUsesStarlarkCaller(t *testing.T) {
	t.Parallel()

	const file = "demo/sample@0.1.0/bench/main.star"
	var got activity.SourcePosition
	trace := starlark.NewBuiltin("trace", func(
		thread *starlark.Thread, _ *starlark.Builtin, _ starlark.Tuple, _ []starlark.Tuple,
	) (starlark.Value, error) {
		got = activitySource(positionOf(thread))
		return starlark.None, nil
	})
	_, err := starlark.ExecFileOptions(&syntax.FileOptions{}, &starlark.Thread{Name: "source"}, file,
		"def demo():\n    trace()\ndemo()\n", starlark.StringDict{"trace": trace},
	)
	require.NoError(t, err)
	require.Equal(t, activity.SourcePosition{File: file, Line: 2, Column: 10}, got)
	require.Len(t, atSource(got, activity.WithMaxAttempts(2)), 2)
	require.Len(t, atSource(activitySource(abi.Position{}), activity.WithMaxAttempts(2)), 1)
	require.Empty(t, atSource(activity.SourcePosition{File: "/tmp/private.star", Line: 1, Column: 1}))
}

// A step's container outlives an outage of the cluster that holds Graphene:
// on 2026-12-17 the cluster was dark for eleven minutes, the engine took the
// five-minute silence of every running job for a dead worker, and the retry
// replaced a TPC-DS benchmark three hours in with a fresh one that refused
// the half-applied refresh set. The window covers such an outage with room.
func TestLongActivitiesOutliveAClusterOutage(t *testing.T) {
	t.Parallel()

	const outage = 11 * time.Minute

	require.GreaterOrEqual(t, longSilence, 2*outage)
}

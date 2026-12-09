package share

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/packpages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

func TestPublicDiagnosticsForSavedSnapshots(t *testing.T) {
	t.Parallel()

	private := map[string]string{"error": "fixture diagnostic"}
	pack := SharedRun{
		Timeline: []run.Event{{Title: "private event"}},
		Result:   json.RawMessage(`{"detail":"private"}`),
		Pack: &packpages.Report{Timeline: packpages.TimelinePage{
			Failure: &packpages.Failure{Type: "test", Key: "test_failed", Params: private},
			Refusal: &packpages.Refusal{Key: "too_small", Params: private},
		}},
	}
	original := Snapshot{Run: &pack}
	public := publicDiagnostics(original)

	require.Equal(t, "test_failed", public.Run.Pack.Timeline.Failure.Key)
	require.Empty(t, public.Run.Pack.Timeline.Failure.Params)
	require.Empty(t, public.Run.Pack.Timeline.Refusal.Params)
	require.Empty(t, public.Run.Timeline)
	require.Empty(t, public.Run.Result)
	require.Equal(t, private, original.Run.Pack.Timeline.Failure.Params)
}

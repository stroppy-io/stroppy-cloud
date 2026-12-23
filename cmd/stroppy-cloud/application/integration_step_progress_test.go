//go:build integration

package application

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// liveStep is a run's open package step as the console's summary tells it.
type liveStep struct {
	Key        string   `json:"key"`
	Ratio      *float64 `json:"ratio"`
	Activities *float64 `json:"activities"`
}

// The live progress of an open step is read from the metrics store by the
// expressions the step named when it opened: the run's workflow reports none,
// so a long step costs its run's history nothing.
func TestE2EStepProgressIsReadFromTheMetricsStore(t *testing.T) {
	t.Parallel()

	e, tok, slug, _ := publishedPackFixture(t)
	profileID := e.yandexProfile(tok, slug)
	base := "/api/v1/t/" + slug

	// The replay pauses right after the step opened: the step stays open.
	e.graphene.hold("step.started")

	var receipt struct{ ID uuid.UUID }
	e.want(e.req(http.MethodPost, base+"/runs", map[string]any{
		"test": slug + "/x@0.1.0", "inputs": map[string]int{"warehouses": 2}, "provider_profile_id": profileID, "bind": fixtureBind(),
	}, tok), http.StatusCreated, &receipt)

	read := func() liveStep {
		var view struct {
			Summary struct {
				PackStep liveStep `json:"pack_step"`
			} `json:"summary"`
		}
		e.want(e.req(http.MethodGet, base+"/runs/"+receipt.ID.String(), nil, tok), http.StatusOK, &view)

		return view.Summary.PackStep
	}

	eventually(t, 30*time.Second, func() bool {
		e.app.services.Projector.Tick(e.ctx)

		return read().Key == "run"
	})
	// Nothing was written for the run yet: a missing sample is missing, not zero.
	require.Nil(t, read().Ratio)
	require.Nil(t, read().Activities)

	// The workload reports its progress the way stroppy does.
	id := receipt.ID.String()
	// The executor labels every series of the run with graphene.run: JSON
	// import, since the text format takes no dot in a label name.
	now := time.Now().UnixMilli()
	line := func(name string, value float64) string {
		return fmt.Sprintf(`{"metric":{"__name__":%q,"stroppy_step":"run",%q:%q},"values":[%g],"timestamps":[%d]}`+"\n", name, spec.ScopeRun, id, value, now)
	}
	lines := line("stroppy_progress_ratio", 0.42) + line("stroppy_progress_activity_active", 1) + line("stroppy_progress_current", 7)
	res, err := http.Post(victoriaMetricsURL+"/api/v1/import", "application/json", strings.NewReader(lines))
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusNoContent, res.StatusCode)

	var open liveStep

	eventually(t, 30*time.Second, func() bool {
		open = read()

		return open.Ratio != nil && *open.Ratio == 0.42 && open.Activities != nil && *open.Activities == 7
	})
	require.Equal(t, "run", open.Key)

	e.graphene.release(id)
}

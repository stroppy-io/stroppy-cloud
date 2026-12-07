package packpages

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

type mapBlobs map[string][]byte

func (b mapBlobs) Open(_ context.Context, sha string) ([]byte, error) {
	return b[sha], nil
}

// A publication names what a package run pinned and what its launch was
// given, carries its steps, and carries the report page only when it shows
// data: with the page come the words of every language.
func TestReport(t *testing.T) {
	t.Parallel()

	words := map[string][]byte{
		"en.json": []byte(`{"tests.smoke":"Smoke","measures.rate":"Rate"}`),
		"ru.json": []byte(`{"tests.smoke":"Дым","measures.rate":"Скорость"}`),
	}
	files := map[string]packages.FileInfo{}
	for name, data := range words {
		sum := sha256.Sum256(data)
		files[name] = packages.FileInfo{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}
	}

	r, release := fixture(t)
	release.Files = files
	release.Manifest = &packages.Manifest{Locales: "."}
	r.RunSpec = encode(t, spec.PackRun{
		RunID: r.ID.String(), Tenant: "acme", Test: fixtureTest, Closure: spec.ClosureRef{SHA256: fixturePin},
		Inputs: map[string]any{"warehouses": float64(7), "token": "a secret"},
	})
	r.Snapshot.Pack = &run.PackSnapshot{Test: fixtureTest, ClosureSHA256: fixturePin, Machines: []spec.Machine{
		{Name: "runner-1", Role: "runner", CPU: 4, MemoryGB: 8, InstanceType: "standard-v3"},
	}}
	// As published, the manifest carries every surface: `report` is the
	// results page the fixture did not replace.
	release.Tests[0].Pages[abi.SurfaceReport] = release.Tests[0].Pages[abi.SurfaceResults]
	// One plain input and one secret, as the launch form declares them.
	release.Tests[0].Schema = []byte(`{"fields":[{"name":"warehouses"},{"name":"token","secret":true}]}`)
	release.Tests[0].Inputs = []abi.InputM{{Key: "warehouses", Default: float64(1)}, {Key: "token"}}
	s, err := New(fixtureRuns{r}, fixtureRegistry{release}, mapBlobs{
		files["en.json"].SHA256: words["en.json"], files["ru.json"].SHA256: words["ru.json"],
	}, NoSources{}, time.Now)
	require.NoError(t, err)

	ctx := t.Context()
	overview, err := s.Report(ctx, auth.Actor{}, r.TenantID, r.ID, false)
	require.NoError(t, err)
	require.Equal(t, fixtureTest, overview.Test)
	require.Equal(t, fixturePin, overview.ClosureSHA256)
	require.Equal(t, map[string]string{"warehouses": "7"}, overview.Inputs, "a secret input stays in")
	require.Equal(t, "load", overview.Timeline.Steps[0].Key)
	require.Equal(t, map[string]Measure{
		"rate": {Unit: "ops", Better: "higher"}, "latency": {Unit: "ms", Better: "lower"},
	}, overview.Measures)
	require.Equal(t, []Machine{{Name: "runner-1", Role: "runner", CPU: 4, MemoryGB: 8, InstanceType: "standard-v3"}},
		overview.Machines)
	require.Nil(t, overview.Page, "an overview shows no data")

	full, err := s.Report(ctx, auth.Actor{}, r.TenantID, r.ID, true)
	require.NoError(t, err)
	require.Len(t, full.Page.Frames, 2)
	require.Equal(t, map[string]string{"tests.smoke": "Smoke", "measures.rate": "Rate"}, full.Texts["en"])
	require.Equal(t, map[string]string{"tests.smoke": "Дым", "measures.rate": "Скорость"}, full.Texts["ru"])
}

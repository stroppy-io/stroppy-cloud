package presets_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/presets"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

type registry struct {
	versions []packages.VersionSummary
	releases map[string]packages.Release
}

func (r registry) Get(_ context.Context, _ *uuid.UUID, _, _ string) (packages.Package, error) {
	return packages.Package{Versions: r.versions}, nil
}

func (r registry) ReleaseOf(_ context.Context, _ *uuid.UUID, _, _, ver string) (packages.Release, error) {
	release, ok := r.releases[ver]
	if !ok {
		return packages.Release{}, errs.NotFound("release")
	}

	return release, nil
}

func TestSelection(t *testing.T) {
	t.Parallel()

	cases := []struct {
		address string
		want    string
		reason  string
	}{
		{address: "stroppy/demo@v0/bench", want: "stroppy/demo@v0/0.2.0/bench"},
		{address: "stroppy/demo@0.1.0/bench", want: "stroppy/demo@v0/0.1.0/bench"},
		{address: "stroppy/demo@0.5.0-rc.1/bench", want: "stroppy/demo@v0/0.5.0-rc.1/bench"},
		{address: "stroppy/demo@v1/bench", reason: "preset_release_not_found"},
		{address: "stroppy/demo@0.4.0/bench", reason: "release_yanked"},
		{address: "stroppy/demo@0.0.1/bench", reason: "release_not_found"},
		{address: "stroppy/demo@v0/no_test", reason: "test_not_found"},
		{address: "stroppy/demo@v00/bench", reason: "test_address"},
		{address: "stroppy/demo@v0/a/b", reason: "test_address"},
	}

	for _, tc := range cases {
		t.Run(tc.address, func(t *testing.T) {
			t.Parallel()
			reg := fixture()
			actual, err := presets.NewResolver(reg).Resolve(t.Context(), uuid.New(), tc.address, nil)
			if tc.reason != "" {
				require.Error(t, err)
				reason, _ := errs.ReasonOf(err)
				require.Equal(t, tc.reason, reason)

				return
			}

			require.NoError(t, err)
			require.Equal(t, tc.want, actual.Test)
		})
	}
}

func TestMajorTracksLatestWithoutFallback(t *testing.T) {
	t.Parallel()
	reg := fixture()
	ver := "0.3.0"
	reg.versions = append(reg.versions, packages.VersionSummary{Version: ver})
	broken := reg.releases["0.2.0"]
	broken.Version, broken.Tests = ver, nil
	reg.releases[ver] = broken

	_, err := presets.NewResolver(reg).Resolve(t.Context(), uuid.New(), "stroppy/demo@v0/bench", nil)
	require.Error(t, err)
	reason, _ := errs.ReasonOf(err)
	require.Equal(t, "test_not_found", reason)
}

// A check bakes a copy: the form's resolve step fills the defaults in and
// turns a duration into its canonical value, and what a tenant gave is what
// its preset keeps.
func TestResolveLeavesTheInputsAsGiven(t *testing.T) {
	t.Parallel()

	form, err := schemapb.NewSchema(&schemapb.SchemaIdentity{Name: "input", Version: "1"}).
		Fields(
			schemapb.Duration(schemapb.FieldName("warmup")).Default(5*time.Minute),
			schemapb.Int64(schemapb.FieldName("warehouses")).Default(1000),
		).Build()
	require.NoError(t, err)

	raw, err := protojson.Marshal(form)
	require.NoError(t, err)

	reg := fixture()
	release := reg.releases["0.2.0"]
	release.Tests = []*abi.TestManifest{{
		Key: "bench", Schema: raw,
		Inputs: []abi.InputM{{Key: "warmup"}, {Key: "warehouses"}},
	}}
	reg.releases["0.2.0"] = release

	inputs := map[string]any{"warmup": "1m", "warehouses": json.Number("10")}
	resolved, err := presets.NewResolver(reg).Resolve(t.Context(), uuid.New(), "stroppy/demo@v0/bench", inputs)
	require.NoError(t, err)
	require.Equal(t, "bench", resolved.Manifest.Key)
	require.Equal(t, map[string]any{"warmup": "1m", "warehouses": json.Number("10")}, inputs)
}

// A list of objects is one input: the copy a check bakes reaches its
// items too, or a tenant's nested values take the defaults and the
// canonical form of a bake, and no longer pass their own form.
func TestResolveLeavesNestedInputsAsGiven(t *testing.T) {
	t.Parallel()

	run := schemapb.Object(schemapb.FieldName("run"),
		schemapb.Str(schemapb.FieldName("name")).Default("main"),
		schemapb.Str(schemapb.FieldName("executor")).Default("constant-vus"),
		schemapb.Duration(schemapb.FieldName("query_timeout")).Default(time.Duration(0)),
	)
	form, err := schemapb.NewSchema(&schemapb.SchemaIdentity{Name: "input", Version: "1"}).
		Fields(schemapb.List(schemapb.FieldName("runs"), run)).Build()
	require.NoError(t, err)

	raw, err := protojson.Marshal(form)
	require.NoError(t, err)

	reg := fixture()
	release := reg.releases["0.2.0"]
	release.Tests = []*abi.TestManifest{{Key: "bench", Schema: raw, Inputs: []abi.InputM{{Key: "runs"}}}}
	reg.releases["0.2.0"] = release

	given := []any{
		map[string]any{"name": "first", "query_timeout": "30s"},
		map[string]any{"name": "second"}, // its duration stays the form's default
	}
	inputs := map[string]any{"runs": given}
	_, err = presets.NewResolver(reg).Resolve(t.Context(), uuid.New(), "stroppy/demo@v0/bench", inputs)
	require.NoError(t, err)

	// The same values pass again: nothing of the first check stayed in them.
	_, err = presets.NewResolver(reg).Resolve(t.Context(), uuid.New(), "stroppy/demo@v0/bench", inputs)
	require.NoError(t, err)
	require.Equal(t, []any{
		map[string]any{"name": "first", "query_timeout": "30s"},
		map[string]any{"name": "second"},
	}, inputs["runs"])
}

func TestUnknownInput(t *testing.T) {
	t.Parallel()

	_, err := presets.NewResolver(fixture()).Resolve(t.Context(), uuid.New(), "stroppy/demo@v0/bench", map[string]any{"unknown": 1})
	require.Error(t, err)
	reason, _ := errs.ReasonOf(err)
	require.Equal(t, "preset_inputs_invalid", reason)
}

func fixture() registry {
	reg := registry{
		versions: []packages.VersionSummary{
			{Version: "0.1.0"},
			{Version: "0.4.0", Yanked: true},
			{Version: "0.2.0"},
			{Version: "0.5.0-rc.1", Prerelease: true},
			{Version: "1.0.0-rc.1", Prerelease: true},
		},
		releases: make(map[string]packages.Release),
	}
	for _, v := range reg.versions {
		release := packages.Release{
			Owner: "stroppy", Name: "demo", Version: v.Version, ClosureSHA256: "closure",
			Tests: []*abi.TestManifest{{Key: "bench", Schema: []byte(`{"id":{"name":"input","version":"1"}}`)}},
		}
		if v.Yanked {
			release.YankedAt = &v.CreatedAt
		}

		reg.releases[v.Version] = release
	}

	return reg
}

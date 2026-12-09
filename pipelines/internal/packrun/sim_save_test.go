package packrun

import (
	"encoding/json"
	"testing"

	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/graphene-ci/pipeline/pkg/ref"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A saved dict reaches the run's result as canonical JSON under its key,
// with the sha256 of exactly those bytes: the wire a reader checks.
func TestSimulatedPackRunSavesCanonicalJSON(t *testing.T) {
	t.Parallel()

	body := `    ctx.sleep(seconds(0), step = s_run)
    ctx.save(report, {"ok": True, "none": None, "rows": [1, 2.5, "x"]})`
	closure := packOf(t, "0.1.0", body, defaultStep)
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})
	s.w.Stand("tpcc-lab")

	result, werr := s.execute(t, simInput(digest, "0.1.0"), nil)
	require.NoError(t, werr)
	require.Len(t, result.Files, 1)

	content := `{"none":null,"ok":true,"rows":[1,2.5,"x"]}`
	require.Equal(t, "report", result.Files[0].Key)
	require.Equal(t, fileDigest(content), result.Files[0].SHA256)
	require.Equal(t, int64(len(content)), result.Files[0].Size)
}

// The saved file outlives the run: its record goes to the stand for the
// artifact retention, keeps the run as the one that saved it in its spec,
// and holds the exact bytes the result's digest names.
func TestSimulatedPackRunKeepsSavedFile(t *testing.T) {
	t.Parallel()

	body := `    ctx.sleep(seconds(0), step = s_run)
    ctx.save(report, {"ok": True})`
	closure := packOf(t, "0.1.0", body, defaultStep)
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})
	_, werr := s.execute(t, simInput(digest, "0.1.0"), nil)
	require.NoError(t, werr)

	res, ok := s.w.Resource("artifact/file-report")
	require.True(t, ok, "the saved file is a record of Graphene")
	require.Equal(t, ref.OwnerRef("stand/"+PipelineID), res.Owner, "handed to the stand")
	require.True(t, s.w.Env.Now().Add(spec.ArtifactRetention).Equal(res.KeepUntil), "kept for the artifact retention: %v", res.KeepUntil)
	var origin struct {
		Owner string `json:"owner"`
	}
	require.NoError(t, json.Unmarshal(res.Spec, &origin))
	// The test environment runs the workflow as run/test-<pipeline>; in
	// Graphene the workflow is the run itself, run/<id>.
	require.Equal(t, "run/test-"+PipelineID, origin.Owner, "the spec names the run that saved it")
	var state pipeline.ArtifactState
	require.NoError(t, json.Unmarshal(res.State, &state))
	data, ok := s.w.Blob(state.Blob)
	require.True(t, ok, "the bytes are in the blob store")
	require.JSONEq(t, `{"ok":true}`, string(data))
}

package packrun

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/graphene-ci/pipeline/pkg/ref"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"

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

// A saved file's record is the run's own. Graphene names a record once per
// namespace: a name without the run made every run of a pipeline declare
// the same record, the next one attaching to the one before it and losing
// its report (121 runs of the cloud without an artifact, 2026-12-11).
func TestSimulatedPackRunNamesSavedFileAfterItsRun(t *testing.T) {
	t.Parallel()

	body := `    ctx.sleep(seconds(0), step = s_run)
    ctx.save(report, {"ok": True})`
	closure := packOf(t, "0.1.0", body, defaultStep)
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})
	in := simInput(digest, "0.1.0")
	in.RunID = "9f3c1a7e-5b2d-4e6f-8a0b-1c2d3e4f5a6b"
	result, werr := s.execute(t, in, nil)
	require.NoError(t, werr)

	require.Equal(t, "9f3c1a7e-5b2d-4e6f-8a0b-1c2d3e4f5a6b-file-report", result.Files[0].Name)
	_, own := s.w.Resource(ref.OwnerRef("artifact/" + result.Files[0].Name))
	require.True(t, own, "the record carries the run's id")
	_, shared := s.w.Resource("artifact/file-report")
	require.False(t, shared, "no record is shared by every run of the pipeline")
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
	in := simInput(digest, "0.1.0")
	_, werr := s.execute(t, in, nil)
	require.NoError(t, werr)

	res, ok := s.w.Resource(ref.OwnerRef("artifact/" + spec.ArtifactName(in.RunID, "report")))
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

// A saved file is the run's, not the step's: its upload is still going when
// run() returns. Under the workload's own context the upload was cancelled the
// moment the step ended, and the report never reached the stand: on the cloud
// every run's log said "saved file upload failed: canceled" and no run had an
// artifact. The upload here takes longer than the step.
func TestSimulatedPackRunKeepsFileUploadedAfterTheStep(t *testing.T) {
	t.Parallel()

	body := `    ctx.sleep(seconds(0), step = s_run)
    ctx.save(report, {"ok": True})`
	closure := packOf(t, "0.1.0", body, defaultStep)
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})
	pipelinetest.Handle1(s.w, "graphene.blob.upload-bytes", func(ctx workflow.Context, data []byte) (ref.BlobRef, error) {
		if err := workflow.Sleep(ctx, 30*time.Second); err != nil {
			return ref.BlobRef{}, err
		}

		return s.w.PutBlob(data), nil
	})
	in := simInput(digest, "0.1.0")
	_, werr := s.execute(t, in, nil)
	require.NoError(t, werr)

	res, ok := s.w.Resource(ref.OwnerRef("artifact/" + spec.ArtifactName(in.RunID, "report")))
	require.True(t, ok, "the saved file is a record of Graphene")
	require.Equal(t, ref.OwnerRef("stand/"+PipelineID), res.Owner, "handed to the stand: its upload is not canceled with the step")
	var state pipeline.ArtifactState
	require.NoError(t, json.Unmarshal(res.State, &state))
	data, ok := s.w.Blob(state.Blob)
	require.True(t, ok, "the bytes are in the blob store")
	require.JSONEq(t, `{"ok":true}`, string(data))
}

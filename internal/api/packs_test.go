package api

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// A surface a test leaves at a default that is no page (the metrics tab) is
// absent from the contract's manifest, not an empty widget.
func TestPackTestManifestSkipsASurfaceWithoutAWidget(t *testing.T) {
	t.Parallel()
	manifest := &abi.TestManifest{Key: "t", Pages: map[string]*abi.Widget{
		abi.SurfaceResults: {Kind: "section", Key: "results"},
		abi.SurfaceMetrics: nil,
	}}

	out := packTestManifestOf(manifest)

	require.Equal(t, "section", out.Pages[abi.SurfaceResults].Kind)
	require.NotContains(t, out.Pages, abi.SurfaceMetrics)
}

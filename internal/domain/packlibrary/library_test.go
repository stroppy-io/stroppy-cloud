package packlibrary

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// A cell refused at its launch carries why: the reason, and the refusals
// the package declared with what they name. The platform's own failure is
// not the launch's and comes back.
func TestRefuseCell(t *testing.T) {
	t.Parallel()

	declared := errs.Invalid("test refused the bound stand").Because("pack_start_refused")
	declared.Refusals = []errs.Refusal{
		{Key: "memtx_too_small", Params: map[string]string{"need_gb": "100", "have_gb": "8"}},
		{Key: "ineligible_scale", Field: "scale_factor"},
	}

	var refused Cell
	require.NoError(t, refuseCell(&refused, declared))
	require.Equal(t, "pack_start_refused", refused.Refusal)
	require.Equal(t, []spec.Refusal{
		{Key: "memtx_too_small", Params: map[string]string{"need_gb": "100", "have_gb": "8"}},
		{Key: "ineligible_scale", Field: "scale_factor"},
	}, refused.Refusals)

	// A failure of its own kind without a reason is named by its code.
	var coded Cell
	require.NoError(t, refuseCell(&coded, errs.Conflict("the stand is busy")))
	require.Equal(t, "conflict", coded.Refusal)
	require.Empty(t, coded.Refusals)

	var broken Cell
	require.Error(t, refuseCell(&broken, errors.New("registry down")))
	require.Empty(t, broken.Refusal, "a failure of the platform refuses no cell")
}

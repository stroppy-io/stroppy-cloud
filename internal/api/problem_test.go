package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/go-faster/jx"
	"github.com/stretchr/testify/require"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// A reason the contract does not know is a technical failure with a body,
// never the empty 200 an unvalidatable problem would produce.
func TestNewErrorRefusesAnUnknownReason(t *testing.T) {
	t.Parallel()

	h := &Handler{}
	h.deps.Log = xlog.NewConsole(xlog.WithWriter(io.Discard))
	ctx := context.Background()

	unknown := errs.NotFound("closure").Because("no_such_reason")
	problem := h.NewError(ctx, unknown)
	require.Equal(t, http.StatusInternalServerError, problem.StatusCode)
	require.NoError(t, problem.Validate(), "the encoder writes only what validates")
	require.Equal(t, "internal", problem.Response.Code)
	require.False(t, problem.Response.Reason.IsSet(), "the unknown reason does not travel")
	require.False(t, problem.Response.Detail.IsSet(), "a technical failure is bare")

	var body bytes.Buffer

	encoder := jx.GetEncoder()
	defer jx.PutEncoder(encoder)

	problem.Response.Encode(encoder)
	_, _ = body.Write(encoder.Bytes())
	require.Contains(t, body.String(), `"code":"internal"`)

	// A reason the contract knows keeps its own problem.
	known := h.NewError(ctx, errs.NotFound("closure").Because("closure_not_found"))
	require.Equal(t, http.StatusNotFound, known.StatusCode)
	require.Equal(t, oas.ErrorReason("closure_not_found"), known.Response.Reason.Value)
	require.NoError(t, known.Validate())
}

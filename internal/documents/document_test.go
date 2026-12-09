package documents_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/documents"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
)

func TestPortableDocument(t *testing.T) {
	t.Parallel()

	d := documents.Document{APIVersion: documents.APIVersion, Kind: "Preset", Metadata: documents.Metadata{Name: "check"}, Spec: json.RawMessage(`{"test":"demo/x@0.1.0/check"}`)}
	require.NoError(t, d.Validate("Preset"))
	reason, _ := errs.ReasonOf(d.Validate("Matrix"))
	require.Equal(t, "document_kind", reason)
}

func TestDiffUsesStableFieldOrder(t *testing.T) {
	t.Parallel()

	changes, err := documents.Diff(json.RawMessage(`{"inputs":{"workers":2,"old":true}}`), json.RawMessage(`{"inputs":{"workers":4,"new":false}}`))
	require.NoError(t, err)
	require.Equal(t, []documents.Change{
		{Path: "inputs.new", Op: "add", B: json.RawMessage(`false`)},
		{Path: "inputs.old", Op: "remove", A: json.RawMessage(`true`)},
		{Path: "inputs.workers", Op: "replace", A: json.RawMessage(`2`), B: json.RawMessage(`4`)},
	}, changes)
}

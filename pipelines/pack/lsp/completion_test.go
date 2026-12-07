package lsp

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

// labels are the completion items' labels.
func labels(items []CompletionItem) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Label)
	}

	return out
}

// item finds a completion by label.
func item(t *testing.T, items []CompletionItem, label string) CompletionItem {
	t.Helper()

	for _, candidate := range items {
		if candidate.Label == label {
			return candidate
		}
	}

	require.Fail(t, "no completion", label)

	return CompletionItem{}
}

// Inside an ABI call: the keyword parameters not yet given, with their
// type, default and documentation; the given ones are left out.
func TestCompleteCallKeywords(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	// efficiency = measure("efficiency", unit = "percent", better = ...) on
	// line 42 leaves series, result and by open; the cursor is on unit's value.
	items := ws.Complete("tpcc.star", find(t, texts, "tpcc.star", "percent", 42))
	require.NotEmpty(t, items)

	require.Contains(t, labels(items), "result=", "%v", labels(items))
	result := item(t, items, "result=")
	require.Contains(t, result.Detail, "result: aggregate | None = None")
	require.Contains(t, result.Doc, "Result over a step window")
	require.NotContains(t, labels(items), "unit=")
	require.NotContains(t, labels(items), "key=")
}

// After a dot on an ABI record: the record's builtins.
func TestCompleteRecordMembers(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	// `input.int("warehouses"...)` on line 17: the cursor on `int`.
	items := ws.Complete("tpcc.star", find(t, texts, "tpcc.star", "int", 17))
	require.Contains(t, labels(items), "duration")
	require.Contains(t, labels(items), "choice")
	require.NotContains(t, labels(items), "step")
}

// After a dot on a dependency record: the dependency's top-level names.
func TestCompleteDependencyMembers(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	// STROPPY = stroppy.release(...) at line 11: the cursor on the member
	// names the fields of the std record.
	at := find(t, texts, "tpcc.star", "release", 11)
	items := ws.Complete("tpcc.star", at)
	require.Contains(t, labels(items), "release")
	require.Contains(t, labels(items), "args")
}

// After `i.`: the test's own input keys.
func TestCompleteInputs(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	// `i.duration` on line 25 (the lambda): the inputs of the file.
	at := find(t, texts, "tpcc.star", "duration", 25)
	items := ws.Complete("tpcc.star", at)
	require.Contains(t, labels(items), "warehouses")
	require.NotContains(t, labels(items), "s_measure")
}

// Signature help inside a builtin call names the builtin and the active
// parameter.
func TestSignatureHelp(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	sig, ok := ws.SignatureHelp("tpcc.star", find(t, texts, "tpcc.star", "measure", 25))
	require.True(t, ok)
	require.Equal(t, "step", sig.Builtin.Name)
	require.Equal(t, 0, sig.Active)
}

// Inlay hints: the defaults of the omitted optional parameters of every
// ABI call in the file, placed before the call's closing parenthesis.
func TestInlays(t *testing.T) {
	t.Parallel()
	ws, _ := fixture(t, "stroppy/postgres-tpcc")

	inlays := ws.Inlays("tpcc.star")
	// efficiency's measure(...) leaves series, result and by open.
	require.Contains(t, itemsText(inlays), "series = None, ")
	require.Contains(t, itemsText(inlays), "by = [], ")
}

func itemsText(inlays []Inlay) []string {
	out := make([]string, 0, len(inlays))
	for _, inlay := range inlays {
		out = append(out, inlay.Text)
	}

	return out
}

// Inlay hints on the wire: every hint of a call is padded on both sides,
// so each reads as its own chip, and only the last of a call drops the
// separator the real argument would carry.
func TestInlayHintsOnTheWire(t *testing.T) {
	t.Parallel()
	ws, _ := fixture(t, "stroppy/postgres-tpcc")
	session := &Session{ws: ws, Root: "/p"}

	hints, err := session.InlayHint(context.Background(), &protocol.InlayHintParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/tpcc.star")},
	})
	require.NoError(t, err)

	byPos := map[protocol.Position][]string{}

	for _, hint := range hints {
		if hint.Kind != protocol.InlayHintKindParameter {
			continue
		}

		require.NotNil(t, hint.PaddingLeft)
		require.NotNil(t, hint.PaddingRight)
		require.True(t, *hint.PaddingLeft)
		require.True(t, *hint.PaddingRight)

		label, isString := hint.Label.(protocol.String)
		require.True(t, isString)
		byPos[hint.Position] = append(byPos[hint.Position], string(label))
	}

	require.NotEmpty(t, byPos)

	for at, group := range byPos {
		for i, label := range group {
			require.Equal(t, i < len(group)-1, strings.HasSuffix(label, ", "), "%q at %v", label, at)
		}
	}
}

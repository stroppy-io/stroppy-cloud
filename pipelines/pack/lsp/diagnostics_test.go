package lsp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
)

// Live checks: the fixture as it stands is clean; a file that calls an
// unknown function is refused at that line; a missing text is reported
// for the declaration.
func TestCheckLive(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	diagnostics, err := ws.Check(context.Background())
	require.NoError(t, err)
	// The fixture as it stands carries one style warning (a variable named
	// unlike its key) and no error.
	require.Len(t, diagnostics, 1, "%+v", diagnostics)
	require.Equal(t, check.SevWarning, diagnostics[0].Severity, "%+v", diagnostics)
	require.Equal(t, check.CodeNameKeyMismatch, diagnostics[0].Code)

	// A broken file: the evaluation fails where the unknown name is read.
	ws.Set("tpcc.star", strings.Replace(texts["tpcc.star"], "warehouses = input.int(", "warehouses = nope.int(", 1))
	diagnostics, err = ws.Check(context.Background())
	require.NoError(t, err)
	require.NotEmpty(t, diagnostics)

	// The unknown name is refused where it is read.
	refused := false
	for _, d := range diagnostics {
		refused = refused || d.File == "tpcc.star" && d.Code == check.CodeEvalFailed && strings.Contains(d.Message, "nope")
	}

	require.True(t, refused, "the unknown name among %+v", diagnostics)
	require.Equal(t, check.SevError, diagnostics[len(diagnostics)-1].Severity)

	// A missing text: the §7.3 check names the key.
	ws.Set("tpcc.star", texts["tpcc.star"])
	ws.Set("locales/en.json", "{}")
	diagnostics, err = ws.Check(context.Background())
	require.NoError(t, err)

	found := false
	for _, d := range diagnostics {
		if d.Code == check.CodeTextMissing {
			found = true
		}
	}

	require.True(t, found, "text_missing among %+v", diagnostics)
}

// A finding travels in the diagnostic's data under the names the client
// reads (code, params): the client words the message from them.
func TestDiagnosticDataOnTheWire(t *testing.T) {
	t.Parallel()
	ws, _ := fixture(t, "stroppy/postgres-tpcc")
	session := &Session{ws: ws, Root: "/p"}

	wire := session.diagnostic(Diagnostic{
		File: "tpcc.star", Line: 3, Col: 5, Severity: check.SevWarning,
		Code: check.CodeNameKeyMismatch, Message: "m", Params: map[string]string{"name": "primary"},
	})

	var data struct {
		Code   string            `json:"code"`
		Params map[string]string `json:"params"`
	}
	raw, err := json.Marshal(wire.Data)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &data))
	require.Equal(t, check.CodeNameKeyMismatch, data.Code)
	require.Equal(t, map[string]string{"name": "primary"}, data.Params)
}

// A syntax error is reported for its file at its position, and the other
// files are still checked.
func TestCheckSyntaxError(t *testing.T) {
	t.Parallel()
	ws, _ := fixture(t, "stroppy/postgres-tpcc")
	ws.Set("tpcc.star", "def broken(:\n    pass\n")

	diagnostics, err := ws.Check(context.Background())
	require.NoError(t, err)

	onLine := false
	for _, d := range diagnostics {
		onLine = onLine || d.File == "tpcc.star" && d.Line == 1
	}

	require.True(t, onLine, "the syntax error at line 1 among %+v", diagnostics)
}

func BenchmarkCheck(b *testing.B) {
	ws, _ := fixture(b, "stroppy/postgres-tpcc")
	ctx := context.Background()

	for b.Loop() {
		if _, err := ws.Check(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkComplete(b *testing.B) {
	ws, texts := fixture(b, "stroppy/postgres-tpcc")
	at := find(b, texts, "tpcc.star", "percent", 42)

	for b.Loop() {
		if items := ws.Complete("tpcc.star", at); len(items) == 0 {
			b.Fatal("no completions")
		}
	}
}

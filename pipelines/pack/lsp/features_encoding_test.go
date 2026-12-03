package lsp

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The negotiated encoding governs every position of a session. The use of
// `value` sits after Cyrillic and an emoji on its line, so its character
// differs per encoding: hover, definition and rename must land on it under
// each, and under the no-offer default.
func TestPositionsUnderEachEncoding(t *testing.T) {
	t.Parallel()

	const text = "def value():\n    pass\ninput.int(\"тест🚀\", value)\n"
	// Line 3: `input.int("тест🚀", value)` — `value` is rune 20 (1-based):
	// 11 ASCII + 4 Cyrillic + the emoji + `", ` (3).
	cases := []struct {
		name    string
		offered []protocol.PositionEncodingKind
		want    protocol.PositionEncodingKind
		char    uint32
	}{
		{name: "no offer", offered: nil, want: protocol.PositionEncodingKindUTF16, char: 20},
		{name: "utf-16", offered: []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16}, want: protocol.PositionEncodingKindUTF16, char: 20},
		{name: "utf-32", offered: []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF32}, want: protocol.PositionEncodingKindUTF32, char: 19},
		{name: "utf-8", offered: []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16, protocol.PositionEncodingKindUTF8}, want: protocol.PositionEncodingKindUTF8, char: 26},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			mod, err := version.ParseModule("a/b@v0")
			require.NoError(t, err)

			ws := Open(NewABI(), mod, host.Closure{}, map[string]string{"enc.star": text})
			session := &Session{ws: ws, Root: "/p", encoding: negotiateEncoding(c.offered)}

			result, err := session.Initialize(context.Background(), &protocol.InitializeParams{
				Capabilities: protocol.ClientCapabilities{
					General: &protocol.GeneralClientCapabilities{PositionEncodings: c.offered},
				},
			})
			require.NoError(t, err)
			require.Equal(t, c.want, result.Capabilities.PositionEncoding)

			document := protocol.TextDocumentIdentifier{URI: uri.File("/p/enc.star")}
			at := func(line, character uint32) protocol.TextDocumentPositionParams {
				return protocol.TextDocumentPositionParams{
					TextDocument: document,
					Position:     protocol.Position{Line: line, Character: character},
				}
			}
			ctx := context.Background()

			hover, err := session.Hover(ctx, &protocol.HoverParams{TextDocumentPositionParams: at(2, c.char)})
			require.NoError(t, err)
			require.NotNil(t, hover, "hover on the use")
			require.NotNil(t, hover.Range)
			require.Equal(t, uint32(2), hover.Range.Start.Line)
			require.Equal(t, c.char, hover.Range.Start.Character)
			require.Equal(t, c.char+5, hover.Range.End.Character)

			definition, err := session.Definition(ctx, &protocol.DefinitionParams{
				TextDocumentPositionParams: at(2, c.char),
			})
			require.NoError(t, err)
			locations, ok := definition.(LocationSlice)
			require.True(t, ok, "a location list, got %T", definition)
			require.Len(t, locations, 1)
			require.Equal(t, uint32(0), locations[0].Range.Start.Line)
			require.Equal(t, uint32(4), locations[0].Range.Start.Character)
			// A definition's range is one character wide (the server's
			// convention for a jump target): the `v` of `value`.
			require.Equal(t, uint32(5), locations[0].Range.End.Character)

			// A rename starts at the definition (the server's rule); its edits
			// reach the use after the emoji on line 3.
			renamed, err := session.Rename(ctx, &protocol.RenameParams{
				TextDocumentPositionParams: at(0, 4), NewName: "renamed",
			})
			require.NoError(t, err)
			require.NotNil(t, renamed)
			edits := renamed.Changes[uri.File("/p/enc.star")]
			require.Len(t, edits, 2)
			byLine := map[uint32]protocol.TextEdit{}
			for _, edit := range edits {
				byLine[edit.Range.Start.Line] = edit
			}

			require.Equal(t, uint32(4), byLine[0].Range.Start.Character)
			require.Equal(t, uint32(9), byLine[0].Range.End.Character)
			require.Equal(t, c.char, byLine[2].Range.Start.Character, "the use after the emoji")
			require.Equal(t, c.char+5, byLine[2].Range.End.Character)
			require.Equal(t, "renamed", byLine[2].NewText)
		})
	}
}

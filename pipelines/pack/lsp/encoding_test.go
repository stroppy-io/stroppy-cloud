package lsp

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.lsp.dev/protocol"
)

// The server picks UTF-8, then UTF-32, then UTF-16 among the encodings the
// client offers; nothing offered is the protocol's default, UTF-16.
func TestNegotiateEncoding(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		offered []protocol.PositionEncodingKind
		want    protocol.PositionEncodingKind
	}{
		{name: "nothing offered", offered: nil, want: protocol.PositionEncodingKindUTF16},
		{name: "utf-16 only", offered: []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16}, want: protocol.PositionEncodingKindUTF16},
		{name: "utf-8 preferred over utf-16", offered: []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16, protocol.PositionEncodingKindUTF8}, want: protocol.PositionEncodingKindUTF8},
		{name: "utf-32 over utf-16", offered: []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF32, protocol.PositionEncodingKindUTF16}, want: protocol.PositionEncodingKindUTF32},
		{name: "utf-8 first even when offered last", offered: []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF32, protocol.PositionEncodingKindUTF16, protocol.PositionEncodingKindUTF8}, want: protocol.PositionEncodingKindUTF8},
		{name: "an unknown kind is ignored", offered: []protocol.PositionEncodingKind{"utf-7"}, want: protocol.PositionEncodingKindUTF16},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, c.want, negotiateEncoding(c.offered).Kind())
		})
	}
}

// The parser's columns are runes; the wire character counts the negotiated
// encoding's units. On a line with Cyrillic and an emoji the three differ:
// `тест 🚀 x` — `x` is rune 8; the emoji is rune 6.
func TestEncodingOffsets(t *testing.T) {
	t.Parallel()

	line := "тест 🚀 x"
	// units: т е с т (4) space (1) 🚀 (2 / 4 / 1) space (1) x (1)
	cases := []struct {
		kind     protocol.PositionEncodingKind
		emoji    int32 // the emoji's offset (rune 6)
		x        int32 // `x`'s offset (rune 8)
		width    int32 // the whole line
		secondOf int32 // the unit inside the emoji's width, when it has one
	}{
		{kind: protocol.PositionEncodingKindUTF16, emoji: 5, x: 8, width: 9, secondOf: 6},
		{kind: protocol.PositionEncodingKindUTF8, emoji: 9, x: 14, width: 15, secondOf: 10},
		{kind: protocol.PositionEncodingKindUTF32, emoji: 5, x: 7, width: 8, secondOf: 0},
	}

	for _, c := range cases {
		t.Run(string(c.kind), func(t *testing.T) {
			t.Parallel()

			e := encoding{kind: c.kind}
			require.Equal(t, c.kind, e.Kind())
			require.Equal(t, int32(0), e.offset(line, 1), "the line start")
			require.Equal(t, c.emoji, e.offset(line, 6), "the emoji")
			require.Equal(t, c.x, e.offset(line, 8), "x")
			require.Equal(t, c.width, e.offset(line, 40), "past the end: the line's width")

			require.Equal(t, int32(1), e.column(line, 0))
			require.Equal(t, int32(6), e.column(line, c.emoji), "the emoji's own column")
			require.Equal(t, int32(8), e.column(line, c.x))
			require.Equal(t, int32(9), e.column(line, c.width), "the line's end: past the last rune")
			if c.secondOf != 0 {
				require.Equal(t, int32(6), e.column(line, c.secondOf), "a unit inside the emoji: its own column")
			}

			// Round trips over every rune of the line.
			for col := int32(1); col <= 9; col++ {
				require.Equal(t, col, e.column(line, e.offset(line, col)), "column %d", col)
			}
		})
	}

	t.Run("the zero value is UTF-16", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, protocol.PositionEncodingKindUTF16, encoding{}.Kind())
		require.Equal(t, (encoding{kind: protocol.PositionEncodingKindUTF16}).offset(line, 8), encoding{}.offset(line, 8))
	})
}

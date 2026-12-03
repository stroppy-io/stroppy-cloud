package lsp

import (
	"unicode/utf8"

	"go.lsp.dev/protocol"
)

// encoding is the position encoding a session negotiated (LSP 3.17
// `general.positionEncodings`): what a protocol position's character
// counts on a line. The parser counts runes (its Position.Col is 1-based,
// runes); every wire position goes through offset and column here — the
// one place the two meet.
type encoding struct {
	kind protocol.PositionEncodingKind
}

// negotiateEncoding picks the server's preference among the encodings the
// client offers — UTF-8, then UTF-32, then UTF-16 — and UTF-16 for a client
// that offers nothing (the protocol's default).
func negotiateEncoding(offered []protocol.PositionEncodingKind) encoding {
	for _, preferred := range [...]protocol.PositionEncodingKind{
		protocol.PositionEncodingKindUTF8,
		protocol.PositionEncodingKindUTF32,
		protocol.PositionEncodingKindUTF16,
	} {
		for _, kind := range offered {
			if kind == preferred {
				return encoding{kind: kind}
			}
		}
	}

	return encoding{}
}

// wireFields is how many numbers encode one semantic token on the wire: the
// line delta, the start delta, the length, the type, the modifiers.
const wireFields = 5

// Kind is the encoding to advertise: UTF-16 when nothing was negotiated.
func (e encoding) Kind() protocol.PositionEncodingKind {
	if e.kind == "" {
		return protocol.PositionEncodingKindUTF16
	}

	return e.kind
}

// offset is the wire character of a parser column on a line; a column past
// the line is the line's end.
func (e encoding) offset(line string, col int32) int32 {
	if col <= 1 {
		return 0
	}

	var offset, runes int32

	for _, char := range line {
		if runes >= col-1 {
			break
		}

		runes++
		offset += e.width(char)
	}

	return offset
}

// column is the parser column (1-based, runes) of a wire character on a
// line; a character inside a wider unit (an emoji's second UTF-16 unit, the
// middle of a UTF-8 sequence) lands on the unit's own column.
func (e encoding) column(line string, character int32) int32 {
	if character <= 0 {
		return 1
	}

	var seen, runes int32

	for _, char := range line {
		width := e.width(char)

		if seen+width > character {
			break
		}

		seen += width
		runes++
	}

	return runes + 1
}

// width is a rune's size in the encoding's units (an invalid rune counts as
// one).
func (e encoding) width(char rune) int32 {
	switch e.Kind() {
	case protocol.PositionEncodingKindUTF8:
		return max(clamp32(utf8.RuneLen(char)), 1)
	case protocol.PositionEncodingKindUTF32:
		return 1
	default:
		return runeUnits(char)
	}
}

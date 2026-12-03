package lsp

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/syntax"
)

// The parser counts runes (its Position.Col is a 1-based rune column —
// pinned below against the real parser), the protocol UTF-16 units: a
// Cyrillic letter is one of each, an emoji two units.
func TestPositionEncodings(t *testing.T) {
	t.Parallel()

	line := "x = \"привет\"  # 😀"
	// units: 5 ASCII + 6 Cyrillic + 1 quote + 2 spaces + 1 `#` + 1 space = 16, then the emoji's 2.
	require.Equal(t, 18, utf16Units(line))
	require.Equal(t, int32(0), runeToUTF16(line, 1))   // line start
	require.Equal(t, int32(0), runeToUTF16(line, 0))   // before the line: its start
	require.Equal(t, int32(5), runeToUTF16(line, 6))   // after `x = "`
	require.Equal(t, int32(11), runeToUTF16(line, 12)) // after `привет`
	require.Equal(t, int32(15), runeToUTF16(line, 16)) // `#`
	require.Equal(t, int32(16), runeToUTF16(line, 17)) // before the emoji
	require.Equal(t, int32(18), runeToUTF16(line, 18)) // past the emoji
	require.Equal(t, int32(18), runeToUTF16(line, 40)) // past the end: the end

	require.Equal(t, int32(1), utf16ToRune(line, 0))
	require.Equal(t, int32(6), utf16ToRune(line, 5))
	require.Equal(t, int32(12), utf16ToRune(line, 11)) // after `привет`
	require.Equal(t, int32(16), utf16ToRune(line, 15)) // `#`
	require.Equal(t, int32(17), utf16ToRune(line, 16)) // before the emoji
	require.Equal(t, int32(17), utf16ToRune(line, 17)) // inside the pair: before it
	require.Equal(t, int32(18), utf16ToRune(line, 18)) // after the emoji
}

// The parser's columns are runes: the conversion above rests on it.
func TestParserCountsRunes(t *testing.T) {
	t.Parallel()

	source := "x = \"привет\"  # 😀\n"
	file, err := (&syntax.FileOptions{}).Parse("x.star", strings.NewReader(source), 0)
	require.NoError(t, err)

	var literal *syntax.Literal
	syntax.Walk(file, func(node syntax.Node) bool {
		if found, ok := node.(*syntax.Literal); ok && literal == nil {
			literal = found
		}

		return true
	})
	require.NotNil(t, literal)

	start, end := literal.Span()
	require.Equal(t, int32(5), start.Col) // the opening quote: rune 5
	require.Equal(t, int32(13), end.Col)  // after the closing quote: rune 13 (bytes would be 19)
	require.Equal(t, int32(12), runeToUTF16(strings.TrimSuffix(source, "\n"), end.Col))
	require.Equal(t, int32(13), utf16ToRune(strings.TrimSuffix(source, "\n"), 12))
}

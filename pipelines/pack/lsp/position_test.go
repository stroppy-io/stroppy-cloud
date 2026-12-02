package lsp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The parser counts UTF-8 bytes, the protocol UTF-16 units: a Cyrillic
// letter is two bytes and one unit, an emoji is four bytes and two units.
func TestPositionEncodings(t *testing.T) {
	t.Parallel()

	line := "x = \"привет\"  # 😀"

	// units: 5 ASCII + 5 Cyrillic + 1 + 2 + 1 + 1 = 16, then the emoji's 2.
	require.Equal(t, 18, utf16Units(line))
	require.Equal(t, int32(1), byteToUTF16(line, 0))
	require.Equal(t, int32(6), byteToUTF16(line, 5))   // after `x = "`
	require.Equal(t, int32(6), byteToUTF16(line, 6))   // inside `п`: its own unit
	require.Equal(t, int32(11), byteToUTF16(line, 15)) // inside `т`: its own unit
	require.Equal(t, int32(12), byteToUTF16(line, 17)) // after `привет`
	require.Equal(t, int32(15), byteToUTF16(line, 20)) // `#`
	require.Equal(t, int32(17), byteToUTF16(line, 22)) // the emoji's first unit
	require.Equal(t, int32(19), byteToUTF16(line, 26)) // past the end

	require.Equal(t, int32(0), utf16ToByte(line, 0))
	require.Equal(t, int32(5), utf16ToByte(line, 5))
	require.Equal(t, int32(15), utf16ToByte(line, 10)) // after `привет`
	require.Equal(t, int32(22), utf16ToByte(line, 16)) // before the emoji
	require.Equal(t, int32(26), utf16ToByte(line, 18)) // after the emoji
}

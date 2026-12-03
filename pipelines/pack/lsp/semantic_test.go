package lsp

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Every semantic token lies inside its line. The parser's comment text
// carries the newline, and a comment token that ended one past the line
// made the editor refuse the whole token set ("end character >
// model.getLineLength"): 28 of tpcc.star's 1035 tokens, every line with a
// trailing comment.
func TestTokensEndInsideTheirLines(t *testing.T) {
	t.Parallel()

	mod, err := version.ParseModule("a/b@v0")
	require.NoError(t, err)

	text := strings.Join([]string{
		"# the first line's comment",
		`load("stroppy/std@v0/stroppy.star", "stroppy")    # image, a release`,
		"",
		"STROPPY = stroppy.release(\"6.6.0\")                 # image and command",
		"size       = input.size(\"size\", default = \"xl\")             # the machines",
		"",
		"def run(ctx):",
		"    ctx.log(\"привет\")  # a Cyrillic line",
		"",
	}, "\n")
	lines := strings.Split(text, "\n")

	ws := Open(NewABI(), mod, host.Closure{}, map[string]string{"tpcc.star": text})
	tokens := ws.Tokens("tpcc.star")
	require.NotEmpty(t, tokens)

	for _, token := range tokens {
		line := lines[token.Line-1]
		width := len(utf16.Encode([]rune(line)))

		start, end := (encoding{}).offset(line, token.Start), (encoding{}).offset(line, token.End)
		if start < 0 || end > int32(width) || start >= end {
			t.Fatalf("token %+v (units %d..%d) lies outside line %d (width %d): %q", token, start, end, token.Line, width, line)
		}
	}

	// Every comment line has its comment token, at its line's end.
	var commentLines []int32
	for _, token := range tokens {
		if token.Type == TokenComment {
			commentLines = append(commentLines, token.Line)
		}
	}
	require.ElementsMatch(t, []int32{1, 2, 4, 5, 8}, commentLines)

	// Columns count runes, the wire UTF-16 units: the comment after a
	// Cyrillic string sits where the editor sees the '#'.
	cyrillic := lines[7]
	hash := len(utf16.Encode([]rune(cyrillic[:strings.Index(cyrillic, "#")])))
	for _, token := range tokens {
		if token.Type == TokenComment && token.Line == 8 {
			require.Equal(t, int32(hash), (encoding{}).offset(cyrillic, token.Start))
		}
	}
}

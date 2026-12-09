package lsp

import (
	"context"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/require"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The wire form of the semantic tokens: the line delta is 0-based (the
// first token of line 1 lands on line 0 — it landed one line down, and a
// token at a line's end ran past the next one, which made the editor
// refuse the whole set), and every token lies inside its line.
func TestSemanticTokensOnTheWire(t *testing.T) {
	t.Parallel()

	text := strings.Join([]string{
		"# the first line's comment",
		`load("stroppy/std@v0/stroppy.star", "stroppy")    # image, a release`,
		"",
		"def run(ctx):",
		"    ctx.log(\"привет\")  # a Cyrillic line",
		"",
	}, "\n")
	lines := strings.Split(text, "\n")

	mod, err := version.ParseModule("a/b@v0")
	require.NoError(t, err)

	ws := Open(NewABI(), mod, host.Closure{}, map[string]string{"x.star": text})
	session := &Session{ws: ws, Root: "/p"}
	data := session.encode("x.star", ws.Tokens("x.star"))
	require.NotEmpty(t, data)
	require.Zero(t, len(data)%wireFields, "five numbers per token")

	var line, start int32
	seen := map[int32]bool{}

	for i := 0; i < len(data); i += wireFields {
		// The protocol's delta form: a line delta of 0 keeps the line and
		// adds the start delta to the previous start; otherwise the start
		// delta is absolute.
		line += int32(data[i])
		if data[i] != 0 {
			start = 0
		}

		start += int32(data[i+1])
		length := int32(data[i+2])
		width := int32(len(utf16.Encode([]rune(lines[line]))))
		if start < 0 || start+length > width {
			t.Fatalf("token at %d:%d+%d runs past line %d (width %d)", line, start, length, line, width)
		}

		seen[line] = true
	}

	// The comment of line 1 and the def of line 4 are on lines 0 and 3.
	require.True(t, seen[0], "line 1's tokens land on wire line 0")
	require.True(t, seen[3])
	require.False(t, seen[5], "nothing lands past the last text line")
}

// SemanticTokensRange answers in the same wire form, bounded by the range.
func TestSemanticTokensRangeOnTheWire(t *testing.T) {
	t.Parallel()

	mod, err := version.ParseModule("a/b@v0")
	require.NoError(t, err)

	ws := Open(NewABI(), mod, host.Closure{}, map[string]string{"x.star": "x = 1\ny = x\n"})
	session := &Session{ws: ws, Root: "/p"}

	result, err := session.SemanticTokensRange(context.Background(), &protocol.SemanticTokensRangeParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/p/x.star")},
		Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 1, Character: 5}},
	})
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NotEmpty(t, result.Data)
	require.Zero(t, result.Data[0], "the first token is on line 0")
}

// Decoded back to text, every token is exactly a word of the source: the
// first token of a line used to land on column 0 with its own length and
// split the identifier it sat in (it took its start from the previous
// line's last token). The sample has indented code and a Cyrillic line.
func TestSemanticTokensDecodeToTexts(t *testing.T) {
	t.Parallel()

	text := strings.Join([]string{
		"load(\"@test\", \"test\")                       # a long trailing comment",
		"warehouses = input.int(\"warehouses\", min = 1, max = 10000)",
		"",
		"def run(ctx):",
		"    ctx.sleep(seconds(0), step = s_run)",
		"    r = ctx.container(st.runner.first(), \"image\")  # изображ",
		"    ctx.log.info(\"привет\", count = 1)",
	}, "\n")
	lines := strings.Split(text, "\n")
	mod, err := version.ParseModule("a/b@v0")
	require.NoError(t, err)
	ws := Open(NewABI(), mod, host.Closure{}, map[string]string{"x.star": text})
	session := &Session{ws: ws, Root: "/p"}

	var texts []string
	var line, start int32

	data := session.encode("x.star", ws.Tokens("x.star"))
	require.Greater(t, len(data), 5*wireFields)

	for i := 0; i < len(data); i += wireFields {
		line += int32(data[i])
		if data[i] != 0 {
			start = 0
		}

		start += int32(data[i+1])
		length := int32(data[i+2])

		units := utf16.Encode([]rune(lines[line]))
		from, to := start, start+length
		require.GreaterOrEqual(t, from, int32(0))
		require.LessOrEqual(t, to, int32(len(units)), "line %d", line)

		word := string(utf16.Decode(units[from:to]))
		texts = append(texts, word)

		require.Equal(t, strings.TrimSpace(word), word, "token %q is not a word", word)
	}

	require.Contains(t, texts, "warehouses")
	require.Contains(t, texts, "s_run")
	require.Contains(t, texts, "runner")
	require.Contains(t, texts, "first")
	require.Contains(t, texts, "container")
	require.Contains(t, texts, "\"привет\"")
	require.Equal(t, 4, countOf(texts, "ctx"), "ctx on every line it is used")
	require.NotContains(t, texts, "   ctx")
	require.NotContains(t, texts, "versio")
}

func countOf(texts []string, word string) int {
	n := 0

	for _, text := range texts {
		if text == word {
			n++
		}
	}

	return n
}

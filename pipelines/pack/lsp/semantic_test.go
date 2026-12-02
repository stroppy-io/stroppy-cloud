package lsp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The outline of the fixture: every declaration with its kind, in order.
func TestSymbols(t *testing.T) {
	t.Parallel()
	ws, _ := fixture(t, "stroppy/postgres-tpcc")

	symbols := ws.Symbols("tpcc.star")
	require.NotEmpty(t, symbols)

	byName := map[string]DocumentSymbol{}
	for _, sym := range symbols {
		byName[sym.Name] = sym
	}

	require.Equal(t, KindObject, byName["tpcc"].Kind)
	require.Equal(t, "test", byName["tpcc"].Detail)
	require.Equal(t, "function", byName["stand"].Detail)
	require.Equal(t, "stroppy/std@v0/stroppy.star", byName["stroppy"].Detail)
	// The test(...) statement ends where its closing parenthesis is.
	require.Greater(t, byName["tpcc"].End.Line, byName["tpcc"].Pos.Line)
}

// Tokens: identifiers, literals and members classified by what they name;
// comments from the file.
func TestTokens(t *testing.T) {
	t.Parallel()
	ws, texts := fixture(t, "stroppy/postgres-tpcc")

	tokens := ws.Tokens("tpcc.star")
	require.NotEmpty(t, tokens)

	at := func(line, col int32) (Token, bool) {
		for _, tok := range tokens {
			if tok.Line == line && tok.Start == col {
				return tok, true
			}
		}

		return Token{}, false
	}

	// `step` on line 25 is a loaded ABI builtin; the key string a string.
	pos := find(t, texts, "tpcc.star", "step", 25)
	tok, found := at(pos.Line, pos.Col)
	require.True(t, found, "step at %v", pos)
	require.Equal(t, TokenBuiltin, tok.Type)

	pos = find(t, texts, "tpcc.star", "measure", 25)
	tok, found = at(pos.Line, pos.Col-1) // the literal starts at its quote
	require.True(t, found, "the key at %v", pos)
	require.Equal(t, TokenString, tok.Type)
	// `def stand` on line 59: the name is a function.
	pos = find(t, texts, "tpcc.star", "stand", 59)
	tok, found = at(pos.Line, pos.Col)
	require.True(t, found, "stand at %v", pos)
	require.Equal(t, TokenFunction, tok.Type)
	// `i.duration` on line 25: a property; a comment on line 7.
	pos = find(t, texts, "tpcc.star", "duration", 25)
	tok, found = at(pos.Line, pos.Col)
	require.True(t, found, "duration at %v", pos)
	require.Equal(t, TokenProperty, tok.Type)

	comments := 0
	for _, tok := range tokens {
		if tok.Type == TokenComment {
			comments++
		}
	}

	require.Positive(t, comments, "the fixture has comments")
}

// Encode is the LSP's delta form: line delta, start delta within the line,
// length, type.
func TestEncodeTokens(t *testing.T) {
	t.Parallel()
	encoded := Encode([]Token{
		{Line: 3, Start: 1, End: 5, Type: TokenKeyword},
		{Line: 3, Start: 8, End: 9, Type: TokenString},
		{Line: 4, Start: 1, End: 2, Type: TokenNumber},
	})
	require.Equal(t, []uint32{3, 1, 4, 0, 0, 7, 1, 1, 1, 1, 1, 2}, encoded)
}

// Format: buildifier's formatting, and no edits where it cannot parse.
func TestFormat(t *testing.T) {
	t.Parallel()
	out := Format("x=1\ny = [ 1,2 ]\n")
	require.True(t, out.Formatted)
	require.Equal(t, "x = 1\ny = [1, 2]\n", out.Text)

	untouched := Format("while True:\n    pass\n")
	require.False(t, untouched.Formatted)
	require.Equal(t, "while True:\n    pass\n", untouched.Text)
}

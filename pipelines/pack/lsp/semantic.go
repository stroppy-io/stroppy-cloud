package lsp

import (
	"slices"
	"strings"

	"go.starlark.net/resolve"
	"go.starlark.net/syntax"
)

// TokenType is a class of token for semantic highlighting; the server's
// legend lists them in order and the client maps them to themes.
type TokenType uint32

// The legend.
const (
	TokenKeyword TokenType = iota
	TokenString
	TokenNumber
	TokenComment
	TokenFunction
	TokenMethod
	TokenVariable
	TokenParameter
	TokenProperty
	TokenBuiltin
	TokenOperator
	TokenObject
)

// Legend is the token types the server declares, in TokenType order.
func Legend() []string {
	return []string{
		"keyword", "string", "number", "comment", "function", "method",
		"variable", "parameter", "property", "builtin", "operator", "type",
	}
}

// Token is one highlighted range: its line, start and end columns (as the
// parser counts them) and its type.
type Token struct {
	Line, Start, End int32
	Type             TokenType
}

// Tokens highlights a file: literals, comments, definitions and uses by
// what they name (an ABI builtin, a function, an object, a parameter),
// record members as properties or methods.
func (ws *Workspace) Tokens(name string) []Token {
	idx, ok := ws.Index(name)
	if !ok || idx.File == nil {
		return nil
	}

	out := &tokens{table: ws.table}

	syntax.Walk(idx.File, func(node syntax.Node) bool {
		if node == nil {
			return false
		}

		out.node(idx, node)
		out.comments(node)

		return true
	})

	return out.unique()
}

// tokens collects a file's tokens.
type tokens struct {
	table *ABI
	items []Token
}

// unique is the tokens in line and column order with every token that
// overlaps the one before it dropped: the walk reaches a definition's name
// as a statement and again as an identifier, a member as a dot expression
// and again as an identifier, and the editor refuses overlapping tokens.
func (t *tokens) unique() []Token {
	ordered := append([]Token(nil), t.items...)
	slices.SortStableFunc(ordered, func(first, other Token) int {
		if first.Line != other.Line {
			return int(first.Line - other.Line)
		}

		if first.Start != other.Start {
			return int(first.Start - other.Start)
		}

		return int(first.End - other.End)
	})

	out := make([]Token, 0, len(ordered))
	for _, token := range ordered {
		if last := len(out) - 1; last >= 0 && out[last].Line == token.Line && out[last].End > token.Start {
			continue
		}

		out = append(out, token)
	}

	return out
}

// node classifies one AST node.
func (t *tokens) node(idx *Index, node syntax.Node) {
	switch node := node.(type) {
	case *syntax.Literal:
		start, end := node.Span()

		switch node.Value.(type) {
		case string:
			t.add(start, end, TokenString)
		case bool:
			t.add(start, end, TokenKeyword)
		default:
			t.add(start, end, TokenNumber)
		}
	case *syntax.Ident:
		start, end := node.Span()
		t.add(start, end, t.identType(idx, node))
	case *syntax.DefStmt:
		start, end := node.Name.Span()
		t.add(start, end, TokenFunction)
	case *syntax.DotExpr:
		start, end := node.Name.Span()
		t.add(start, end, t.memberType(node))
	case *syntax.BinaryExpr:
		t.add(node.OpPos, posAfter(node.OpPos, node.Op.String()), TokenOperator)
	}
}

// comments records the comments attached to a node (before, after and
// suffix), which is where the parser keeps them.
func (t *tokens) comments(node syntax.Node) {
	commented, hasComments := node.(interface{ Comments() *syntax.Comments })
	if !hasComments || commented.Comments() == nil {
		return
	}

	all := commented.Comments()

	for _, group := range [][]syntax.Comment{all.Before, all.Suffix, all.After} {
		for _, comment := range group {
			// A comment's text carries its newline: the token ends at the line.
			t.add(comment.Start, posAfter(comment.Start, strings.TrimRight(comment.Text, "\r\n")), TokenComment)
		}
	}
}

// identType is what an identifier names.
func (t *tokens) identType(idx *Index, ident *syntax.Ident) TokenType {
	sym, found := idx.Lookup(ident.Name)
	if found && (sym.Def == ident || isReference(idx, sym, ident)) {
		switch sym.Kind {
		case KindLoaded:
			if sym.Type != "" && sym.Type[0] == '@' {
				if _, isBuiltin := t.table.Builtin(sym.Remote); isBuiltin {
					return TokenBuiltin
				}
			}

			return TokenVariable
		case KindObject:
			return TokenObject
		case KindFunction:
			return TokenFunction
		default:
			return TokenVariable
		}
	}

	if bound, isBound := bindingOf(ident); isBound && bound.Scope == resolve.Local {
		return TokenParameter
	}

	return TokenVariable
}

// memberType is a record member: a method on a known record, a property
// otherwise.
func (t *tokens) memberType(dot *syntax.DotExpr) TokenType {
	if _, isBuiltin := t.table.Builtin(dotName(dot)); isBuiltin {
		return TokenMethod
	}

	return TokenProperty
}

// add records a token on one line (a token never spans lines); the columns
// are the parser's (1-based, runes), converted to UTF-16 on the wire.
func (t *tokens) add(start, end syntax.Position, typ TokenType) {
	if start.Line != end.Line || start.Col >= end.Col {
		return
	}

	t.items = append(t.items, Token{Line: start.Line, Start: start.Col, End: end.Col, Type: typ})
}

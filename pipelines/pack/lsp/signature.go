package lsp

import (
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Signature is a call's documentation while the cursor is inside it: the
// builtin's parameters and the one the cursor is on.
type Signature struct {
	Builtin *abi.Builtin
	// Active is the parameter's index the cursor is on; -1 for none.
	Active int
}

// SignatureHelp documents the ABI call around a position.
func (ws *Workspace) SignatureHelp(name string, pos syntax.Position) (Signature, bool) {
	idx, ok := ws.Index(name)
	if !ok || idx.File == nil {
		return Signature{}, false
	}

	call, param, inCall := ws.callAt(idx, pos)
	if !inCall {
		return Signature{}, false
	}

	builtin, found := ws.table.Builtin(callName(call))
	if !found {
		return Signature{}, false
	}

	return Signature{Builtin: builtin, Active: param}, true
}

// Inlay is a hint the editor shows in the text without taking space.
type Inlay struct {
	Pos  syntax.Position
	Text string
}

// Inlays are the defaults of the optional parameters every ABI call in
// the file leaves out (`step("x")` shows `expected = None`), placed
// before the call's closing parenthesis.
func (ws *Workspace) Inlays(name string) []Inlay {
	idx, ok := ws.Index(name)
	if !ok || idx.File == nil {
		return nil
	}

	var out []Inlay

	syntax.Walk(idx.File, func(node syntax.Node) bool {
		call, isCall := node.(*syntax.CallExpr)
		if !isCall {
			return true
		}

		builtin, found := ws.table.Builtin(callName(call))
		if !found {
			return true
		}

		given := givenKeywords(call)
		positional := positionalCount(call)

		for i, param := range builtin.Params {
			if !param.Optional() || param.Variadic || param.KwArgs || given[param.Name] || i < positional {
				continue
			}

			out = append(out, Inlay{Pos: call.Rparen, Text: param.Name + " = " + param.Default + ", "})
		}

		return true
	})

	return out
}

// positionalCount is how many positional arguments a call passes.
func positionalCount(call *syntax.CallExpr) int {
	count := 0

	for _, arg := range call.Args {
		if _, isKw := arg.(*syntax.BinaryExpr); !isKw {
			count++
		}
	}

	return count
}

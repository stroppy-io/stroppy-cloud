package lsp

import (
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// LockedLine is one of the platform's locked lines (design §7.1, §11.1):
// a call the interpreter runs around the test's own code, shown by the
// editor in place, never part of the source.
type LockedLine struct {
	// Line is the 1-based source line the locked line sits before (the
	// first statement of `run`'s body for the opening lines, the line after
	// its last statement for the closing ones).
	Line int32
	// Text is the line as shown: `platform.calibrate(st.machines)`.
	Text string
	// Doc is the line's documentation, from the ABI.
	Doc string
}

// openingLines is how many of the locked lines run before `run`'s own code;
// the rest run after it.
const openingLines = 3

// lockedLine is one entry of the locked-lines table: the builtin's name and
// the line as shown.
type lockedLine struct{ name, call string }

// lockedLineTable is the order of the locked lines around `run`.
func lockedLineTable() []lockedLine {
	return []lockedLine{
		{"platform.calibrate", "platform.calibrate(st.machines)"},
		{"platform.deploy", "platform.deploy(st)"},
		{"platform.netcheck", "platform.netcheck(st.links)"},
		{"platform.collect", "platform.collect(measures, alerts)"},
		{"platform.teardown", "platform.teardown(st)"},
	}
}

// LockedLines are the locked lines of a file's `run(ctx, i, st)`: the entry
// point of a test gets the platform's calls around it. The stand, can_start
// and every other function have none.
func (ws *Workspace) LockedLines(file string) []LockedLine {
	idx, ok := ws.Index(file)
	if !ok || idx.File == nil {
		return nil
	}

	def := idx.function("run")
	if def == nil || !hasCode(def) {
		return nil
	}

	first, _ := def.Body[0].Span()
	_, last := def.Body[len(def.Body)-1].Span()

	table := lockedLineTable()
	out := make([]LockedLine, 0, len(table))

	for i, line := range table {
		builtin, found := ws.table.Builtin(line.name)
		if !found {
			continue
		}

		at := first.Line
		if i >= openingLines {
			at = last.Line + 1
		}

		out = append(out, LockedLine{Line: at, Text: line.call, Doc: builtin.Doc})
	}

	return out
}

// LockedHover is the documentation of a locked line's call, for a hover over
// its name in the editor.
func (table *ABI) LockedHover(name string) (string, bool) {
	builtin, found := table.Builtin(name)
	if !found || builtin.Module != abi.ModPlatform {
		return "", false
	}

	return builtin.Signature() + "\n\n" + builtin.Doc, true
}

// hasCode reports whether a function's body is more than `pass`: a stub has
// no locked lines to show around.
func hasCode(def *syntax.DefStmt) bool {
	if len(def.Body) != 1 {
		return len(def.Body) > 0
	}

	_, isBranch := def.Body[0].(*syntax.BranchStmt)

	return !isBranch
}

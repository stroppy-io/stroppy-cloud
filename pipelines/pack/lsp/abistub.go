package lsp

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// The core's primitives have no Starlark source: their bodies are Go. A
// jump to one (`service`, `failure`, `input.int`, `primary.image`) lands in
// a read-only stub rendered from the same ABI descriptors the core binds
// them by — the way an editor jumps to Python's builtins.pyi. Starlark has
// no syntax for types, so a stub is written like a .pyi, not as code: the
// types sit in the signatures, an object type is a class of its
// attributes. Nothing parses a stub: the renderer records where each name
// lands. One stub per module, a workspace file named after the module
// (`@stand.star`); the web client gets its text through StubRequest.

// stubSuffix ends a stub's workspace file name.
const stubSuffix = ".star"

// stubWidth is the longest signature kept on one line; a longer one puts
// each parameter on its own line.
const stubWidth = 100

// StubFile is the workspace file of a module's stub.
func StubFile(module string) string { return module + stubSuffix }

// stubModule is the module a stub file renders ("" for any other file).
func stubModule(file string) string {
	if !strings.HasPrefix(file, "@") || !strings.HasSuffix(file, stubSuffix) {
		return ""
	}

	return strings.TrimSuffix(file, stubSuffix)
}

// Stub is a rendered module: its text and where each name lands — a
// builtin by its call name (`service`, `input.int`), a record by its name
// (`input`, `ctx.wait`: its first builtin), an object type's attribute as
// `<type>#<attr>`, the object type itself as `<type>#`.
type Stub struct {
	Text   string
	places map[string]syntax.Position
}

// Place is where a name of the stub lands.
func (stub Stub) Place(name string) (syntax.Position, bool) {
	pos, found := stub.places[name]

	return pos, found
}

// attrPlace is the key of an object type's attribute (attr "" is the type).
func attrPlace(object, attr string) string { return object + "#" + attr }

// The columns a stub's names start at: a builtin after "def ", an object
// type after "class ", an attribute after the class body's indent.
const (
	defCol    = 5
	classCol  = 7
	fieldCol  = 5
	methodCol = 9
)

// stubWriter renders a stub line by line, recording places.
type stubWriter struct {
	out    strings.Builder
	line   int32
	places map[string]syntax.Position
}

// write adds lines of text.
func (w *stubWriter) write(text string) {
	w.out.WriteString(text)

	for _, char := range text {
		if char == '\n' {
			w.line++
		}
	}
}

// mark records that a name lands on the next line written, at a column.
func (w *stubWriter) mark(name string, col int32) {
	if _, taken := w.places[name]; !taken {
		w.places[name] = syntax.Position{Line: w.line + 1, Col: col}
	}
}

// RenderStub renders a module's stub.
func RenderStub(module *abi.Module) Stub {
	out := &stubWriter{places: map[string]syntax.Position{}}

	out.write(fmt.Sprintf("# load(%q, ...)\n", module.Name))
	out.write(comment("", module.Doc))
	out.write(fmt.Sprintf("#\n# The core's primitives of this module (abi %d), written like a Python\n", abi.ABI))
	out.write("# stub: Starlark has no syntax for types. Read-only: the bodies run in the core.\n")

	for _, builtin := range module.Builtins {
		out.write("\n")

		// A record lands on its first builtin (input on input.choice).
		path := strings.Split(builtin.Name, ".")
		for depth := 1; depth < len(path); depth++ {
			out.mark(strings.Join(path[:depth], "."), defCol)
		}

		out.mark(builtin.Name, defCol)
		out.write(signature("def "+builtin.Name, "", builtin.Params, builtin.Result) + ":\n")
		out.write(docstring(builtin.Doc, builtin.Params) + "\n")
	}

	for _, object := range module.Objects {
		objectStub(out, object)
	}

	return Stub{Text: out.out.String(), places: out.places}
}

// objectStub renders an object type as a class: each attribute its type,
// each method its signature, the attribute's text in a comment above it.
func objectStub(out *stubWriter, object *abi.ObjectType) {
	const indent = "    "

	out.write("\n")
	out.mark(attrPlace(object.Name, ""), classCol)
	out.write("class " + object.Name + ":\n")
	out.write(indent + `"""` + escapeDoc(object.Doc) + `"""` + "\n")

	for _, attr := range object.Attrs {
		out.write("\n")

		if attr.Doc != "" {
			out.write(comment(indent, attr.Doc))
		}

		if !attr.Method {
			out.mark(attrPlace(object.Name, attr.Name), fieldCol)
			out.write(indent + attr.Name + ": " + attr.Type.String() + "\n")

			continue
		}

		out.mark(attrPlace(object.Name, attr.Name), methodCol)
		out.write(signature(indent+"def "+attr.Name, "self", attr.Params, attr.Type.Result) + ": ...\n")
	}
}

// signature is `def name(params) -> result`: on one line when it fits,
// otherwise a parameter per line.
func signature(head, self string, params []abi.Param, result *abi.Type) string {
	parts := make([]string, 0, len(params)+1)
	if self != "" {
		parts = append(parts, self)
	}

	for _, param := range params {
		parts = append(parts, param.Render())
	}

	tail := ") -> " + typeText(result)
	if one := head + "(" + strings.Join(parts, ", ") + tail; len(one) <= stubWidth {
		return one
	}

	indent := strings.Repeat(" ", len(head)-len(strings.TrimLeft(head, " "))+len("    "))

	var out strings.Builder

	out.WriteString(head + "(\n")

	for _, part := range parts {
		out.WriteString(indent + part + ",\n")
	}

	out.WriteString(indent[len("    "):] + tail)

	return out.String()
}

// typeText is a result type as a signature reads it.
func typeText(typ *abi.Type) string {
	if typ == nil {
		return "None"
	}

	return typ.String()
}

// docstring is a builtin's text and each parameter's, names aligned.
func docstring(doc string, params []abi.Param) string {
	const indent = "    "

	var text strings.Builder

	text.WriteString(doc)

	width := 0
	for _, param := range params {
		width = max(width, len(param.Name))
	}

	if len(params) > 0 {
		text.WriteString("\n")
	}

	for _, param := range params {
		fmt.Fprintf(&text, "\n%-*s  %s", width, param.Name, param.Doc)
	}

	lines := strings.Split(escapeDoc(text.String()), "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = indent + lines[i]
		}
	}

	closing := `"""`
	if len(lines) > 1 {
		closing = "\n" + indent + `"""`
	}

	return indent + `"""` + strings.Join(lines, "\n") + closing
}

// escapeDoc keeps a text inside a triple-quoted string.
func escapeDoc(text string) string {
	text = strings.ReplaceAll(text, `\`, `\\`)

	return strings.ReplaceAll(text, `"""`, `\"\"\"`)
}

// comment is text as # lines.
func comment(indent, text string) string {
	var out strings.Builder

	for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
		fmt.Fprintf(&out, "%s# %s\n", indent, line)
	}

	return out.String()
}

// The stubs on disk: the user's own, read-only files.
const (
	stubDirMode  = 0o700
	stubFileMode = 0o400
)

// WriteStubs leaves every core module's stub under dir (a stdio client
// opens them as files); a stub that is already current is not rewritten.
func WriteStubs(dir string) error {
	table := NewABI()

	modules := slices.Clone(table.reg.Modules)
	for _, name := range slices.Sorted(maps.Keys(table.reg.Providers)) {
		modules = append(modules, table.reg.Providers[name])
	}

	for _, module := range modules {
		file := filepath.Join(dir, filepath.FromSlash(StubFile(module.Name)))
		text := []byte(RenderStub(module).Text)

		if current, err := os.ReadFile(file); err == nil && bytes.Equal(current, text) {
			continue
		}

		if err := os.MkdirAll(filepath.Dir(file), stubDirMode); err != nil {
			return fmt.Errorf("stubs: %w", err)
		}

		// A stub is read-only on disk (an editor marks it so); an outdated
		// one is replaced, not written over.
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stubs: %w", err)
		}

		if err := os.WriteFile(file, text, stubFileMode); err != nil {
			return fmt.Errorf("stubs: %w", err)
		}
	}

	return nil
}

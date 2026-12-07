package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Every module's stub places each name it renders on the line that
// declares it: a builtin on its def, a record on its first builtin, an
// object type on its class, an attribute on its own line; and the types
// are in the signatures.
func TestStubOfEveryModule(t *testing.T) {
	t.Parallel()

	table := NewABI()
	modules := append([]*abi.Module{}, table.reg.Modules...)

	for _, module := range table.reg.Providers {
		modules = append(modules, module)
	}

	for _, module := range modules {
		t.Run(module.Name, func(t *testing.T) {
			t.Parallel()

			stub := RenderStub(module)
			lines := strings.Split(stub.Text, "\n")
			at := func(key string) string {
				t.Helper()

				pos, found := stub.Place(key)
				require.True(t, found, "%s is placed", key)

				return lines[pos.Line-1][pos.Col-1:]
			}

			for _, builtin := range module.Builtins {
				require.True(t, strings.HasPrefix(at(builtin.Name), builtin.Name+"("), builtin.Name)
			}

			for _, export := range abi.Exports(module) {
				require.NotEmpty(t, at(export), export)
			}

			for _, object := range module.Objects {
				require.True(t, strings.HasPrefix(at(attrPlace(object.Name, "")), object.Name+":"), object.Name)

				for _, attr := range object.Attrs {
					require.True(t, strings.HasPrefix(at(attrPlace(object.Name, attr.Name)), attr.Name), "%s.%s", object.Name, attr.Name)
				}
			}
		})
	}
}

// A signature carries the types and defaults; a long one is split a
// parameter per line, the docstring keeps each parameter's text.
func TestStubSignature(t *testing.T) {
	t.Parallel()

	module, found := NewABI().Module(abi.ModTest)
	require.True(t, found)

	text := RenderStub(module).Text
	require.Contains(t, text, "def failure(key: str, params: list[str] | None = []) -> failure:")
	require.Contains(t, text, "def input.int(\n    key: str,\n")
	require.Contains(t, text, "class failure:")
}

// The stdio server leaves the stubs on disk: one read-only file per
// module, rewritten only when the ABI changed.
func TestWriteStubs(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, WriteStubs(dir))

	file := filepath.Join(dir, "@stand.star")
	text, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Contains(t, string(text), "def service(")

	_, err = os.Stat(filepath.Join(dir, "@provider", "yandex.star"))
	require.NoError(t, err, "a provider module's stub")

	// An outdated stub is replaced despite being read-only.
	require.NoError(t, os.Chmod(file, 0o644))
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o444))
	require.NoError(t, WriteStubs(dir))

	text, err = os.ReadFile(file)
	require.NoError(t, err)
	require.Contains(t, string(text), "def service(")
}

package cli

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// File modes of the template the CLI writes.
const (
	dirPerm  os.FileMode = 0o750
	filePerm os.FileMode = 0o600
)

// templates holds a directory per kind; NAME in a file name is the name of
// the package or the test as Starlark spells it.
//
//go:embed templates
var templates embed.FS

// templateData is what the templates know.
type templateData struct {
	// Address is owner/name, Name its second part, Ident the name as a
	// Starlark identifier.
	Address, Name, Ident string
	ABI                  int
}

// packNew writes the template of a package or of a test.
func packNew(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errUsageNew
	}

	kind, named := abi.ManifestKind(args[0]), args[1:]
	if len(named) == 0 || kind != abi.KindPackage && kind != abi.KindTest {
		return errUsageNew
	}

	mod, err := version.ParseModule(named[0] + "@v0")
	if err != nil {
		return err
	}

	dir := mod.Name
	if given := named[1:]; len(given) > 0 {
		dir = given[0]
	}

	for _, taken := range []string{host.PackFile, host.TestFile} {
		if _, err := os.Stat(filepath.Join(dir, taken)); err == nil {
			return fmt.Errorf("%s: %w %s", dir, errTaken, taken)
		}
	}

	ident := strings.ReplaceAll(mod.Name, "-", "_")

	written, err := writeTemplate(dir, string(kind), templateData{
		Address: mod.Path(), Name: mod.Name, Ident: ident, ABI: abi.ABI,
	})
	if err != nil {
		return fmt.Errorf("pack new: %w", err)
	}

	fmt.Fprintf(stdout, "wrote %s: %s\n", dir, strings.Join(written, ", "))
	fmt.Fprintf(stdout, "next: stroppy-cloud pack test %s\n", dir)

	return nil
}

// writeTemplate renders the files of one kind into dir and answers their
// names.
func writeTemplate(dir, kind string, data templateData) ([]string, error) {
	parsed, err := template.New(kind).ParseFS(templates, path.Join("templates", kind, "*"))
	if err != nil {
		return nil, fmt.Errorf("templates: %w", err)
	}

	names := []string{}

	for _, file := range parsed.Templates() {
		if file.Tree == nil {
			continue
		}

		name := strings.ReplaceAll(strings.TrimSuffix(file.Name(), ".tmpl"), "NAME", data.Ident)
		if strings.HasSuffix(name, ".json") {
			name = path.Join("locales", name)
		}

		names = append(names, name)

		if err := render(filepath.Join(dir, filepath.FromSlash(name)), file, data); err != nil {
			return nil, err
		}
	}

	return names, nil
}

func render(target string, file *template.Template, data templateData) error {
	if err := os.MkdirAll(filepath.Dir(target), dirPerm); err != nil {
		return fmt.Errorf("directory of %s: %w", target, err)
	}

	out, err := os.OpenFile(filepath.Clean(target), os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
	if err != nil {
		return fmt.Errorf("write %s: %w", target, err)
	}

	if err := file.Execute(out, data); err != nil {
		return fmt.Errorf("write %s: %w", target, errors.Join(err, out.Close()))
	}

	if err := out.Close(); err != nil {
		return fmt.Errorf("write %s: %w", target, err)
	}

	return nil
}

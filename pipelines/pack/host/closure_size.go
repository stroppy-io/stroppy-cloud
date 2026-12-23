package host

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// FixturesDir is the name of a directory that holds the fixtures of a
// package's tests: a test reads them, a run never does, so a module leaves
// the tree out at any depth.
const FixturesDir = "testdata"

// IsFixture reports whether a file lies in a fixtures tree.
func IsFixture(name string) bool {
	return slices.Contains(strings.Split(name, "/"), FixturesDir)
}

// ModuleFiles is the module in a package's files: every file a run loads,
// without the fixtures of the package's tests.
func ModuleFiles(files map[string]File) map[string]File {
	out := make(map[string]File, len(files))

	for name, file := range files {
		if !IsFixture(name) {
			out[name] = file
		}
	}

	return out
}

// DocumentOf is a closure with its content as the registry sends it to a run.
func DocumentOf(closure Closure) *spec.Closure {
	out := &spec.Closure{Modules: make(map[string]spec.ClosureModule, len(closure))}

	for addr, mod := range closure {
		files := make(map[string]spec.ClosureFile, len(mod.Files))

		for name, file := range mod.Files {
			files[name] = spec.ClosureFile{SHA256: file.SHA256, Size: int64(len(file.Content)), Content: file.Content}
		}

		out.Modules[addr] = spec.ClosureModule{Version: mod.Version.String(), Files: files}
	}

	return out
}

// ClosureSize reports a closure a run could not receive: it travels to the
// run as one result of an activity. The fixtures of the tests never travel,
// so they are not counted. The module pkg is told.
func ClosureSize(closure Closure, pkg version.Module) []check.Diagnostic {
	stored := make(Closure, len(closure))

	for addr, mod := range closure {
		stored[addr] = &Module{Version: mod.Version, Files: ModuleFiles(mod.Files)}
	}

	size, err := DocumentOf(stored).Size()
	if err != nil {
		return []check.Diagnostic{{
			Severity: check.SevError, Code: check.CodeEvalFailed, File: rootFile(closure, pkg), Message: err.Error(),
		}}
	}

	if size <= spec.MaxClosureBytes {
		return nil
	}

	return []check.Diagnostic{{
		Severity: check.SevError, Code: check.CodeClosureTooLarge, File: rootFile(closure, pkg),
		Message: fmt.Sprintf("the closure is %d bytes; a run receives at most %d", size, spec.MaxClosureBytes),
		Params:  map[string]string{"bytes": strconv.Itoa(size), "limit": strconv.Itoa(spec.MaxClosureBytes)},
	}}
}

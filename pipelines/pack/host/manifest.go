package host

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// The file that makes a directory a package or a test.
const (
	// PackFile is a package's manifest.
	PackFile = "pack.star"
	// TestFile is a test: its code, headed by its name and version.
	TestFile = "test.star"

	starSuffix = ".star"
	testSuffix = "_test.star"
)

// Errors of reading a manifest.
var (
	errBothFiles   = errors.New("a directory is a package (pack.star) or a test (test.star), not both")
	errNoTestCall  = errors.New("test.star does not call test(...) once at the top level")
	errHeadLiteral = errors.New("test(...): name and version must be string literals")
)

// SourceError is a manifest that cannot be read for what its source says:
// the place and the words are the author's to act on.
type SourceError struct {
	Diagnostic check.Diagnostic
	cause      error
}

// Error implements error.
func (e *SourceError) Error() string {
	return fmt.Sprintf("%s:%d:%d: %v", e.Diagnostic.File, e.Diagnostic.Line, e.Diagnostic.Col, e.cause)
}

// Unwrap gives the cause.
func (e *SourceError) Unwrap() error { return e.cause }

// sourceError places an error of reading a file.
func sourceError(file string, err error) error {
	diag := errorDiagnostic(err)
	if diag.File == "" {
		diag.File, diag.Line, diag.Col = file, 1, 1
	}

	return &SourceError{Diagnostic: diag, cause: err}
}

// ManifestFile is the file a module's manifest is read from.
func ManifestFile(files map[string]File) string {
	if _, isTest := files[TestFile]; isTest {
		return TestFile
	}

	return PackFile
}

// ReadManifest reads what a module says of itself before anything of it can
// run: a package's pack.star is evaluated alone; a test's head is read from
// the source, since test.star itself runs only over the packages it loads.
func ReadManifest(ctx context.Context, files map[string]File) (*abi.Manifest, error) {
	_, isPack := files[PackFile]
	_, isTest := files[TestFile]

	switch {
	case isPack && isTest:
		return nil, errBothFiles
	case isTest:
		return readTest(files)
	case isPack:
		return readPack(ctx, files)
	}

	return nil, fmt.Errorf("%w %s, %w %s", errNoFile, PackFile, errNoFile, TestFile)
}

// readTest reads a test's head: the name and version of its test(...) call,
// and the packages its files load. Their versions are empty: a test takes
// the newest of each line when it is published.
func readTest(files map[string]File) (*abi.Manifest, error) {
	manifest := &abi.Manifest{Kind: abi.KindTest, ABI: abi.ABI, Locales: decl.TestLocales, Deps: map[string]string{}}

	for _, name := range sortedPaths(files) {
		if !strings.HasSuffix(name, starSuffix) {
			continue
		}

		parsed, err := dialect().Parse(name, files[name].Content, 0)
		if err != nil {
			return nil, sourceError(name, err)
		}

		loadsOf(parsed, manifest.Deps)

		if name != TestFile {
			continue
		}

		if err := headOf(parsed, manifest); err != nil {
			return nil, sourceError(name, err)
		}
	}

	if err := decl.CheckManifest(manifest); err != nil {
		return nil, fmt.Errorf("test: %w", err)
	}

	return manifest, nil
}

// loadsOf adds the packages a file loads.
func loadsOf(file *syntax.File, deps map[string]string) {
	for _, stmt := range file.Stmts {
		load, isLoad := stmt.(*syntax.LoadStmt)
		if !isLoad {
			continue
		}

		if mod, _, err := version.ParseAddress(load.ModuleName()); err == nil {
			deps[mod.String()] = ""
		}
	}
}

// headOf reads name and version of the one test(...) call of test.star.
func headOf(file *syntax.File, manifest *abi.Manifest) error {
	var call *syntax.CallExpr

	for _, stmt := range file.Stmts {
		found := testCall(stmt)
		if found == nil {
			continue
		}

		if call != nil {
			return errNoTestCall
		}

		call = found
	}

	if call == nil {
		return errNoTestCall
	}

	start, _ := call.Span()
	manifest.Pos = abi.Position{File: TestFile, Line: int(start.Line), Col: int(start.Col)}

	name, named := literal(call, 0, "name")
	ver, versioned := literal(call, 1, "version")

	if !named || !versioned {
		return errHeadLiteral
	}

	manifest.Name, manifest.Version = name, ver

	return nil
}

// testCall is the test(...) call a top-level statement makes, bound to a
// name or not.
func testCall(stmt syntax.Stmt) *syntax.CallExpr {
	var expr syntax.Expr

	switch stmt := stmt.(type) {
	case *syntax.AssignStmt:
		expr = stmt.RHS
	case *syntax.ExprStmt:
		expr = stmt.X
	}

	call, isCall := expr.(*syntax.CallExpr)
	if !isCall {
		return nil
	}

	if fn, isIdent := call.Fn.(*syntax.Ident); !isIdent || fn.Name != abi.TTest {
		return nil
	}

	return call
}

// literal is a string argument given by its place or its name.
func literal(call *syntax.CallExpr, place int, name string) (string, bool) {
	byName := func(arg syntax.Expr) bool {
		named, isNamed := arg.(*syntax.BinaryExpr)
		if !isNamed || named.Op != syntax.EQ {
			return false
		}

		ident, isIdent := named.X.(*syntax.Ident)

		return isIdent && ident.Name == name
	}

	var value syntax.Expr

	if at := slices.IndexFunc(call.Args, byName); at >= 0 {
		if named, isNamed := call.Args[at].(*syntax.BinaryExpr); isNamed {
			value = named.Y
		}
	} else if place < len(call.Args) {
		value = call.Args[place]
	}

	lit, isLiteral := value.(*syntax.Literal)
	if !isLiteral {
		return "", false
	}

	text, isString := lit.Value.(string)

	return text, isString
}

// readPack evaluates pack.star alone.
func readPack(ctx context.Context, files map[string]File) (*abi.Manifest, error) {
	source := files[PackFile]
	reader := New(nil, Limits{MaxSteps: manifestSteps, Timeout: manifestWindow}, nil)

	packBuiltin, err := builtins.Module(reader.Reg, decl.Impls(), abi.ModPack)
	if err != nil {
		return nil, err
	}

	thread, stop, err := reader.thread(ctx, PackFile, Closure{}, starlark.StringDict{"pack": packBuiltin["pack"]})
	if err != nil {
		return nil, err
	}
	defer stop()

	var manifest *abi.Manifest
	defer decl.WithManifest(thread, &manifest)()

	pre := copyDict(thread.Local(predeclaredKey))

	if _, err := starlark.ExecFileOptions(dialect(), thread, PackFile, source.Content, pre); err != nil {
		var broken syntax.Error
		if errors.As(err, &broken) {
			return nil, sourceError(PackFile, err)
		}

		// What pack(...) refuses is about its arguments, not the source.
		return nil, fmt.Errorf("%s: %w", PackFile, err)
	}

	if manifest == nil {
		return nil, fmt.Errorf("%s %w", PackFile, errNoPackCall)
	}

	return manifest, nil
}

// Package cli is the stroppy-cloud command line beyond the server: the
// pack tool of the authors of packages and tests (new, test, publish).
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/exec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/lsp"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// Errors of the tool.
var (
	// errFailed is a completed run whose answer is "not ok".
	errFailed = errors.New("failed")
	// errWorker is the worker's own verdict of a test run.
	errWorker = errors.New("pack test")
	// errUsageNew is `pack new` without a kind or a name.
	errUsageNew = errors.New("usage: stroppy-cloud pack new <package|test> <owner/name> [dir]")
	// errNoPacksTree is no packs/ directory found above the package.
	errNoPacksTree = errors.New("no packs/ tree above the package: pass --packs DIR")
	// errTaken is `pack new` into a directory of a package or a test.
	errTaken = errors.New("already has")
	// errPublishNeeds is `pack publish` without a server or a token.
	errPublishNeeds = errors.New("publish needs --server and --token (or STROPPY_SERVER, STROPPY_TOKEN)")
	// errNeedsTenant is a tenant's name published without its tenant.
	errNeedsTenant = errors.New("a name outside stroppy/ needs --tenant (the tenant slug owning it)")
)

// Pack is `stroppy-cloud pack <new|test|publish>`.
func Pack(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usage(stderr)
	}

	var err error

	switch args[0] {
	case "new":
		err = packNew(args[1:], stdout)
	case "test":
		err = packTest(args[1:], stdout, stderr)
	case "publish":
		err = packPublish(args[1:], stdout, stderr)
	case "lsp":
		err = packLSP(args[1:])
	case "-h", "--help", "help":
		return usage(stdout)
	default:
		return usage(stderr)
	}

	if errors.Is(err, errFailed) {
		return err
	}

	return err
}

func usage(out io.Writer) error {
	fmt.Fprintln(out, `usage: stroppy-cloud pack <command>

  new <package|test> <owner/name> [dir]
                               start a package or a test from a template
  test [dir] [--packs DIR]     run the *_test.star against the packs/ tree
  publish [dir] --server URL --token T
                               publish to the registry (version from pack.star or test.star)
  lsp [dir] [--packs DIR]      the language server over stdio (an editor starts it)

A directory with pack.star is a package, one with test.star is a test.`)

	return nil
}

// splitArgs parts a command line into its flags (each with its value) and
// its positionals, so `pack publish DIR --server URL` reads as the flag
// package needs: flags first.
func splitArgs(args []string) ([]string, []string) {
	var flags, positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)

			continue
		}

		flags = append(flags, arg)

		if !strings.Contains(arg, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			i++
			flags = append(flags, args[i])
		}
	}

	return flags, positional
}

// packDir is the package directory: the argument or the working directory.
func packDir(args []string) string {
	if len(args) > 0 {
		return args[0]
	}

	return "."
}

// packsTree finds the packs/ tree: the flag, or the nearest packs/ above
// the package directory.
func packsTree(flagged, dir string) (string, error) {
	if flagged != "" {
		tree, err := filepath.Abs(flagged)
		if err != nil {
			return "", fmt.Errorf("packs tree: %w", err)
		}

		return tree, nil
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("package directory: %w", err)
	}

	for cur := abs; ; cur = filepath.Dir(cur) {
		candidate := filepath.Join(cur, "packs")
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, nil
		}

		if filepath.Dir(cur) == cur {
			return "", errNoPacksTree
		}
	}
}

// executor is the pool over this binary.
func executor() (*exec.Pool, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("pack test: %w", err)
	}

	return exec.NewPool(exec.PoolConfig{
		Exe: exe, Args: []string{exec.Subcommand}, Size: 1, Limits: host.DefaultLimits(), MemoryMB: exec.DefaultMemoryMB,
	}), nil
}

// packTest runs the package's *_test.star with @testing.
func packTest(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	flags.SetOutput(stderr)

	packs := flags.String("packs", "", "packages tree (default: the nearest packs/ above the package)")
	flagArgs, positional := splitArgs(args)

	if err := flags.Parse(flagArgs); err != nil {
		return fmt.Errorf("pack test: %w", err)
	}

	dir := packDir(positional)

	tree, err := packsTree(*packs, dir)
	if err != nil {
		return err
	}

	pkg, result, err := resolve.Dir(context.Background(), resolve.DirSource{Root: tree}, dir)
	if err != nil {
		return err
	}

	root, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("package directory: %w", err)
	}

	pool, err := executor()
	if err != nil {
		return err
	}
	defer pool.Close()

	request := exec.Request{Op: exec.OpTest, Closure: result.Closure, Package: pkg, Root: root}

	resp, err := pool.Do(context.Background(), request)
	if err != nil {
		return err
	}

	if resp.Error != "" {
		return fmt.Errorf("%w: %s", errWorker, resp.Error)
	}

	printTests(stdout, resp.Test)

	if !resp.OK {
		return errFailed
	}

	return nil
}

// printTests writes every diagnostic and test case of a package test run.
func printTests(stdout io.Writer, result *host.TestResult) {
	for _, diag := range result.Diagnostics {
		fmt.Fprintln(stdout, diag)
	}

	failed := 0

	for _, testCase := range result.Tests {
		if testCase.OK {
			fmt.Fprintf(stdout, "ok   %s (%s:%d)\n", testCase.Name, testCase.File, testCase.Line)

			continue
		}

		failed++

		fmt.Fprintf(stdout, "FAIL %s (%s:%d): %s\n", testCase.Name, testCase.File, testCase.Line, testCase.Error)

		if testCase.Detail != "" {
			fmt.Fprintln(stdout, testCase.Detail)
		}
	}

	fmt.Fprintf(stdout, "%d passed, %d failed\n", len(result.Tests)-failed, failed)
}

// packPublish publishes a package directory through the registry API.
func packPublish(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("publish", flag.ContinueOnError)
	flags.SetOutput(stderr)
	server := flags.String("server", os.Getenv("STROPPY_SERVER"), "registry server URL")
	token := flags.String("token", os.Getenv("STROPPY_TOKEN"), "API token")

	tenant := flags.String("tenant", os.Getenv("STROPPY_TENANT"), "tenant slug (the owner of a tenant package)")
	flagArgs, positional := splitArgs(args)

	if err := flags.Parse(flagArgs); err != nil {
		return fmt.Errorf("pack publish: %w", err)
	}

	if *server == "" || *token == "" {
		return errPublishNeeds
	}

	dir := packDir(positional)

	files, err := resolve.ReadDir(dir)
	if err != nil {
		return err
	}

	manifest, err := host.ReadManifest(context.Background(), files)
	if err != nil {
		return err
	}

	owner, _, _ := strings.Cut(manifest.Name, "/")
	if owner != abi.ScopeShared && *tenant == "" {
		return fmt.Errorf("%w: %s", errNeedsTenant, owner)
	}

	slug := *tenant
	if owner == abi.ScopeShared {
		slug = abi.ScopeShared
	}

	result, err := publishHTTP(context.Background(), *server, *token, slug, manifest.Name, files)
	if err != nil {
		return err
	}

	printPublish(stdout, result)

	if !result.OK {
		return errFailed
	}

	return nil
}

// publishTimeout bounds one publish round trip.
const publishTimeout = 10 * time.Minute

func printPublish(stdout io.Writer, result *publishResult) {
	for _, diag := range result.Diagnostics {
		fmt.Fprintln(stdout, diag)
	}

	for _, testCase := range result.Tests {
		if testCase.OK {
			fmt.Fprintf(stdout, "ok   %s (%s:%d)\n", testCase.Name, testCase.File, testCase.Line)
		} else {
			fmt.Fprintf(stdout, "FAIL %s (%s:%d): %s\n", testCase.Name, testCase.File, testCase.Line, testCase.Error)
		}
	}

	if result.OK {
		fmt.Fprintf(stdout, "published %s\n", result.Address)

		return
	}

	fmt.Fprintf(stdout, "not published: %s\n", result.Error)
}

// packLSP serves the editor: the package's directory resolved against the
// packs/ tree as the closure, the package's files as the documents, and
// `pack test` for the code lens. Editors start it as `stroppy-cloud pack
// lsp` and speak LSP over stdio.
func packLSP(args []string) error {
	flags := flag.NewFlagSet("lsp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	packs := flags.String("packs", "", "packages tree (default: the nearest packs/ above the package)")

	flagArgs, positional := splitArgs(args)
	if err := flags.Parse(flagArgs); err != nil {
		return fmt.Errorf("pack lsp: %w", err)
	}

	dir := packDir(positional)

	tree, err := packsTree(*packs, dir)
	if err != nil {
		return err
	}

	pkg, result, err := resolve.Dir(context.Background(), resolve.DirSource{Root: tree}, dir)
	if err != nil {
		return err
	}

	root, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("package directory: %w", err)
	}

	texts := map[string]string{}
	for name, file := range result.Closure[pkg.String()].Files {
		texts[name] = string(file.Content)
	}

	// The core primitives' stubs live in the user's cache, one directory
	// per ABI: a jump to service or failure opens them as files.
	cache, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("pack lsp: %w", err)
	}

	stubs := filepath.Join(cache, "stroppy-cloud", fmt.Sprintf("abi-%d", abi.ABI))
	if err := lsp.WriteStubs(stubs); err != nil {
		return fmt.Errorf("pack lsp: %w", err)
	}

	opts := lsp.Options{
		Pkg: pkg, Closure: result.Closure, Texts: texts, Root: root,
		// A dependency's files are its directory of the packs/ tree.
		Deps: lsp.Layout{Root: tree, Stubs: stubs},
		Log:  xlog.NewConsole(), Deadline: lsp.DefaultDeadline,
		Command: func(ctx context.Context, file string) (string, error) {
			return testVerdict(ctx, result.Closure, pkg, root, file)
		},
	}

	return lsp.Stdio(context.Background(), opts)
}

// testVerdict runs the package's tests (one file, or all of them) and
// formats the outcome for the editor.
func testVerdict(ctx context.Context, closure host.Closure, pkg version.Module, root, file string) (string, error) {
	var selection host.Selection
	if file != "" {
		selection = host.Selection{file}
	}

	result, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).TestPackage(ctx, closure, pkg, root, selection)
	if err != nil {
		return "", err
	}

	var out strings.Builder

	for _, diagnostic := range result.Diagnostics {
		fmt.Fprintln(&out, diagnostic)
	}

	passed := 0

	for _, testCase := range result.Tests {
		if testCase.OK {
			passed++

			continue
		}

		fmt.Fprintf(&out, "FAIL %s (%s:%d): %s\n", testCase.Name, testCase.File, testCase.Line, testCase.Error)
	}

	fmt.Fprintf(&out, "pack test: %d passed, %d failed\n", passed, len(result.Tests)-passed)

	return strings.TrimSpace(out.String()), nil
}

// Package cli is the stroppy-cloud command line beyond the server: the
// pack tool of package authors (new, test, publish).
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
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

// File modes of the template the CLI writes.
const (
	dirPerm  os.FileMode = 0o750
	filePerm os.FileMode = 0o600
)

// Errors of the tool.
var (
	// errFailed is a completed run whose answer is "not ok".
	errFailed = errors.New("failed")
	// errWorker is the worker's own verdict of a test run.
	errWorker = errors.New("pack test")
	// errUsageNew is `pack new` without a name.
	errUsageNew = errors.New("usage: stroppy-cloud pack new <owner/name> [dir]")
	// errNoPacksTree is no packs/ directory found above the package.
	errNoPacksTree = errors.New("no packs/ tree above the package: pass --packs DIR")
	// errHasPackStar is `pack new` into an existing package.
	errHasPackStar = errors.New("already has a pack.star")
	// errPublishNeeds is `pack publish` without a server or a token.
	errPublishNeeds = errors.New("publish needs --server and --token (or STROPPY_SERVER, STROPPY_TOKEN)")
	// errNoName is a pack.star without a package name.
	errNoName = errors.New("pack.star does not name the package")
	// errNeedsTenant is a tenant package published without its tenant.
	errNeedsTenant = errors.New("a tenant package needs --tenant (the tenant slug owning it)")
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

  new <owner/name> [dir]      write a package template
  test [dir] [--packs DIR]    run the *_test.star against the packs/ tree
  publish [dir] --server URL --token T
                               publish to the registry (version from pack.star)
  lsp [dir] [--packs DIR]        the language server over stdio (an editor starts it)`)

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

// resolveDir resolves a package directory against a packs/ tree.
func resolveDir(dir, packs string) (*resolve.Result, error) {
	files, err := resolve.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	manifest, err := host.ReadManifest(context.Background(), files)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}

	ver, err := version.Parse(manifest.Version)
	if err != nil {
		return nil, err
	}

	pkg, err := version.ParseModule(fmt.Sprintf("%s@v%d", manifest.Name, ver.Major))
	if err != nil {
		return nil, err
	}

	result, err := resolve.Resolve(context.Background(), resolve.DirSource{Root: packs}, pkg, files, nil)
	if err != nil {
		return nil, err
	}

	return result, nil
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

	result, err := resolveDir(dir, tree)
	if err != nil {
		return err
	}

	pkg, err := version.ParseModule(result.Pack.Name + "@v" + strconv.Itoa(majorOf(result)))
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

func majorOf(result *resolve.Result) int {
	for addr := range result.Closure {
		if strings.HasPrefix(addr, result.Pack.Name+"@v") {
			if mod, err := version.ParseModule(addr); err == nil {
				return mod.Major
			}
		}
	}

	return 0
}

// packNew writes a package template listing every test(...) parameter.
func packNew(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errUsageNew
	}

	mod, err := version.ParseModule(args[0] + "@v0")
	if err != nil {
		return err
	}

	dir := mod.Name
	if len(args) > 1 {
		dir = args[1]
	}

	if _, err := os.Stat(filepath.Join(dir, "pack.star")); err == nil {
		return fmt.Errorf("%w: %s", errHasPackStar, dir)
	}

	for _, sub := range []string{"locales", "testdata"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), dirPerm); err != nil {
			return fmt.Errorf("pack new: %w", err)
		}
	}

	write := func(name, content string) error {
		return os.WriteFile(filepath.Join(dir, name), []byte(content), filePerm)
	}

	if err := write("pack.star", packTemplate(mod)); err != nil {
		return fmt.Errorf("pack new: %w", err)
	}

	if err := write(mod.Name+".star", testTemplate(mod)); err != nil {
		return fmt.Errorf("pack new: %w", err)
	}

	if err := write(mod.Name+"_test.star", testFileTemplate(mod)); err != nil {
		return fmt.Errorf("pack new: %w", err)
	}

	for _, lang := range []string{"en", "ru"} {
		if err := write("locales/"+lang+".json", localeTemplate(mod, lang)); err != nil {
			return fmt.Errorf("pack new: %w", err)
		}
	}

	fmt.Fprintf(stdout, "wrote %s: pack.star, %s.star, %s_test.star, locales/\n", dir, mod.Name, mod.Name)
	fmt.Fprintln(stdout, "next: fill the inputs, then `stroppy-cloud pack test`")

	return nil
}

func packTemplate(mod version.Module) string {
	return fmt.Sprintf(`pack(
    name = %q,
    version = "0.0.1-rc.1",       # work in progress: X.Y.Z-rc.N; the release is X.Y.Z
    abi = %d,
    exports = [%q],
    locales = "locales",           # en.json, ru.json: a text for every key
)
`, mod.Path(), abi.ABI, mod.Name+".star")
}

// testTemplate is the test file with every test(...) parameter commented.
func testTemplate(mod version.Module) string {
	entry, _ := abi.Default().Builtin(abi.ModTest, "test")

	var out strings.Builder
	fmt.Fprintf(&out, "# %s: what the test measures, in one line.\n", mod.Name)
	out.WriteString(`load("@test",   "test", "input", "step", "measure", "file", "failure", "minutes")
load("@stand",  "role", "service", "link")
load("@source", "metric", "avg")
load("@ui",     "pages", "fmt", "section", "grid", "stat", "chart")

warehouses = input.int("warehouses", min = 1, max = 10000, default = 1000)
duration   = input.duration("duration", default = minutes(30))

s_run = step("run", expected = lambda i: i.duration)
tps   = measure("tps", unit = "reqps", better = "higher",
                series = metric("sum(rate(tx_total[30s]))"), result = avg(over = s_run))
report = file("report", kind = "json")
broken = failure("broken", params = ["check"])

def stand(i, env):
    db = role("db", size = "m")
    runner = role("runner", size = "s", generator = True)
    svc = service("svc", on = db, image = "image:tag", ports = [8080], ready = ["true"])
    return [db, runner, svc, link(runner, svc)]

def run(ctx, i, st):
    r = ctx.container(st.runner.first(), "image:tag", args = ["--seconds", str(i.duration.seconds)],
                      out = "/out", step = s_run)
    if not r.ok:
        ctx.fail(broken, check = "exit %d" % r.exit_code)
    ctx.save(report, json.decode(ctx.file.read(st.runner.first(), r.out + "/report.json").text))

`)
	fmt.Fprintf(&out, "# Every parameter of test(...), its type, default and meaning:\n")

	for _, param := range entry.Params {
		fmt.Fprintf(&out, "#   %-12s %s\n", param.Name+":", param.Type)
		fmt.Fprintf(&out, "#   %-12s %s\n", "", param.Doc)

		if param.Optional() {
			fmt.Fprintf(&out, "#   %-12s default: %s\n", "", param.Default)
		}
	}

	fmt.Fprintf(&out, "\n%s = test(%q,\n", mod.Name, mod.Name)

	for _, param := range entry.Params {
		comment := ""
		if !param.Required {
			comment = "  # " + param.Doc
		}

		if param.Required {
			fmt.Fprintf(&out, "    %s = %s,\n", param.Name, paramValue(param.Name))

			continue
		}

		fmt.Fprintf(&out, "    %s = %s,%s\n", param.Name, paramValue(param.Name), comment)
	}

	out.WriteString(")\n")

	return out.String()
}

// paramValue is the template's example for a test(...) parameter.
func paramValue(name string) string {
	if name == "pages" {
		return `pages(results = section("results", grid(stat(tps.value()), chart(tps.series()))))`
	}

	return map[string]string{
		"inputs": "[warehouses, duration]", "stand": "stand", "run": "run",
		"steps": "[s_run]", "measures": "[tps]", "files": "[report]", "failures": "[broken]",
		"can_start": "None", "alerts": "[]", "refusals": "[]", "ranks": "[]", "rules": "[]",
	}[name]
}

func testFileTemplate(mod version.Module) string {
	return fmt.Sprintf(`load("@testing", "t")
load("%[1]s.star", "%[1]s")

def test_stand():
    st = t.stand(%[1]s)
    t.eq(st.db.count, 1)
`, mod.Name)
}

func localeTemplate(mod version.Module, lang string) string {
	testKey := "tests." + mod.Name
	name := mod.Name

	byLang := map[string]map[string]string{
		"en": {
			testKey: name + " test", "inputs.warehouses": "Warehouses", "inputs.duration": "Duration",
			"steps.run": "Run", "measures.tps": "TPS", "files.report": "Report", "failures.broken": "Broken: {check}",
			"sections.results": "Results",
		},
		"ru": {
			testKey: "Тест " + name, "inputs.warehouses": "Склады", "inputs.duration": "Длительность",
			"steps.run": "Замер", "measures.tps": "TPS", "files.report": "Отчёт", "failures.broken": "Сломано: {check}",
			"sections.results": "Результаты",
		},
	}

	raw, err := json.MarshalIndent(byLang[lang], "", "  ")
	if err != nil {
		return "{}\n"
	}

	return string(raw) + "\n"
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

	if manifest.Name == "" {
		return fmt.Errorf("%w: %s", errNoName, dir)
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

	result, err := resolveDir(dir, tree)
	if err != nil {
		return err
	}

	root, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("package directory: %w", err)
	}

	pkg, err := version.ParseModule(result.Pack.Name + "@" + majorAddress(result))
	if err != nil {
		return err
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

// majorAddress is the package's major line as spelled in an address (vN).
func majorAddress(result *resolve.Result) string {
	for addr := range result.Closure {
		if at := strings.IndexByte(addr, '@'); at > 0 && addr[:at] == result.Pack.Name {
			return addr[at+1:]
		}
	}

	return "v0"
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

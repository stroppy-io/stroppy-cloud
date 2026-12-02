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
	"strings"
	"time"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/exec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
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

// errFailed is a completed run whose answer is "not ok".
var errFailed = errors.New("failed")

func usage(w io.Writer) error {
	fmt.Fprintln(w, `usage: stroppy-cloud pack <command>

  new <owner/name> [dir]      write a package template: every test(...) parameter with its comment
  test [dir] [--packs DIR]    run the *_test.star of the package against the packs/ tree
  publish [dir] --server URL --token T
                               publish the package to the registry (X.Y.Z or X.Y.Z-rc.N from pack.star)`)
	return nil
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
		return filepath.Abs(flagged)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for p := abs; ; p = filepath.Dir(p) {
		candidate := filepath.Join(p, "packs")
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate, nil
		}
		if filepath.Dir(p) == p {
			return "", fmt.Errorf("no packs/ tree above %s: pass --packs DIR", abs)
		}
	}
}

// resolveDir resolves a package directory against a packs/ tree.
func resolveDir(dir, packs string) (*resolve.Result, string, error) {
	files, err := resolve.ReadDir(dir)
	if err != nil {
		return nil, "", err
	}
	m, err := host.ReadManifest(files)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", dir, err)
	}
	v, err := version.Parse(m.Version)
	if err != nil {
		return nil, "", err
	}
	pkg, err := version.ParseModule(fmt.Sprintf("%s@v%d", m.Name, v.Major))
	if err != nil {
		return nil, "", err
	}
	r, err := resolve.Resolve(context.Background(), resolve.DirSource{Root: packs}, pkg, files, nil)
	if err != nil {
		return nil, "", err
	}
	return r, dir, nil
}

// executor is the pool over this binary.
func executor() (*exec.Pool, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.NewPool(exec.PoolConfig{Exe: exe, Args: []string{exec.Subcommand}, Size: 1, Limits: host.DefaultLimits}), nil
}

// packTest runs the package's *_test.star with @testing.
func packTest(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(stderr)
	packs := fs.String("packs", "", "packages tree (default: the nearest packs/ above the package)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir := packDir(fs.Args())
	tree, err := packsTree(*packs, dir)
	if err != nil {
		return err
	}
	r, _, err := resolveDir(dir, tree)
	if err != nil {
		return err
	}
	pool, err := executor()
	if err != nil {
		return err
	}
	defer pool.Close()
	pkg, err := version.ParseModule(r.Pack.Name + "@v" + fmt.Sprint(majorOf(r)))
	if err != nil {
		return err
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	resp, err := pool.Do(context.Background(), exec.Request{Op: exec.OpTest, Closure: r.Closure, Package: pkg, Root: root})
	if err != nil {
		return err
	}
	if resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}
	for _, d := range resp.Test.Diagnostics {
		fmt.Fprintln(stdout, d)
	}
	failed := 0
	for _, tc := range resp.Test.Tests {
		if tc.OK {
			fmt.Fprintf(stdout, "ok   %s (%s:%d)\n", tc.Name, tc.File, tc.Line)
			continue
		}
		failed++
		fmt.Fprintf(stdout, "FAIL %s (%s:%d): %s\n", tc.Name, tc.File, tc.Line, tc.Error)
		if tc.Detail != "" {
			fmt.Fprintln(stdout, tc.Detail)
		}
	}
	fmt.Fprintf(stdout, "%d passed, %d failed\n", len(resp.Test.Tests)-failed, failed)
	if !resp.OK {
		return errFailed
	}
	return nil
}

func majorOf(r *resolve.Result) int {
	for k := range r.Closure {
		if strings.HasPrefix(k, r.Pack.Name+"@v") {
			if m, err := version.ParseModule(k); err == nil {
				return m.Major
			}
		}
	}
	return 0
}

// packNew writes a package template listing every test(...) parameter.
func packNew(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: stroppy-cloud pack new <owner/name> [dir]")
	}
	mod, err := version.ParseModule(args[0] + "@v0")
	if err != nil {
		return err
	}
	dir := ""
	if len(args) > 1 {
		dir = args[1]
	} else {
		dir = mod.Name
	}
	if _, err := os.Stat(filepath.Join(dir, "pack.star")); err == nil {
		return fmt.Errorf("%s already has a pack.star", dir)
	}
	for _, sub := range []string{"locales", "testdata"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	write := func(name, content string) error {
		return os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600)
	}
	if err := write("pack.star", packTemplate(mod)); err != nil {
		return err
	}
	if err := write(mod.Name+".star", testTemplate(mod)); err != nil {
		return err
	}
	if err := write(mod.Name+"_test.star", testFileTemplate(mod)); err != nil {
		return err
	}
	for _, lang := range []string{"en", "ru"} {
		if err := write("locales/"+lang+".json", localeTemplate(mod, lang)); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "wrote %s: pack.star, %s.star, %s_test.star, locales/\n", dir, mod.Name, mod.Name)
	fmt.Fprintln(stdout, "next: fill the inputs, then `stroppy-cloud pack test`")
	return nil
}

func packTemplate(m version.Module) string {
	return fmt.Sprintf(`pack(
    name = %q,
    version = "0.0.1-rc.1",       # work in progress: X.Y.Z-rc.N; the release is X.Y.Z
    abi = %d,
    exports = [%q],
    locales = "locales",           # en.json, ru.json: a text for every key
)
`, m.Path(), abi.ABI, m.Name+".star")
}

// testTemplate is the test file with every test(...) parameter commented.
func testTemplate(m version.Module) string {
	b, _ := abi.Default().Builtin(abi.ModTest, "test")
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s: what the test measures, in one line.\n", m.Name)
	sb.WriteString(`load("@test",   "test", "input", "step", "measure", "file", "failure", "minutes")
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
    ctx.step(s_run)
    r = ctx.container(st.runner.first(), "image:tag", args = ["--seconds", str(i.duration.seconds)], out = "/out")
    if not r.ok:
        ctx.fail(broken, check = "exit %d" % r.exit_code)
    ctx.save(report, json.decode(ctx.file.read(st.runner.first(), r.out + "/report.json").text))

`)
	fmt.Fprintf(&sb, "# Every parameter of test(...), its type, default and meaning:\n")
	for _, p := range b.Params {
		fmt.Fprintf(&sb, "#   %-12s %s\n", p.Name+":", p.Type)
		fmt.Fprintf(&sb, "#   %-12s %s\n", "", p.Doc)
		if p.Optional() {
			fmt.Fprintf(&sb, "#   %-12s default: %s\n", "", p.Default)
		}
	}
	fmt.Fprintf(&sb, "\n%s = test(%q,\n", m.Name, m.Name)
	for _, p := range b.Params {
		val := map[string]string{
			"inputs": "[" + "warehouses, duration]", "stand": "stand", "run": "run",
			"steps": "[s_run]", "measures": "[tps]", "files": "[report]", "failures": "[broken]",
			"can_start": "None", "alerts": "[]", "refusals": "[]", "ranks": "[]", "rules": "[]",
		}[p.Name]
		comment := ""
		if !p.Required {
			comment = "  # " + p.Doc
		}
		if p.Name == "pages" {
			val = "pages(results = section(\"results\", grid(stat(tps.value()), chart(tps.series()))))"
		}
		if p.Required {
			fmt.Fprintf(&sb, "    %s = %s,\n", p.Name, val)
			continue
		}
		fmt.Fprintf(&sb, "    %s = %s,%s\n", p.Name, val, comment)
	}
	sb.WriteString(")\n")
	return sb.String()
}

func testFileTemplate(m version.Module) string {
	return fmt.Sprintf(`load("@testing", "t")
load("%[1]s.star", "%[1]s")

def test_stand():
    st = t.stand(%[1]s)
    t.eq(st.db.count, 1)
`, m.Name)
}

func localeTemplate(m version.Module, lang string) string {
	byLang := map[string]map[string]string{
		"en": {
			"tests." + m.Name: m.Name + " test", "inputs.warehouses": "Warehouses", "inputs.duration": "Duration",
			"steps.run": "Run", "measures.tps": "TPS", "files.report": "Report", "failures.broken": "Broken: {check}", "sections.results": "Results",
		},
		"ru": {
			"tests." + m.Name: "Тест " + m.Name, "inputs.warehouses": "Склады", "inputs.duration": "Длительность",
			"steps.run": "Замер", "measures.tps": "TPS", "files.report": "Отчёт", "failures.broken": "Сломано: {check}", "sections.results": "Результаты",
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
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	fs.SetOutput(stderr)
	server := fs.String("server", os.Getenv("STROPPY_SERVER"), "registry server URL")
	token := fs.String("token", os.Getenv("STROPPY_TOKEN"), "API token")
	tenant := fs.String("tenant", os.Getenv("STROPPY_TENANT"), "tenant slug (the owner of a tenant package)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *server == "" || *token == "" {
		return fmt.Errorf("publish needs --server and --token (or STROPPY_SERVER, STROPPY_TOKEN)")
	}
	dir := packDir(fs.Args())
	files, err := resolve.ReadDir(dir)
	if err != nil {
		return err
	}
	m, err := host.ReadManifest(files)
	if err != nil {
		return err
	}
	if m.Name == "" {
		return fmt.Errorf("%s: pack.star does not name the package", dir)
	}
	owner, _, _ := strings.Cut(m.Name, "/")
	if owner != "stroppy" && *tenant == "" {
		return fmt.Errorf("a tenant package needs --tenant (the tenant slug owning %s)", owner)
	}
	slug := *tenant
	if owner == "stroppy" {
		slug = "stroppy"
	}
	res, err := publishHTTP(context.Background(), *server, *token, slug, m.Name, files)
	if err != nil {
		return err
	}
	printPublish(stdout, res)
	if !res.OK {
		return errFailed
	}
	return nil
}

// publishTimeout bounds one publish round trip.
const publishTimeout = 10 * time.Minute

func printPublish(stdout io.Writer, res *publishResult) {
	for _, d := range res.Diagnostics {
		fmt.Fprintln(stdout, d)
	}
	for _, tc := range res.Tests {
		if tc.OK {
			fmt.Fprintf(stdout, "ok   %s (%s:%d)\n", tc.Name, tc.File, tc.Line)
		} else {
			fmt.Fprintf(stdout, "FAIL %s (%s:%d): %s\n", tc.Name, tc.File, tc.Line, tc.Error)
		}
	}
	if res.OK {
		fmt.Fprintf(stdout, "published %s\n", res.Address)
		return
	}
	fmt.Fprintf(stdout, "not published: %s\n", res.Error)
}

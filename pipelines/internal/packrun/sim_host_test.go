package packrun

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
)

// sysctlDropInDir is where a sysctl setting's drop-in lands.
const sysctlDropInDir = "/etc/sysctl.d/"

// hostModule is the simulation's package whose stand sets one kernel
// parameter from the machine it runs on, and one fixed.
func hostModule() string {
	return `
load("stroppy/std@v0/stroppy.star", "stroppy")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = seconds(10))
tps = measure("tps", unit = "reqps", better = "higher")
report = file("report")
broken = failure("broken", params = ["check"])
def stand(i, env):
    db = role("db", count = 1, size = "m")
    svc = service("svc", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"])
    per_machine = host.sysctl(lambda m: {"kernel.domainname": m.name}, on = db)
    fixed = host.sysctl({"vm.swappiness": 7}, on = db)
    return [db, svc, per_machine, fixed, link(db, svc)]
def run(ctx, i, st):
    ctx.step(s_run)
    r = ctx.container(st.db.first(), "ghcr.io/stroppy-io/tool:1", args = ["--version"])
    if not r.ok:
        ctx.fail(broken, check = "exit %d" % r.exit_code)
    ctx.record(values = {tps: 42.0})
x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], files = [report], failures = [broken], run = run)
`
}

// A kernel parameter read from the machine is written for that machine:
// the function ran once per machine when the machines were bound, and the
// deploy wrote its answer; a fixed value is written as it was declared.
func TestSimulatedPackRunHostValuesOfTheMachine(t *testing.T) {
	t.Parallel()

	document := closureOf(map[string]struct {
		version string
		files   map[string]string
	}{
		"acme/x@v0": {"0.1.0", map[string]string{
			"pack.star": `pack(name = "acme/x", version = "0.1.0", abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")`,
			"x.star":    hostModule(), "locales/en.json": localesSrc, "locales/ru.json": localesSrc,
		}},
		"stroppy/std@v0": {"0.12.0", map[string]string{"stroppy.star": stdSrc}},
	})

	digest, err := document.Digest()
	require.NoError(t, err)

	s := newSim(t, document, packruntest.Options{})
	s.w.Stand("tpcc-lab")

	_, werr := s.execute(t, simInput(digest, "0.1.0"), nil)
	require.NoError(t, werr)

	var perMachine, fixed string
	for _, files := range s.world.Files() {
		for path, content := range files {
			switch {
			case strings.HasPrefix(path, sysctlDropInDir) && strings.Contains(content, "kernel.domainname"):
				perMachine = content
			case strings.HasPrefix(path, sysctlDropInDir) && strings.Contains(content, "vm.swappiness"):
				fixed = content
			}
		}
	}

	require.Contains(t, perMachine, "kernel.domainname = db-1", "the setting read the machine it ran on")
	require.Contains(t, fixed, "vm.swappiness = 7", "the fixed setting is written as declared")
}

package packrun

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// mountModule is the simulation's package with a stand of one machine whose
// role has a data disk and a service mounting a directory under it.
func mountModule(stand string) string {
	return `
load("stroppy/std@v0/stroppy.star", "stroppy")
warehouses = input.int("warehouses", min = 1, default = 10)
s_run = step("run", expected = seconds(10))
tps = measure("tps", unit = "reqps", better = "higher")
report = file("report")
broken = failure("broken", params = ["check"])
` + stand + `
def run(ctx, i, st):
` + happyBody + `
x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps], files = [report], failures = [broken], run = run)
`
}

// The stand of one service mounting its role's disk.
const leafStand = `
def stand(i, env):
    db = role("db", count = 1, size = "m", disks = [disk("data", gb = 10, mount = "/data")])
    svc = service("svc", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"],
                  mounts = {"/var/lib/svc": "data/svc"}, restart = "always", ulimits = {"nofile": 1048576})
    return [db, svc, link(db, svc)]
`

// The stand of two services whose mounts nest.
const overlapStand = `
def stand(i, env):
    db = role("db", count = 1, size = "m", disks = [disk("data", gb = 10, mount = "/data")])
    whole = service("whole", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], mounts = {"/var/lib/whole": "data"})
    part = service("part", on = db.first(), image = "ghcr.io/stroppy-io/svc:1", ready = ["ok"], mounts = {"/var/lib/part": "data/pg"})
    return [db, whole, part]
`

// mountClosure is the closure of acme/x@v0 around a module of the caller's.
func mountClosure(pkgVersion, module string) *spec.Closure {
	manifest := fmt.Sprintf(`pack(name = "acme/x", version = %q, abi = 1, deps = {"stroppy/std@v0": "0.12.0"}, exports = ["x.star"], locales = "locales")`, pkgVersion)

	return closureOf(map[string]struct {
		version string
		files   map[string]string
	}{
		"acme/x@v0":      {pkgVersion, map[string]string{"pack.star": manifest, "x.star": module, "locales/en.json": localesSrc, "locales/ru.json": localesSrc}},
		"stroppy/std@v0": {"0.12.0", map[string]string{"stroppy.star": stdSrc}},
	})
}

// closureOf builds a closure from modules' sources, every file by digest.
func closureOf(modules map[string]struct {
	version string
	files   map[string]string
},
) *spec.Closure {
	document := &spec.Closure{Modules: map[string]spec.ClosureModule{}}
	for addr, set := range modules {
		files := map[string]spec.ClosureFile{}
		for name, content := range set.files {
			files[name] = closureFile(content)
		}

		document.Modules[addr] = spec.ClosureModule{Version: set.version, Files: files}
	}

	return document
}

// closureFile is one source file of a closure.
func closureFile(content string) spec.ClosureFile {
	sum := sha256.Sum256([]byte(content))

	return spec.ClosureFile{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content)), Content: []byte(content)}
}

// ran tells a host command ran on a machine.
func ran(s *sim, words ...string) bool {
	for _, command := range s.world.Commands() {
		if strings.Join(command.Argv, " ") == strings.Join(words, " ") {
			return true
		}
	}

	return false
}

// A service's data mount is confined on its machine before the container
// exists — created, proven a real directory on the data disk — and the
// container then starts; the mount travels on its label.
func TestSimulatedPackRunMounts(t *testing.T) {
	t.Parallel()

	closure := mountClosure("0.1.0", mountModule(leafStand))
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})
	s.w.Stand("tpcc-lab")

	result, werr := s.execute(t, simInput(digest, "0.1.0"), nil)
	require.NoError(t, werr)
	require.Len(t, result.Steps, 1, "the test ran")

	for _, command := range [][]string{
		{"mkdir", "-p", "-m", "0755", "/data/stroppy"},
		{"findmnt", "-n", "-o", "TARGET", "-T", "/data/stroppy"},
		{"test", "!", "-L", "/data/stroppy/svc"},
		{"readlink", "-f", "/data/stroppy/svc"},
	} {
		require.True(t, ran(s, command...), "the platform ran %q on the machine", strings.Join(command, " "))
	}
}

// Mounts that nest are refused before anything is created.
func TestSimulatedPackRunMountsOverlapRefused(t *testing.T) {
	t.Parallel()

	closure := mountClosure("0.1.0", mountModule(overlapStand))
	digest, err := closure.Digest()
	require.NoError(t, err)

	s := newSim(t, closure, packruntest.Options{})
	s.w.Stand("tpcc-lab")

	result, werr := s.execute(t, simInput(digest, "0.1.0"), nil)
	require.Error(t, werr)
	require.Equal(t, RefusalMount, result.Refusal.Key)
	require.Empty(t, s.world.Commands(), "nothing ran on a machine")
}

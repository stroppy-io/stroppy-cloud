package check

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// mountSrc declares a service mounting a directory under the role's disk,
// and another under a disk the role lacks.
const mountSrc = `
pack(name = "acme/x", version = "0.1.0", abi = 1, exports = ["x.star"])
s = step("run", expected = minutes(1))
m = measure("m", unit = "ms", better = "lower")
def stand(i, env):
    db = role("db", disks = [disk("data", need = 10, mount = "/data")])
    ok = service("ok", on = db.first(), image = "x", mounts = {"/var/lib/d": "data/d"})
    bad = service("bad", on = db.first(), image = "x", mounts = {"/var/lib/d": "other/d"})
    under = service("under", on = db.first(), image = "x", mounts = {"/var/lib/whole": "data"})
    seed = job("seed", on = db.rest(), image = "x", cmd = ["true"], mounts = {"/var/lib/d": "other/d"})
    return [db, ok, bad, under, seed]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s)
x = test("x", inputs = [], stand = stand, steps = [s], measures = [m], run = run)
`

// Publication names every mount of a disk the role lacks, for a service and
// for a job alike; a mount of the role's own disk passes.
func TestMountsNameTheRolesDisks(t *testing.T) {
	t.Parallel()

	in := evaluate(t, mountSrc, false, true)
	diags := Run(context.Background(), in)

	var refused []string
	for _, d := range diags {
		if d.Code == CodeMountDisk {
			refused = append(refused, d.Params["kind"]+"/"+d.Params["key"]+"/"+d.Params["disk"])
		}
	}

	require.Equal(t, []string{"service/bad/other", "job/seed/other"}, refused)
	require.Contains(t, codes(diags), CodeMountOverlap, "a mount under another mount of the role is named")
}

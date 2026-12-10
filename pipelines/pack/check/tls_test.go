package check

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// tlsSrc declares a node and a client of a TLS group that has a node, and
// a client of a group that has none.
const tlsSrc = `
pack(name = "acme/x", version = "0.1.0", abi = 1, exports = ["x.star"])
s = step("run", expected = minutes(1))
m = measure("m", unit = "ms", better = "lower")
def stand(i, env):
    db = role("db")
    node = service("node", on = db.first(), image = "x", tls = tls("cluster", "/certs"))
    client = service("client", on = db.rest(), image = "x", after = [node], tls = tls("cluster", "/certs", user = "root"))
    lonely = job("lonely", on = db.rest(), image = "x", cmd = ["true"], after = [client], tls = tls("clients", "/certs", user = "root"))
    return [db, node, client, lonely]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s)
x = test("x", inputs = [], stand = stand, steps = [s], measures = [m], run = run)
`

// A TLS group needs a node: its authority is made on one, so a group of
// clients alone is named at publication, not after the machines exist.
func TestATLSGroupNeedsANode(t *testing.T) {
	t.Parallel()

	in := evaluate(t, tlsSrc, false, true)
	diags := Run(context.Background(), in)

	var lonely []string
	for _, d := range diags {
		if d.Code == CodeTLSGroup {
			lonely = append(lonely, d.Params["kind"]+"/"+d.Params["name"]+"/"+d.Params["group"])
		}
	}

	require.Equal(t, []string{"job/lonely/clients"}, lonely)
}

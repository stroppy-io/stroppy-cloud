package bind

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// portsSrc is a stand of two services on machines of one role; the
// placeholders are their selectors and ports.
const portsSrc = `
s = step("run", expected = minutes(1))
m = measure("m", unit = "ms", better = "lower")
def stand(i, env):
    db = role("db", count = 2)
    one = service("one", on = ONE_ON, image = "x", ports = [5432, 8008])
    two = service("two", on = TWO_ON, image = "x", ports = TWO_PORTS, scrape = TWO_SCRAPE)
    return [db, one, two]
def run(ctx, i, st):
    ctx.sleep(seconds(0), step = s)
x = test("x", inputs = [], stand = stand, steps = [s], measures = [m], run = run)
`

// Containers share the host's network: two services listening on one port
// of one machine, or one on the platform's own exporter port, cannot both
// start, and the launch is refused before anything is created.
func TestPortConflicts(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, one, two, ports, scrape string
		conflict                      bool
	}{
		{"one port on one machine", "db.first()", "db.first()", "[8008]", "None", true},
		{"a role over a machine of it", "db", "db.first()", "[5432]", "None", true},
		{"the platform's exporter port", "db.first()", "db.at(1)", "[9100]", "None", true},
		{"a metrics port on the exporter's", "db.first()", "db.at(1)", "[6432]", `":9100/metrics"`, true},
		{"a metrics port on another service's", "db.first()", "db.first()", "[6432]", `":8008/metrics"`, true},
		{"one port on different machines", "db.first()", "db.at(1)", "[5432]", "None", false},
		{"different ports on one machine", "db.first()", "db.first()", "[6432]", `":9187/metrics"`, false},
		{"a metrics path on its own port", "db.first()", "db.first()", "[6432]", `"/metrics"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			src := strings.NewReplacer("ONE_ON", tc.one, "TWO_ON", tc.two, "TWO_PORTS", tc.ports, "TWO_SCRAPE", tc.scrape).Replace(portsSrc)
			l, _ := loadedSrc(t, src)

			_, err := Bind(l.Thread, l.Test, l.Inputs, profile, spec.DefaultLineup(), nil, spec.Binding{}, 100)
			if tc.conflict {
				require.ErrorIs(t, err, ErrPortConflict)

				return
			}

			require.NoError(t, err)
		})
	}
}

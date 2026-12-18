package packs_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// The run table of a benchmark shows the tail latency and the errors beside
// the result, as v0.7's did: a run is compared on them without opening it.
func TestWorkloadRowsShowTailLatencyAndErrors(t *testing.T) {
	t.Parallel()

	for _, address := range []string{
		"stroppy/postgres-tpcc@v0/tpcc",
		"stroppy/postgres-tpcb@v0/tpcb_mariadb",
		"stroppy/simple@v0/simple_cockroach",
	} {
		t.Run(address, func(t *testing.T) {
			t.Parallel()

			raw, err := json.Marshal(manifestOf(t, address).Pages["row"])
			require.NoError(t, err)

			var row struct {
				Children []struct {
					Params struct {
						Column string `json:"column"`
					} `json:"params"`
				} `json:"children"`
			}
			require.NoError(t, json.Unmarshal(raw, &row), "%s", raw)

			var columns []string
			for _, cell := range row.Children {
				columns = append(columns, cell.Params.Column)
			}
			require.Subset(t, columns, []string{"result", "p99", "errors"}, "%s", raw)
		})
	}
}

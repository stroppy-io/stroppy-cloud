package packs_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

// stroppyName is a stroppy series name, or a label stroppy puts only on its
// own OTLP series (stroppy_role on a host series matches nothing).
var stroppyName = regexp.MustCompile(`stroppy_[a-z0-9_]+`)

// Every stroppy name in a test's metric expressions — measure series, page
// sources, Metrics-tab picks — is a series stroppy writes: a renamed series
// left the latency percentiles and the database CPU empty, and nothing said so.
func TestMetricExpressionsNameStroppysSeries(t *testing.T) {
	t.Parallel()

	known := stroppySeries(t)
	entries, err := os.ReadDir("stroppy")
	require.NoError(t, err)

	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasSuffix(entry.Name(), "@v0") {
			continue
		}

		path := "stroppy/" + entry.Name()
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			pkg, err := version.ParseModule(path)
			require.NoError(t, err)
			files, err := resolve.ReadDir(filepath.FromSlash(path))
			require.NoError(t, err)
			resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: "."}, pkg, files, nil)
			require.NoError(t, err)
			report, err := host.New(provider.Builtin(), host.DefaultLimits(), nil).Evaluate(t.Context(), resolved.Closure, pkg)
			require.NoError(t, err)

			for _, test := range report.Tests {
				for _, expr := range metricExprs(t, test) {
					for _, name := range stroppyName.FindAllString(expr, -1) {
						require.Contains(t, known, name, "%s: %s names no series stroppy writes: %s", path, test.Key, expr)
					}
				}
			}
		})
	}
}

func stroppySeries(t *testing.T) map[string]bool {
	t.Helper()

	file, err := os.Open(filepath.Join("testdata", "stroppy-series.txt"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, file.Close()) })

	known := map[string]bool{}
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		if line := lines.Text(); line != "" && !strings.HasPrefix(line, "#") {
			known[line] = true
		}
	}
	require.NoError(t, lines.Err())

	return known
}

// metricExprs are the test's picks and every metric source in its manifest.
func metricExprs(t *testing.T, test *abi.TestManifest) []string {
	t.Helper()

	var exprs []string
	for _, pick := range test.Metrics {
		exprs = append(exprs, pick.Name, pick.Expr)
	}

	raw, err := json.Marshal(test)
	require.NoError(t, err)
	var tree any
	require.NoError(t, json.Unmarshal(raw, &tree))

	var walk func(node any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if value["kind"] == abi.SrcMetric {
				if expr, ok := value["expr"].(string); ok {
					exprs = append(exprs, expr)
				}
			}
			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(tree)

	return exprs
}

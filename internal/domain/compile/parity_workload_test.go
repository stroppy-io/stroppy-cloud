package compile_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	packctx "github.com/stroppy-io/stroppy-cloud/pipelines/pack/ctx"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/resolve"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
	"github.com/stroppy-io/stroppy-cloud/pipelines/stroppycfg"
)

func loadParityWorkload(t *testing.T, address, key string, inputs map[string]any) *host.Loaded {
	t.Helper()

	root := filepath.Join("..", "..", "..", "packs")
	pkg, err := version.ParseModule(address)
	require.NoError(t, err)
	files, err := resolve.ReadDir(filepath.Join(root, pkg.String()))
	require.NoError(t, err)
	resolved, err := resolve.Resolve(t.Context(), resolve.DirSource{Root: root}, pkg, files, nil)
	require.NoError(t, err)
	h := host.New(provider.Builtin(), host.DefaultLimits(), nil)
	loaded, err := h.Load(t.Context(), resolved.Closure, pkg, key, inputs)
	require.NoError(t, err)
	t.Cleanup(loaded.Stop)

	return loaded
}

func TestWorkloadExpectedMatchesSegmentBudget(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, warmup, duration string
	}{
		{name: "warmup and measure", warmup: "7s", duration: "43s"},
		{name: "measure only", warmup: "0s", duration: "2m"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			loaded := loadParityWorkload(t, "stroppy/postgres-tpcc@v0", "tpcc", map[string]any{
				"warehouses": 64, "warmup": tc.warmup, "duration": tc.duration,
			})
			expected := workloadBudget(t, loaded)
			started := time.Unix(1_800_000_000, 0)
			legacy := run.Run{
				Status: run.StatusRunning,
				State:  run.State{Phases: []run.PhaseState{{ID: run.PhaseWorkload, StartedAt: &started}}},
				Snapshot: run.Snapshot{Workload: library.WorkloadSpec{Segments: []json.RawMessage{
					legacyWorkloadSegment(t, tc.warmup, tc.duration),
				}}},
			}
			legacyEnd := legacy.ExpectedFinishAt(started)
			require.NotNil(t, legacyEnd)
			require.Equal(t, *legacyEnd, started.Add(expected))
		})
	}
}

func legacyWorkloadSegment(t *testing.T, warmup, duration string) json.RawMessage {
	t.Helper()

	raw, err := json.Marshal(map[string]any{
		"name": "tpcc", "warmup": warmup, "run": map[string]string{"duration": duration},
	})
	require.NoError(t, err)

	return raw
}

func workloadBudget(t *testing.T, loaded *host.Loaded) time.Duration {
	t.Helper()

	var total time.Duration
	for _, step := range loaded.Test.Steps {
		value := step.Expected
		if value == nil || builtins.IsNone(value) {
			continue
		}
		if fn, ok := value.(starlark.Callable); ok {
			var err error
			value, err = starlark.Call(loaded.Thread, fn, starlark.Tuple{loaded.Inputs}, nil)
			require.NoError(t, err, "step %s", step.Key)
		}
		duration, ok := builtins.AsDuration(value)
		require.True(t, ok, "step %s returns a duration", step.Key)
		total += duration
	}

	return total
}

func TestWorkloadRecordedTotalsMatchResultHeadline(t *testing.T) {
	t.Parallel()

	const address = "stroppy/postgres-tpcc@v0"
	loaded := loadParityWorkload(t, address, "tpcc", nil)
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "pipelines", "stroppycfg", "testdata", "run-report-v4.json"))
	require.NoError(t, err)
	doc, parsed, err := stroppycfg.ParseReport(raw)
	require.NoError(t, err)
	segments := []spec.SegmentResult{{
		Name: "tpcc", Status: spec.SegmentCompleted, Metrics: parsed.Metrics, Errors: parsed.Errors,
		Compliance: parsed.Compliance, Steps: doc.Timings(), Workers: doc.Workers(),
	}}
	headline := run.ResultHeadline(spec.Result{
		Segments: segments, Summary: stroppycfg.Headline(segments), Metrics: stroppycfg.MergeMetrics(segments),
	})

	fake := runParityWorkload(t, loaded, raw)
	require.Contains(t, fake.Saved(), "report")
	require.Len(t, fake.Records(), 1, "record all totals in one milestone")
	recorded := fake.Records()[0]
	for _, key := range []string{"tpmc", "tps", "qps", "errors", "load_duration_seconds", "latency_p50_ms", "latency_p95_ms", "latency_p99_ms"} {
		require.Contains(t, headline, key)
		require.Contains(t, recorded, key)
		number, ok := starlark.AsFloat(recorded[key])
		require.True(t, ok, "%s is numeric", key)
		require.InDelta(t, headline[key], number, 1e-9, key)
	}
}

// An unfinished measurement still has operational totals, but no TPC score.
// Never substitute throughput or a score from an unsupported report version.
func TestWorkloadRecordsOnlyReportedTPCScore(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, payload string }{
		{"absent", `[]`},
		{"unsupported schema", `[{"kind":"tpcc.compliance","schema":2,"status":"ok","data":{"tpm_c":12}}]`},
		{"failed", `[{"kind":"tpcc.compliance","schema":1,"status":"failed","data":{"tpm_c":12}}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			loaded := loadParityWorkload(t, "stroppy/postgres-tpcc@v0", "tpcc", nil)
			report := []byte(`{"schema":4,"kind":"run","workload":"tpcc/tx","metrics":{"queries_per_second":{"total":0}},"errors":{},"workload_reports":` + tc.payload + `}`)
			fake := runParityWorkload(t, loaded, report)
			require.Len(t, fake.Records(), 1)
			values := fake.Records()[0]
			require.NotContains(t, values, "tpmc")
			require.NotContains(t, values, "efficiency")
			require.Contains(t, values, "qps")
		})
	}
}

func runParityWorkload(t *testing.T, loaded *host.Loaded, report []byte) *packctx.Fake {
	t.Helper()

	bound, err := bind.Bind(loaded.Thread, loaded.Test, loaded.Inputs, bind.Profile{
		Provider: "yandex", Name: "parity", Region: "ru-central1-a", DiskClasses: map[string]string{"ssd": "network-ssd"},
	}, spec.DefaultLineup(), nil, spec.Binding{}, 100)
	require.NoError(t, err)
	for _, machine := range bound.All {
		machine.Value.IP = "192.0.2.1"
	}
	bound.RefreshStand()
	fake := packctx.NewFake()
	fake.Files["/out/report.json"] = string(report)
	ctx, err := fake.Value()
	require.NoError(t, err)
	_, err = starlark.Call(loaded.Thread, loaded.Test.Run, starlark.Tuple{ctx, loaded.Inputs, bound.St}, nil)
	require.NoError(t, err)

	return fake
}

func TestWorkloadQPSSeriesUsesLegacySamples(t *testing.T) {
	t.Parallel()

	loaded := loadParityWorkload(t, "stroppy/postgres-tpcc@v0", "tpcc", nil)
	for _, old := range catalog.Metrics() {
		if old.Key != "queries_per_second" {
			continue
		}
		for _, measure := range loaded.Test.Measures {
			if measure.Key != run.HeadlineQPS {
				continue
			}
			series, ok := builtins.AsPayload[*abi.Source](measure.Series)
			require.True(t, ok)
			// QPSSeries scopes the catalog selector to the run then sums the
			// runner samples by timestamp. Push only that sum to Victoria.
			require.Equal(t, "sum("+observe.KeyExpr(old, observe.Scope{})+")", series.Expr)
			require.Empty(t, measure.By)

			return
		}
	}

	t.Fatal("missing legacy query-rate series or pack qps measure")
}

package decl

import (
	"fmt"
	"time"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// Pages: every surface's effective widget tree (the declared one or the
// documented default of §13.1) and the manifest of a test.

// Default widget kinds of the surfaces.
const (
	kindRow       = "row"
	kindInputs    = "inputs"
	kindCard      = "card"
	kindInput     = "input"
	kindSparkline = "sparkline"

	// rowMeasures is how many measures the default row shows: the value and
	// the sparkline of each.
	rowMeasures = 2
)

// Effective returns the widget tree of every surface with defaults applied.
func Effective(test *abi.Test) (map[string]*abi.Widget, error) {
	out := map[string]*abi.Widget{}

	// results is the effective results page: the default until the package
	// declares its own; report and compare default to it (§13.1).
	results := defaultResults(test)

	for _, surface := range abi.Surfaces() {
		value := test.Pages.Get(surface)

		var (
			wid *abi.Widget
			err error
		)

		switch {
		case !builtins.IsNone(value):
			wid, err = WidgetOf(value)
		case surface == "row":
			wid = defaultRow(test)
		case surface == "results", surface == "report", surface == "compare":
			wid = results
		case surface == "overview":
			wid = &abi.Widget{Kind: kindSection, Key: "overview"}
		case surface == "sidebar":
			keys := make([]string, 0, len(test.Inputs))
			for _, input := range test.Inputs {
				keys = append(keys, input.Key)
			}

			wid = &abi.Widget{Kind: kindInputs, Params: map[string]any{"keys": keys}}
		case surface == "card":
			wid = &abi.Widget{Kind: kindCard}
		case surface == "tile":
			wid = firstMeasure(test)
		}

		if err != nil {
			return nil, fmt.Errorf("pages.%s: %w", surface, err)
		}

		if surface == abi.SurfaceResults {
			results = wid
		}

		out[surface] = wid
	}

	return out, nil
}

// IsDefault reports whether a surface takes its default (the package
// did not declare it).
func IsDefault(test *abi.Test, surface string) bool {
	return builtins.IsNone(test.Pages.Get(surface))
}

// defaultRow is the first two measures: value and sparkline.
func defaultRow(test *abi.Test) *abi.Widget {
	wid := &abi.Widget{Kind: kindGrid}

	for i, measure := range test.Measures {
		if i >= rowMeasures {
			break
		}

		wid.Children = append(wid.Children, statWidget(measure))
		if measure.Series != nil {
			wid.Children = append(wid.Children, sparklineWidget(measure))
		}
	}

	return wid
}

// defaultResults is every measure: a stat each, then a chart per series.
func defaultResults(test *abi.Test) *abi.Widget {
	grid := &abi.Widget{Kind: kindGrid}

	var charts []*abi.Widget

	for _, measure := range test.Measures {
		grid.Children = append(grid.Children, statWidget(measure))
		if measure.Series != nil {
			charts = append(charts, &abi.Widget{
				Kind: kindChart, Key: measure.Key, Sources: []*abi.Source{seriesOf(measure)},
			})
		}
	}

	wid := &abi.Widget{Kind: kindSection, Key: "results", Children: []*abi.Widget{grid}}
	wid.Children = append(wid.Children, charts...)

	return wid
}

func firstMeasure(test *abi.Test) *abi.Widget {
	if len(test.Measures) == 0 {
		return &abi.Widget{Kind: kindStat}
	}

	return statWidget(test.Measures[0])
}

func statWidget(measure *abi.Measure) *abi.Widget {
	return &abi.Widget{Kind: kindStat, Key: measure.Key, Sources: []*abi.Source{valueOf(measure)}}
}

func sparklineWidget(measure *abi.Measure) *abi.Widget {
	return &abi.Widget{Kind: kindSparkline, Key: measure.Key, Sources: []*abi.Source{seriesOf(measure)}}
}

func valueOf(measure *abi.Measure) *abi.Source {
	return &abi.Source{Kind: abi.SrcMeasureValue, Measure: measure.Key}
}

func seriesOf(measure *abi.Measure) *abi.Source {
	return &abi.Source{Kind: abi.SrcMeasureSeries, Measure: measure.Key}
}

// WidgetOf converts a widget value (a list of inputs for the sidebar, a
// column -> widget dict for a row) to the plain tree.
func WidgetOf(value starlark.Value) (*abi.Widget, error) {
	if wid, ok := builtins.AsPayload[*abi.Widget](value); ok {
		return wid, nil
	}

	if input, ok := builtins.AsPayload[*abi.Input](value); ok {
		return &abi.Widget{Kind: kindInput, Key: input.Key}, nil
	}

	switch val := value.(type) {
	case *starlark.Dict:
		wid := &abi.Widget{Kind: kindRow}

		for _, item := range val.Items() {
			child, err := WidgetOf(item[1])
			if err != nil {
				return nil, err
			}

			if child.Params == nil {
				child.Params = map[string]any{}
			}

			child.Params["column"] = columnKey(item[0])
			wid.Children = append(wid.Children, child)
		}

		return wid, nil
	case *starlark.List:
		wid := &abi.Widget{Kind: kindGrid}

		for i := range val.Len() {
			child, err := WidgetOf(val.Index(i))
			if err != nil {
				return nil, err
			}

			wid.Children = append(wid.Children, child)
		}

		return wid, nil
	}

	return nil, fmt.Errorf("got %s: %w", value.Type(), errWantWidget)
}

// columnKey names a row's column: a column object by its key.
func columnKey(value starlark.Value) string {
	if declared, ok := builtins.AsObject(value, abi.TColumn); ok {
		return declared.Key()
	}

	return Text(value)
}

// ManifestOf projects the test to its plain manifest.
func ManifestOf(test *abi.Test) (*abi.TestManifest, error) {
	if test.Schema == nil {
		return nil, fmt.Errorf("test %q: %w", test.Key, errFormNotBuilt)
	}

	manifest := &abi.TestManifest{
		Key: test.Key, Module: test.Module, Pack: test.Pack, HasRun: test.Run != nil,
		System: test.System,
	}
	if test.Score != nil {
		manifest.Score = test.Score.Key
	}

	raw, err := SchemaJSON(test)
	if err != nil {
		return nil, err
	}

	manifest.Schema = raw

	if manifest.Inputs, err = manifestInputs(test); err != nil {
		return nil, err
	}

	manifest.Steps = manifestSteps(test)

	if manifest.Measures, err = manifestMeasures(test); err != nil {
		return nil, err
	}

	for _, alert := range test.Alerts {
		manifest.Alerts = append(manifest.Alerts, abi.AlertM{
			Key: alert.Key, Measure: alert.Measure.Key, Above: alert.Above, Below: alert.Below,
			Level: alert.Level, Hold: alert.Hold.String(),
		})
	}

	for _, file := range test.Files {
		manifest.Files = append(manifest.Files, abi.FileM{Key: file.Key, Kind: file.Kind})
	}

	for _, failure := range test.Failures {
		manifest.Failures = append(manifest.Failures, abi.KeyedM{Key: failure.Key, Params: failure.Params})
	}

	for _, refusal := range test.Refusals {
		entry := abi.RefusalM{KeyedM: abi.KeyedM{Key: refusal.Key, Params: refusal.Params}}
		if refusal.Field != nil {
			entry.Field = refusal.Field.Key
		}

		manifest.Refusals = append(manifest.Refusals, entry)
	}

	if manifest.Ranks, err = manifestRanks(test); err != nil {
		return nil, err
	}

	for _, pick := range test.Metrics {
		manifest.Metrics = append(manifest.Metrics, abi.PickM{
			Key: pick.Key, Name: pick.Name, Expr: pick.Expr, Fn: pick.Fn, By: pick.By, Agg: pick.Agg,
		})
	}

	for _, rule := range test.Rules {
		manifest.Rules = append(manifest.Rules, *rule)
	}

	if manifest.Pages, err = Effective(test); err != nil {
		return nil, err
	}

	return manifest, nil
}

// manifestInputs is every input with its default as a plain value.
func manifestInputs(test *abi.Test) ([]abi.InputM, error) {
	var out []abi.InputM

	for _, input := range test.Inputs {
		entry := abi.InputM{Key: input.Key, Kind: input.Kind, When: input.When, Facet: input.Facet}
		if input.Owner != "" {
			entry.Owner, entry.Paths = input.Owner, input.Paths()
		}

		if input.HasDef {
			plain, err := builtins.GoValue(input.Def)
			if err != nil {
				return nil, fmt.Errorf("input %q: %w", input.Key, err)
			}

			entry.Default = jsonDurations(plain)
		}

		out = append(out, entry)
	}

	return out, nil
}

// jsonDurations writes the durations of a value, at any depth, as their
// text (1m30s): the form the launch form reads.
func jsonDurations(value any) any {
	switch typed := value.(type) {
	case time.Duration:
		return typed.String()
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = jsonDurations(item)
		}

		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = jsonDurations(item)
		}

		return out
	}

	return value
}

// manifestSteps is every step with its expected duration or "fn".
func manifestSteps(test *abi.Test) []abi.StepM {
	out := make([]abi.StepM, 0, len(test.Steps))

	for _, step := range test.Steps {
		entry := abi.StepM{Key: step.Key, Progress: step.Progress != nil}
		if d, ok := builtins.AsDuration(step.Expected); ok {
			entry.Expected = d.String()
		} else if !builtins.IsNone(step.Expected) {
			entry.Expected = "fn"
		}

		out = append(out, entry)
	}

	return out
}

// manifestMeasures is every measure with its series source and result.
func manifestMeasures(test *abi.Test) ([]abi.MeasureM, error) {
	out := make([]abi.MeasureM, 0, len(test.Measures))

	for _, measure := range test.Measures {
		entry := abi.MeasureM{Key: measure.Key, Unit: measure.Unit, Better: measure.Better, By: measure.By}

		if measure.Series != nil {
			src, err := measureSeries(measure)
			if err != nil {
				return nil, err
			}

			entry.Series = src
		}

		if measure.Result != nil {
			entry.Result, entry.Over = measure.Result.Fn, measure.Result.Over.Key
		}

		out = append(out, entry)
	}

	return out, nil
}

// measureSeries reads a measure's series: a source, or the series of the
// measure it refers to.
func measureSeries(measure *abi.Measure) (*abi.Source, error) {
	if src, ok := builtins.AsPayload[*abi.Source](measure.Series); ok {
		return src, nil
	}

	other, isMeasure := builtins.AsPayload[*abi.Measure](measure.Series)
	if !isMeasure {
		return nil, fmt.Errorf("measure %q: series: got %s: %w", measure.Key, measure.Series.Type(), errWantSource)
	}

	return seriesOf(other), nil
}

// manifestRanks is every rank with its compare_by and partition named.
func manifestRanks(test *abi.Test) ([]abi.RankM, error) {
	out := make([]abi.RankM, 0, len(test.Ranks))

	for _, rank := range test.Ranks {
		entry := abi.RankM{Key: rank.Key, Measure: rank.Measure.Key, Aggregate: rank.Aggregate}

		for _, value := range rank.CompareBy {
			name, err := referenced(value)
			if err != nil {
				return nil, fmt.Errorf("rank %q: compare_by: %w", rank.Key, err)
			}

			entry.CompareBy = append(entry.CompareBy, name)
		}

		for _, value := range rank.Partition {
			name, err := referenced(value)
			if err != nil {
				return nil, fmt.Errorf("rank %q: partition: %w", rank.Key, err)
			}

			entry.Partition = append(entry.Partition, name)
		}

		out = append(out, entry)
	}

	return out, nil
}

// referenced names an input or a label object.
func referenced(value starlark.Value) (string, error) {
	if declared, ok := value.(*builtins.Object); ok {
		switch payload := declared.Payload().(type) {
		case *abi.Input:
			return payload.Key, nil
		case *abi.Label:
			return payload.Name, nil
		}
	}

	return "", fmt.Errorf("got %s: %w", value.Type(), errWantReference)
}

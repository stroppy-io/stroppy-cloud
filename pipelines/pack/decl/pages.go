package decl

import (
	"fmt"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
)

// Pages: every surface's effective widget tree (the declared one or the
// documented default of §13.1) and the manifest of a test.

// Effective returns the widget tree of every surface with defaults applied.
func Effective(t *abi.Test) (map[string]*abi.Widget, error) {
	out := map[string]*abi.Widget{}
	results := defaultResults(t)
	for _, s := range abi.Surfaces {
		v := t.Pages.Get(s)
		var w *abi.Widget
		var err error
		switch {
		case !builtins.IsNone(v):
			w, err = WidgetOf(v)
		case s == "row":
			w = defaultRow(t)
		case s == "results", s == "report":
			w = results
		case s == "overview":
			w = &abi.Widget{Kind: "section", Key: "overview"}
		case s == "sidebar":
			keys := make([]string, 0, len(t.Inputs))
			for _, in := range t.Inputs {
				keys = append(keys, in.Key)
			}
			w = &abi.Widget{Kind: "inputs", Params: map[string]any{"keys": keys}}
		case s == "card":
			w = &abi.Widget{Kind: "card"}
		case s == "tile":
			w = firstMeasure(t)
		case s == "compare":
			w = &abi.Widget{Kind: "compare_auto"}
		}
		if err != nil {
			return nil, fmt.Errorf("pages.%s: %w", s, err)
		}
		out[s] = w
	}
	return out, nil
}

// IsDefault reports whether a surface takes its default (the package
// did not declare it).
func IsDefault(t *abi.Test, surface string) bool {
	return builtins.IsNone(t.Pages.Get(surface))
}

// defaultRow is the first two measures: value and sparkline.
func defaultRow(t *abi.Test) *abi.Widget {
	w := &abi.Widget{Kind: "grid"}
	for _, m := range t.Measures {
		if len(w.Children) >= 4 {
			break
		}
		w.Children = append(w.Children, stat(m))
		if m.Series != nil {
			w.Children = append(w.Children, sparkline(m))
		}
	}
	return w
}

// defaultResults is every measure: a stat each, then a chart per series.
func defaultResults(t *abi.Test) *abi.Widget {
	grid := &abi.Widget{Kind: "grid"}
	var charts []*abi.Widget
	for _, m := range t.Measures {
		grid.Children = append(grid.Children, stat(m))
		if m.Series != nil {
			charts = append(charts, &abi.Widget{Kind: "chart", Key: m.Key, Sources: []*abi.Source{seriesOf(m)}})
		}
	}
	w := &abi.Widget{Kind: "section", Key: "results", Children: []*abi.Widget{grid}}
	w.Children = append(w.Children, charts...)
	return w
}

func firstMeasure(t *abi.Test) *abi.Widget {
	if len(t.Measures) == 0 {
		return &abi.Widget{Kind: "stat"}
	}
	return stat(t.Measures[0])
}

func stat(m *abi.Measure) *abi.Widget {
	return &abi.Widget{Kind: "stat", Key: m.Key, Sources: []*abi.Source{valueOf(m)}}
}

func sparkline(m *abi.Measure) *abi.Widget {
	return &abi.Widget{Kind: "sparkline", Key: m.Key, Sources: []*abi.Source{seriesOf(m)}}
}

func valueOf(m *abi.Measure) *abi.Source {
	return &abi.Source{Kind: abi.SrcMeasureValue, Measure: m.Key}
}

func seriesOf(m *abi.Measure) *abi.Source {
	return &abi.Source{Kind: abi.SrcMeasureSeries, Measure: m.Key}
}

// WidgetOf converts a widget value (a list of inputs for the sidebar, a
// column -> widget dict for a row) to the plain tree.
func WidgetOf(v starlark.Value) (*abi.Widget, error) {
	if w, ok := builtins.AsPayload[*abi.Widget](v); ok {
		return w, nil
	}
	if in, ok := builtins.AsObject(v, abi.TInput); ok {
		if p, ok := builtins.AsPayload[*abi.Input](in); ok {
			return &abi.Widget{Kind: "input", Key: p.Key}, nil
		}
	}
	switch x := v.(type) {
	case *starlark.Dict:
		w := &abi.Widget{Kind: "row"}
		for _, kv := range x.Items() {
			c, err := WidgetOf(kv[1])
			if err != nil {
				return nil, err
			}
			if c.Params == nil {
				c.Params = map[string]any{}
			}
			c.Params["column"] = columnKey(kv[0])
			w.Children = append(w.Children, c)
		}
		return w, nil
	case *starlark.List:
		w := &abi.Widget{Kind: "grid"}
		for i := range x.Len() {
			c, err := WidgetOf(x.Index(i))
			if err != nil {
				return nil, err
			}
			w.Children = append(w.Children, c)
		}
		return w, nil
	}
	return nil, fmt.Errorf("got %s, want a widget, an input or a list of them", v.Type())
}

// columnKey names a row's column: a column object by its key.
func columnKey(v starlark.Value) string {
	if o, ok := builtins.AsObject(v, abi.TColumn); ok {
		return o.Key()
	}
	return v.String()
}

// ManifestOf projects the test to its plain manifest.
func ManifestOf(t *abi.Test) (*abi.TestManifest, error) {
	if t.Schema == nil {
		return nil, fmt.Errorf("test %q: form not built", t.Key)
	}
	m := &abi.TestManifest{Key: t.Key, Module: t.Module, Pack: t.Pack, HasRun: t.Run != nil}
	raw, err := SchemaJSON(t)
	if err != nil {
		return nil, err
	}
	m.Schema = raw
	for _, in := range t.Inputs {
		im := abi.InputM{Key: in.Key, Kind: in.Kind, When: in.When}
		if in.HasDef {
			if im.Default, err = builtins.Go(in.Def); err != nil {
				if d, ok := builtins.AsDuration(in.Def); ok {
					im.Default = d.String()
				} else {
					return nil, fmt.Errorf("input %q: %w", in.Key, err)
				}
			}
		}
		m.Inputs = append(m.Inputs, im)
	}
	for _, s := range t.Steps {
		sm := abi.StepM{Key: s.Key, Progress: s.Progress != nil}
		if d, ok := builtins.AsDuration(s.Expected); ok {
			sm.Expected = d.String()
		} else if !builtins.IsNone(s.Expected) {
			sm.Expected = "fn"
		}
		m.Steps = append(m.Steps, sm)
	}
	for _, x := range t.Measures {
		mm := abi.MeasureM{Key: x.Key, Unit: x.Unit, Better: x.Better, By: x.By}
		if x.Series != nil {
			if o, ok := builtins.AsObject(x.Series, abi.TSource); ok {
				src, err := of[*abi.Source](o)
				if err != nil {
					return nil, err
				}
				mm.Series = src
			} else if o, ok := x.Series.(*builtins.Object); ok && o.Type() == abi.TMeasure {
				m, err := of[*abi.Measure](o)
				if err != nil {
					return nil, err
				}
				mm.Series = seriesOf(m)
			} else {
				return nil, fmt.Errorf("measure %q: series: got %s", x.Key, x.Series.Type())
			}
		}
		if x.Result != nil {
			mm.Result, mm.Over = x.Result.Fn, x.Result.Over.Key
		}
		m.Measures = append(m.Measures, mm)
	}
	for _, x := range t.Alerts {
		m.Alerts = append(m.Alerts, abi.AlertM{Key: x.Key, Measure: x.Measure.Key, Above: x.Above, Below: x.Below, Level: x.Level, Hold: x.Hold.String()})
	}
	for _, x := range t.Files {
		m.Files = append(m.Files, abi.FileM{Key: x.Key, Kind: x.Kind})
	}
	for _, x := range t.Failures {
		m.Failures = append(m.Failures, abi.KeyedM{Key: x.Key, Params: x.Params})
	}
	for _, x := range t.Refusals {
		rm := abi.RefusalM{KeyedM: abi.KeyedM{Key: x.Key, Params: x.Params}}
		if x.Field != nil {
			rm.Field = x.Field.Key
		}
		m.Refusals = append(m.Refusals, rm)
	}
	for _, x := range t.Ranks {
		rm := abi.RankM{Key: x.Key, Measure: x.Measure.Key, Aggregate: x.Aggregate}
		for _, v := range x.CompareBy {
			name, err := referenced(v)
			if err != nil {
				return nil, fmt.Errorf("rank %q: compare_by: %w", x.Key, err)
			}
			rm.CompareBy = append(rm.CompareBy, name)
		}
		for _, v := range x.Partition {
			name, err := referenced(v)
			if err != nil {
				return nil, fmt.Errorf("rank %q: partition: %w", x.Key, err)
			}
			rm.Partition = append(rm.Partition, name)
		}
		m.Ranks = append(m.Ranks, rm)
	}
	for _, r := range t.Rules {
		m.Rules = append(m.Rules, *r)
	}
	if m.Pages, err = Effective(t); err != nil {
		return nil, err
	}
	return m, nil
}

// referenced names an input or a label object.
func referenced(v starlark.Value) (string, error) {
	if o, ok := v.(*builtins.Object); ok {
		switch p := o.Payload().(type) {
		case *abi.Input:
			return p.Key, nil
		case *abi.Label:
			return p.Name, nil
		}
	}
	return "", fmt.Errorf("got %s, want an input or a platform label", v.Type())
}

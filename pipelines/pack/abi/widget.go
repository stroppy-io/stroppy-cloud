package abi

import "encoding/json"

// Plain (Starlark-free) projections of pages and sources: what the manifest
// stores and the renderer reads.

// Source kinds.
const (
	SrcMetric        = "metric"
	SrcCEL           = "cel"
	SrcLogCounts     = "log_counts"
	SrcMeasureValue  = "measure_value"
	SrcMeasureSeries = "measure_series"
	SrcFile          = "file"
)

// Source is a data source of a widget or a measure.
type Source struct {
	Kind    string            `json:"kind"`
	Expr    string            `json:"expr,omitempty"`
	Path    string            `json:"path,omitempty"`
	By      []string          `json:"by,omitempty"`
	Measure string            `json:"measure,omitempty"`
	File    string            `json:"file,omitempty"`
	Labels  map[string]string `json:"labels,omitempty"`
	// Placeholder is the name of a fmt's placeholder the source fills: a
	// fmt lists its remote dependencies here, never among its params.
	Placeholder string `json:"placeholder,omitempty"`
}

// Tab is one tab of a tabs widget.
type Tab struct {
	Key    string  `json:"key"`
	Widget *Widget `json:"widget"`
}

// Widget is a node of a page tree.
type Widget struct {
	Kind     string         `json:"kind"`
	Key      string         `json:"key,omitempty"`
	Params   map[string]any `json:"params,omitempty"`
	Field    map[string]any `json:"field,omitempty"`
	Sources  []*Source      `json:"sources,omitempty"`
	Children []*Widget      `json:"children,omitempty"`
	Tabs     []Tab          `json:"tabs,omitempty"`
}

// TestManifest is the plain projection of a test: what the registry stores
// as the version's manifest and what the UI, LSP and interpreter read.
type TestManifest struct {
	Pack     *Manifest          `json:"pack"`
	Schema   json.RawMessage    `json:"schema,omitempty"`
	Inputs   []InputM           `json:"inputs"`
	Steps    []StepM            `json:"steps"`
	Measures []MeasureM         `json:"measures"`
	Alerts   []AlertM           `json:"alerts"`
	Files    []FileM            `json:"files"`
	Failures []KeyedM           `json:"failures"`
	Refusals []RefusalM         `json:"refusals"`
	Ranks    []RankM            `json:"ranks"`
	Metrics  []PickM            `json:"metrics"`
	Rules    []Rule             `json:"rules"`
	Pages    map[string]*Widget `json:"pages"`
	// System is the name of the system under test in the run list.
	System string `json:"system,omitempty"`
	// Score is the key of the measure that is the test's score.
	Score string `json:"score,omitempty"`
	// OtherScores stand for it, in this order, in a run that did not record it.
	OtherScores []string `json:"other_scores,omitempty"`
	HasRun      bool     `json:"has_run"`
	HasRefusals bool     `json:"-"`
}

// PickM is a metric the Metrics tab of a run opens with.
type PickM struct {
	Key  string   `json:"key"`
	Name string   `json:"name,omitempty"`
	Expr string   `json:"expr,omitempty"`
	Fn   string   `json:"fn,omitempty"`
	By   []string `json:"by,omitempty"`
	Agg  string   `json:"agg,omitempty"`
}

// InputM is an input of the manifest.
type InputM struct {
	Key     string `json:"key"`
	Kind    string `json:"kind"`
	When    string `json:"when,omitempty"`
	Default any    `json:"default,omitempty"`
	// Owner is the package that declared the input, Paths its text paths:
	// its own words are read from that package's locale.
	Owner string   `json:"owner,omitempty"`
	Paths []string `json:"paths,omitempty"`
	// Facet is what the input is in the run list; "" is not shown there.
	Facet string `json:"facet,omitempty"`
}

// StepM is a step of the manifest.
type StepM struct {
	Key      string `json:"key"`
	Expected string `json:"expected,omitempty"` // a duration, or "fn" when computed from inputs
	Progress bool   `json:"progress"`
}

// MeasureM is a measure of the manifest.
type MeasureM struct {
	Key    string   `json:"key"`
	Unit   string   `json:"unit"`
	Better string   `json:"better"`
	Series *Source  `json:"series,omitempty"`
	Result string   `json:"result,omitempty"`
	Over   string   `json:"over,omitempty"`
	By     []string `json:"by,omitempty"`
}

// AlertM is an alert of the manifest.
type AlertM struct {
	Key     string   `json:"key"`
	Measure string   `json:"measure"`
	Above   *float64 `json:"above,omitempty"`
	Below   *float64 `json:"below,omitempty"`
	Level   string   `json:"level"`
	Hold    string   `json:"hold"`
}

// FileM is a file of the manifest.
type FileM struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
}

// KeyedM is a key with parameter names.
type KeyedM struct {
	Key    string   `json:"key"`
	Params []string `json:"params,omitempty"`
}

// RefusalM is a refusal of the manifest.
type RefusalM struct {
	KeyedM
	Field string `json:"field,omitempty"`
}

// RankM is a rank of the manifest.
type RankM struct {
	Key       string   `json:"key"`
	Measure   string   `json:"measure"`
	Aggregate string   `json:"aggregate"`
	CompareBy []string `json:"compare_by,omitempty"`
	Partition []string `json:"partition,omitempty"`
}

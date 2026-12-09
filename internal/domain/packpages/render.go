package packpages

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const (
	maxTabs      = 64
	maxTabLength = 256
	maxNodes     = 1024
	maxDepth     = 48
	maxSources   = 128
	maxBatch     = 4 << 20
)

// RenderRequest chooses visible tabs and narrows the observed window.
type RenderRequest struct {
	Tabs   map[string]string `json:"tabs,omitempty"`
	Start  time.Time         `json:"start,omitzero"`
	End    time.Time         `json:"end,omitzero"`
	Locale string            `json:"locale,omitempty"`
}

// Range is the applied time window, never larger than the run's window.
type Range struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// Field is a browser data-frame column vector.
type Field struct {
	Name   string            `json:"name"`
	Type   string            `json:"type"`
	Unit   string            `json:"unit,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
	Values []any             `json:"values"`
}

// Frame holds columns of equal length.
type Frame struct {
	Name   string  `json:"name,omitempty"`
	Fields []Field `json:"fields"`
}

// FrameBatch is one unique declared source and its frames.
type FrameBatch struct {
	Source abi.Source `json:"source"`
	Frames []Frame    `json:"frames"`
	Status string     `json:"status,omitempty"`
}

// CheckOutcome deliberately distinguishes false from an unavailable verdict.
type CheckOutcome struct {
	Label string `json:"label,omitempty"`
	OK    *bool  `json:"ok,omitempty"`
}

// WidgetChecks attaches check outcomes to their widget path.
type WidgetChecks struct {
	Path  string         `json:"path"`
	Items []CheckOutcome `json:"items"`
}

// Locals contains the safe local substitutions of a pack page.
type Locals struct {
	Input map[string]string `json:"input,omitempty"`
	Label map[string]string `json:"label,omitempty"`
	Step  map[string]string `json:"step,omitempty"`
}

// RenderedPage is the read model for one surface of one run.
type RenderedPage struct {
	Widget *abi.Widget       `json:"widget,omitempty"`
	Frames []FrameBatch      `json:"frames"`
	Checks []WidgetChecks    `json:"checks"`
	Texts  map[string]string `json:"texts"`
	Locals Locals            `json:"locals"`
	Range  *Range            `json:"range,omitempty"`
}

type renderer struct {
	service  *Service
	snap     *snapshot
	request  RenderRequest
	page     RenderedPage
	measures map[string]abi.MeasureM
	rows     []ResultRow
	inputs   map[string]any
	bySource map[string]int
	nodes    int
	bytes    int
}

// Render resolves sources server-side from the pinned manifest, not from client-supplied descriptors.
func (s *Service) Render(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, surface string,
	req RenderRequest,
) (RenderedPage, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	snap, err := s.load(ctx, actor, tenantID, runID)
	if err != nil {
		return RenderedPage{}, err
	}

	if err := req.validate(surface); err != nil {
		return RenderedPage{}, err
	}

	state, err := s.renderer(ctx, &snap, surface, req, map[string]map[string]string{})
	if err != nil {
		return RenderedPage{}, err
	}

	if err := state.visit(ctx, state.page.Widget, surface, 0); err != nil {
		return RenderedPage{}, err
	}

	return state.page, nil
}

func (req RenderRequest) validate(surface string) error {
	if !slices.Contains(abi.Surfaces(), surface) {
		return errs.Invalid("unknown page surface").Because("invalid_pack_surface")
	}

	if req.Locale != "" && req.Locale != "en" && req.Locale != "ru" {
		return errs.Invalid("unknown page locale").Because("invalid_pack_locale")
	}

	if !req.Start.IsZero() && !req.End.IsZero() && !req.End.After(req.Start) {
		return errs.Invalid("end must be after start").Because("end_must_be_after_start")
	}

	if len(req.Tabs) > maxTabs {
		return limit("too many tab selections")
	}

	for key, value := range req.Tabs {
		if len(key) > maxTabLength || len(value) > maxTabLength {
			return limit("tab selection exceeds the size budget")
		}
	}

	return nil
}

// renderer prepares the read model of one surface; the texts of a test are
// read once per cache, so a set reads them once per pinned test.
func (s *Service) renderer(
	ctx context.Context, snap *snapshot, surface string, req RenderRequest, cache map[string]map[string]string,
) (*renderer, error) {
	measures := measuresOf(snap.test)

	rows, err := snap.resultRows(measures)
	if err != nil {
		return nil, err
	}

	texts, known := cache[snap.input.Test]
	if !known {
		if texts, err = s.texts(ctx, &snap.release, req.Locale); err != nil {
			return nil, err
		}

		texts = wordsOf(texts, snap.test.Key)

		cache[snap.input.Test] = texts
	}

	inputs, err := packrun.VisibleInputs(snap.test, snap.input.Inputs)
	if err != nil {
		return nil, err
	}

	page := RenderedPage{
		Widget: surfaceWidget(snap.widget(surface)), Frames: []FrameBatch{}, Checks: []WidgetChecks{},
		Texts: texts, Locals: snap.locals(inputs, texts), Range: snap.window(req, s.clock()),
	}

	return &renderer{
		service: s, snap: snap, request: req, page: page, measures: measures, rows: rows, inputs: inputs,
		bySource: make(map[string]int),
	}, nil
}

// widget is the test's page of a surface. A release published with the
// bare `compare_auto` placeholder — before `compare` took the results page
// as its default — shows its results page as the comparison.
func (snap *snapshot) widget(surface string) *abi.Widget {
	widget := snap.test.Pages[surface]
	if surface == abi.SurfaceCompare && widget != nil && widget.Kind == "compare_auto" &&
		len(widget.Children) == 0 && len(widget.Sources) == 0 && len(widget.Tabs) == 0 {
		return snap.test.Pages[abi.SurfaceResults]
	}

	return widget
}

func surfaceWidget(widget *abi.Widget) *abi.Widget {
	if widget != nil && widget.Kind == "section" && len(widget.Children) == 0 && len(widget.Sources) == 0 &&
		len(widget.Tabs) == 0 {
		return nil
	}

	return widget
}

func (snap *snapshot) window(req RenderRequest, now time.Time) *Range {
	if snap.run.StartedAt == nil || (snap.run.FinishedAt == nil && snap.run.Status.Terminal()) {
		return nil
	}

	start, end := *snap.run.StartedAt, now
	if snap.run.FinishedAt != nil {
		end = *snap.run.FinishedAt
	}

	if req.Start.After(start) {
		start = req.Start
	}

	if !req.End.IsZero() && req.End.Before(end) {
		end = req.End
	}

	if !end.After(start) {
		return nil
	}

	return &Range{Start: start.UTC(), End: end.UTC()}
}

func (r *renderer) visit(ctx context.Context, widget *abi.Widget, path string, depth int) error {
	if widget == nil {
		return nil
	}

	r.nodes++
	if r.nodes > maxNodes || depth > maxDepth {
		return limit("widget tree exceeds the render budget")
	}

	frames := make([]Frame, 0, len(widget.Sources))
	for _, source := range widget.Sources {
		batch, err := r.batch(ctx, source)
		if err != nil {
			return err
		}

		frames = append(frames, batch.Frames...)
	}

	if widget.Kind == "checks" {
		r.page.Checks = append(r.page.Checks, r.checks(ctx, widget, path, frames))
	}

	return r.visitChildren(ctx, widget, path, depth)
}

func (r *renderer) visitChildren(ctx context.Context, widget *abi.Widget, path string, depth int) error {
	for index, child := range widget.Children {
		if err := r.visit(ctx, child, path+"/"+strconv.Itoa(index), depth+1); err != nil {
			return err
		}
	}

	selected := slices.IndexFunc(widget.Tabs, func(tab abi.Tab) bool { return tab.Key == r.request.Tabs[path] })
	for index, tab := range widget.Tabs {
		if widget.Kind == "tabs" && index != max(0, selected) {
			continue
		}

		if err := r.visit(ctx, tab.Widget, path+"/t"+strconv.Itoa(index), depth+1); err != nil {
			return err
		}
	}

	return nil
}

func (r *renderer) batch(ctx context.Context, src *abi.Source) (FrameBatch, error) {
	if src == nil {
		return FrameBatch{}, nil
	}

	source := *src
	source.Placeholder = ""

	key, err := json.Marshal(&source)
	if err != nil {
		return FrameBatch{}, fmt.Errorf("encode source identity: %w", err)
	}

	if prior, ok := r.bySource[string(key)]; ok {
		return r.page.Frames[prior], nil
	}

	if len(r.page.Frames) >= maxSources {
		return FrameBatch{}, limit("too many visible data sources")
	}

	batch := r.evaluate(ctx, source)
	if err := ctx.Err(); err != nil {
		return FrameBatch{}, fmt.Errorf("read pack page: %w", err)
	}

	r.bySource[string(key)] = len(r.page.Frames)
	r.page.Frames = append(r.page.Frames, batch)

	return batch, nil
}

func (r *renderer) evaluate(ctx context.Context, source abi.Source) FrameBatch {
	batch := FrameBatch{Source: source, Frames: []Frame{}}

	frames, err := r.frames(ctx, source)
	if err != nil {
		batch.Status = "unavailable"
		if errs.CodeOf(err) == errs.CodeLimit {
			batch.Status = "limit_exceeded"
		}

		return batch
	}

	if len(frames) == 0 {
		return batch
	}

	raw, err := json.Marshal(frames)
	if err != nil {
		batch.Status = "unavailable"

		return batch
	}

	if len(raw) > maxBatch-r.bytes {
		batch.Status = "limit_exceeded"

		return batch
	}

	r.bytes += len(raw)
	batch.Frames = frames

	return batch
}

func (r *renderer) frames(ctx context.Context, source abi.Source) ([]Frame, error) {
	switch source.Kind {
	case abi.SrcCEL:
		return r.celFrames(ctx, source.Expr)
	case abi.SrcMeasureValue, abi.SrcMeasureSeries:
		return r.measureFrames(ctx, source)
	case abi.SrcMetric, abi.SrcFile, abi.SrcLogCounts:
		return r.external(ctx, source)
	default:
		return nil, sourceUnavailable()
	}
}

func (r *renderer) external(ctx context.Context, source abi.Source) ([]Frame, error) {
	request := SourceRequest{Source: source, Scope: observe.ScopeOf(r.snap.run)}
	if source.Kind == abi.SrcFile {
		// The file of the run the source names (labels = {"run": ...}), else
		// of the last run that saved it.
		index := lastIndex(r.snap.output.Files, func(file spec.FileRef) bool {
			return file.Key == source.File && (source.Labels["run"] == "" || file.Run == source.Labels["run"])
		})
		if index < 0 {
			return nil, nil
		}

		request.File = r.snap.output.Files[index]
	} else {
		if r.page.Range == nil {
			return nil, nil
		}

		request.Range = *r.page.Range
	}

	if request.Scope.Namespace == "" || request.Scope.Run == "" {
		return nil, sourceUnavailable()
	}

	return r.service.sources.Read(ctx, &request)
}

// lastIndex is the index of the last item that matches, -1 when none.
func lastIndex[T any](items []T, match func(T) bool) int {
	for i, item := range slices.Backward(items) {
		if match(item) {
			return i
		}
	}

	return -1
}

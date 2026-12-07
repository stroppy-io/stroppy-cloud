package packpages

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// A list — the run table, the dashboard — shows one surface of many runs at
// once: the page comes once per pinned test, what each run brings is its own.

const (
	// maxSet is how many runs a list renders in one call.
	maxSet = 100
	// setReadTimeout bounds the whole set; a run that cannot be read in
	// time is named, and the rest of the set is returned.
	setReadTimeout = 30 * time.Second
)

// ListSurfaces are the surfaces a list renders for many runs.
func ListSurfaces() []string {
	return []string{abi.SurfaceRow, abi.SurfaceTile}
}

// comparisonSurfaces are the surfaces a comparison renders for many runs.
func comparisonSurfaces() []string {
	return []string{abi.SurfaceCompare}
}

// Page is a surface of a pinned test: its widget and its texts.
type Page struct {
	Widget *abi.Widget       `json:"widget,omitempty"`
	Texts  map[string]string `json:"texts"`
}

// RenderedRun is what one run brings to its page: the frames, the checks
// and the locals of the surface. Unavailable names a run that is no package
// run of this caller or whose page could not be read.
type RenderedRun struct {
	Test        string         `json:"test,omitempty"`
	Frames      []FrameBatch   `json:"frames,omitempty"`
	Checks      []WidgetChecks `json:"checks,omitempty"`
	Locals      Locals         `json:"locals"`
	Range       *Range         `json:"range,omitempty"`
	Unavailable bool           `json:"unavailable,omitempty"`
}

// RenderedSet is one surface of many runs: the pages by test address, the
// runs by id, every requested id among them.
type RenderedSet struct {
	Pages map[string]Page           `json:"pages"`
	Runs  map[uuid.UUID]RenderedRun `json:"runs"`
}

func (req RenderRequest) validateList(surface string, count int) error {
	return req.validateSet(surface, count, ListSurfaces())
}

func (req RenderRequest) validateSet(surface string, count int, surfaces []string) error {
	if !slices.Contains(surfaces, surface) {
		return errs.Invalid("unknown list surface").Because("invalid_pack_surface")
	}

	if count == 0 || count > maxSet {
		return limit("a list renders between one and a hundred runs")
	}

	return req.validate(surface)
}

// RenderSet renders one list surface of many runs of a tenant. A run that
// cannot be read — not a package run of this tenant, a page beyond its
// budget — is unavailable in the set, never an error of the whole list.
func (s *Service) RenderSet(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, ids []uuid.UUID, surface string,
	req RenderRequest,
) (RenderedSet, error) {
	if err := req.validateList(surface, len(ids)); err != nil {
		return RenderedSet{}, err
	}

	items := make([]loaded, 0, len(ids))

	for _, runID := range ids {
		row, err := s.runs.Get(ctx, actor, tenantID, runID)

		if err == nil && (row.TenantID != tenantID || row.ID != runID || row.DeletedAt != nil) {
			row, err = run.Run{}, errs.NotFound("run")
		}

		items = append(items, loaded{id: runID, row: row, err: err})
	}

	return s.renderList(ctx, items, surface, req)
}

// RenderComparison renders the `compare` surface of many runs of a tenant:
// the page once per pinned test, what each run brings to it. As a list, a
// run that cannot be read is unavailable, never an error of the whole set.
func (s *Service) RenderComparison(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, ids []uuid.UUID, req RenderRequest,
) (RenderedSet, error) {
	if err := req.validateSet(abi.SurfaceCompare, len(ids), comparisonSurfaces()); err != nil {
		return RenderedSet{}, err
	}

	items := make([]loaded, 0, len(ids))

	for _, runID := range ids {
		row, err := s.runs.Get(ctx, actor, tenantID, runID)

		if err == nil && (row.TenantID != tenantID || row.ID != runID || row.DeletedAt != nil) {
			row, err = run.Run{}, errs.NotFound("run")
		}

		items = append(items, loaded{id: runID, row: row, err: err})
	}

	return s.renderList(ctx, items, abi.SurfaceCompare, req)
}

// RenderRows renders one list surface of the given runs, each under its own
// tenant. It authorizes nothing: the caller has read every run — the
// platform's run list. A run of the old path or a deleted one is unavailable
// in the set.
func (s *Service) RenderRows(ctx context.Context, rows []run.Run, surface string, req RenderRequest) (
	RenderedSet, error,
) {
	if err := req.validateList(surface, max(len(rows), 1)); err != nil {
		return RenderedSet{}, err
	}

	// A list with no package run has no page and no cell.
	if len(rows) == 0 {
		return RenderedSet{Pages: map[string]Page{}, Runs: map[uuid.UUID]RenderedRun{}}, nil
	}

	items := make([]loaded, 0, len(rows))

	for i := range rows {
		row := &rows[i]

		var err error
		if row.DeletedAt != nil {
			err = errs.NotFound("run")
		}

		items = append(items, loaded{id: row.ID, row: *row, err: err})
	}

	return s.renderList(ctx, items, surface, req)
}

// loaded is one run of a list as it was asked for: the row read, or the
// failure to read it.
type loaded struct {
	id  uuid.UUID
	row run.Run
	err error
}

// renderList renders a list once its runs are read.
func (s *Service) renderList(ctx context.Context, items []loaded, surface string, req RenderRequest) (
	RenderedSet, error,
) {
	ctx, cancel := context.WithTimeout(ctx, setReadTimeout)
	defer cancel()

	set := RenderedSet{Pages: map[string]Page{}, Runs: make(map[uuid.UUID]RenderedRun, len(items))}
	texts := map[string]map[string]string{}

	for index := range items {
		item := &items[index]
		if _, done := set.Runs[item.id]; done {
			continue
		}

		one, page, err := s.renderOne(ctx, item, surface, req, texts)
		set.Runs[item.id] = one

		if page != nil {
			if _, known := set.Pages[one.Test]; !known {
				set.Pages[one.Test] = *page
			}
		}

		if err != nil && ctx.Err() != nil {
			// The budget is spent: the rest of the list could not be read in time.
			for _, restID := range idsAfter(items, index) {
				if _, done := set.Runs[restID]; !done {
					set.Runs[restID] = RenderedRun{Unavailable: true}
				}
			}

			return set, nil
		}
	}

	return set, nil
}

// idsAfter lists the ids of a list's items after the given index.
func idsAfter(items []loaded, index int) []uuid.UUID {
	rest := items[index+1:]
	ids := make([]uuid.UUID, 0, len(rest))

	for i := range rest {
		ids = append(ids, rest[i].id)
	}

	return ids
}

// renderOne renders the surface of one run of a set; the texts of a test
// are read once per set.
func (s *Service) renderOne(ctx context.Context, item *loaded, surface string, req RenderRequest,
	texts map[string]map[string]string,
) (RenderedRun, *Page, error) {
	one := RenderedRun{Frames: []FrameBatch{}, Checks: []WidgetChecks{}}

	if item.err != nil {
		one.Unavailable = true

		return one, nil, item.err
	}

	snap, err := s.loadRow(ctx, &item.row)
	if err != nil {
		one.Unavailable = true

		return one, nil, err
	}

	state, err := s.renderer(ctx, &snap, surface, req, texts)
	if err != nil {
		one.Unavailable = true

		return one, nil, err
	}

	if err := state.visit(ctx, state.page.Widget, surface, 0); err != nil {
		one.Unavailable, one.Test = true, snap.input.Test

		return one, nil, err
	}

	one.Test, one.Range, one.Locals = snap.input.Test, state.page.Range, state.page.Locals
	one.Frames, one.Checks = state.page.Frames, state.page.Checks

	return one, &Page{Widget: state.page.Widget, Texts: state.page.Texts}, nil
}

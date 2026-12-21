package api

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/go-faster/jx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/packpages"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

func (h *Handler) GetPackRunResults(ctx context.Context, params oas.GetPackRunResultsParams) (
	*oas.PackRunResults, error,
) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	value, err := h.deps.PackPages.Results(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := new(oas.PackRunResults)

	return out, packPageWire(out, value)
}

func (h *Handler) GetPackRunTimeline(ctx context.Context, params oas.GetPackRunTimelineParams) (
	*oas.PackRunTimeline, error,
) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	value, err := h.deps.PackPages.Timeline(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := new(oas.PackRunTimeline)

	return out, packPageWire(out, value)
}

func (h *Handler) RenderRunPage(ctx context.Context, body *oas.PackRenderRequest,
	params oas.RenderRunPageParams,
) (*oas.PackRenderedPage, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	request := packpages.RenderRequest{
		Tabs: body.Tabs.Or(nil), Start: body.Start.Or(time.Time{}),
		End: body.End.Or(time.Time{}), Locale: string(body.Locale.Or(oas.PackRenderRequestLocaleEn)),
	}

	value, err := h.deps.PackPages.Render(ctx, actor, tenant.ID, params.ID, string(params.Surface), request)
	if err != nil {
		return nil, err
	}

	out := new(oas.PackRenderedPage)

	return out, packPageWire(out, value)
}

type packPageDecoder interface {
	Decode(decoder *jx.Decoder) error
}

func packPageWire(out packPageDecoder, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode pack response: %w", err)
	}

	if err := out.Decode(jx.DecodeBytes(raw)); err != nil {
		return fmt.Errorf("pack response contract: %w", err)
	}

	return nil
}

// RenderRunCards — the run list's cards of many runs: the card once per
// pinned test, the score's series and the previous comparable run per run.
func (h *Handler) RenderRunCards(ctx context.Context, body *oas.PackCardsRequest, params oas.RenderRunCardsParams,
) (*oas.PackRunCards, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	value, err := h.deps.PackPages.RenderCards(ctx, actor, tenant.ID, body.Runs,
		string(body.Locale.Or(oas.PackCardsRequestLocaleEn)))
	if err != nil {
		return nil, err
	}

	out := new(oas.PackRunCards)

	return out, packPageWire(out, value)
}

// RenderComparisonPages — the compare pages of many runs: the page once per
// pinned test, what each run brings to it.
func (h *Handler) RenderComparisonPages(
	ctx context.Context, body *oas.PackCompareRenderRequest, params oas.RenderComparisonPagesParams,
) (*oas.PackRenderedSet, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	value, err := h.deps.PackPages.RenderComparison(ctx, actor, tenant.ID, body.Runs,
		packpages.RenderRequest{Locale: string(body.Locale.Or(oas.PackCompareRenderRequestLocaleEn))})
	if err != nil {
		return nil, err
	}

	out := new(oas.PackRenderedSet)

	return out, packPageWire(out, value)
}

// RenderRunsPage — one list surface of many runs: the page once per pinned
// test, the frames per run.
func (h *Handler) RenderRunsPage(ctx context.Context, body *oas.PackRenderSetRequest,
	params oas.RenderRunsPageParams,
) (*oas.PackRenderedSet, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	value, err := h.deps.PackPages.RenderSet(ctx, actor, tenant.ID, body.Runs, string(body.Surface),
		packpages.RenderRequest{Locale: string(body.Locale.Or(oas.PackRenderSetRequestLocaleEn))})
	if err != nil {
		return nil, err
	}

	out := new(oas.PackRenderedSet)

	return out, packPageWire(out, value)
}

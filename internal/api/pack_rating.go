package api

import (
	"context"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrating"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/paging"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// packRatingQueryOf reads the rating filters; a page reads limit + 1 entries
// so its meta knows of a next page.
func packRatingQueryOf(owner, name string, test, rank oas.OptString, origin oas.OptResultOrigin,
	period oas.OptRatingPeriod, cursor oas.OptString, limit oas.OptInt,
) (packrating.Query, int, error) {
	offset, err := cursorOffset(cursor)
	if err != nil {
		return packrating.Query{}, 0, err
	}

	lim := paging.Of(limit.Or(packrating.DefaultLimit), packrating.DefaultLimit)

	return packrating.Query{
		Owner: owner, Name: name, Test: test.Or(""), Rank: rank.Or(""), Origin: string(origin.Or("")),
		Period: string(period.Or(oas.RatingPeriod30d)), Limit: lim + 1, Offset: offset,
	}, lim, nil
}

// ListPackRating — the tenant's rating of one package line.
func (h *Handler) ListPackRating(ctx context.Context, params oas.ListPackRatingParams) (*oas.PackRatingPage, error) {
	_, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	query, limit, err := packRatingQueryOf(params.Owner, params.Name, params.Test, params.Rank, params.Origin,
		params.Period, params.Cursor, params.Limit)
	if err != nil {
		return nil, err
	}

	return h.packRating(ctx, query.Offset, limit, false, func() (packrating.Page, error) {
		return h.deps.PackRating.Tenant(ctx, tenant.ID, query)
	})
}

// ListPublicPackRating — the global rating of a system package line.
func (h *Handler) ListPublicPackRating(ctx context.Context, params oas.ListPublicPackRatingParams) (*oas.PackRatingPage,
	error,
) {
	if !h.publicConfig(ctx).PublicRating {
		return nil, errs.NotFound("public rating")
	}

	query, limit, err := packRatingQueryOf("", params.Name, params.Test, params.Rank, params.Origin,
		params.Period, params.Cursor, params.Limit)
	if err != nil {
		return nil, err
	}

	return h.packRating(ctx, query.Offset, limit, true, func() (packrating.Page, error) {
		return h.deps.PackRating.Public(ctx, query)
	})
}

// ListPublicRatedPacks — the system lines the public rating can show.
func (h *Handler) ListPublicRatedPacks(ctx context.Context, params oas.ListPublicRatedPacksParams) (
	*oas.ListPublicRatedPacksOK, error,
) {
	if !h.publicConfig(ctx).PublicRating {
		return nil, errs.NotFound("public rating")
	}

	if h.deps.PackRating == nil {
		return nil, errs.New(errs.CodeUnavailable, "the package registry is off")
	}

	lines, err := h.deps.PackRating.PublicLines(ctx, string(params.Period.Or(oas.RatingPeriod30d)))
	if err != nil {
		return nil, err
	}

	out := &oas.ListPublicRatedPacksOK{Data: make([]oas.PublicRatedPack, 0, len(lines))}
	for _, line := range lines {
		out.Data = append(out.Data, oas.PublicRatedPack{Name: line.Name, Runs: line.Runs})
	}

	return out, nil
}

// GetPublicPackTexts — the words of a system release the public rating shows.
func (h *Handler) GetPublicPackTexts(ctx context.Context, params oas.GetPublicPackTextsParams) (
	*oas.GetPublicPackTextsOK, error,
) {
	if !h.publicConfig(ctx).PublicRating {
		return nil, errs.NotFound("public rating")
	}

	if h.deps.PackPages == nil {
		return nil, errs.New(errs.CodeUnavailable, "the package registry is off")
	}

	texts, err := h.deps.PackPages.SystemTexts(ctx, params.Name, params.Version)
	if err != nil {
		return nil, err
	}

	out := &oas.GetPublicPackTextsOK{Texts: oas.GetPublicPackTextsOKTexts{}}
	for lang, words := range texts {
		out.Texts[lang] = words
	}

	return out, nil
}

func (h *Handler) packRating(ctx context.Context, offset, limit int, public bool, load func() (packrating.Page, error),
) (*oas.PackRatingPage, error,
) {
	if h.deps.PackRating == nil {
		return nil, errs.New(errs.CodeUnavailable, "the package registry is off")
	}

	loaded, err := load()
	if err != nil {
		return nil, err
	}

	entries, meta := page(loaded.Entries, offset, limit)

	out := &oas.PackRatingPage{Data: make([]oas.PackRatingEntry, 0, len(entries)), Meta: meta}
	for i := range entries {
		entry := packRatingEntryOf(&entries[i], public)
		// A global row opens the run's public report.
		if public && h.deps.Shares != nil {
			if token, ok := h.deps.Shares.RatingTokenOf(ctx, entries[i].RunID); ok {
				entry.ShareToken = oas.NewOptString(token)
			}
		}

		out.Data = append(out.Data, entry)
	}

	return out, nil
}

func packRatingEntryOf(entry *packrating.Entry, public bool) oas.PackRatingEntry {
	out := oas.PackRatingEntry{
		Rank: entry.Rank, TableID: entry.TableID, Partition: entry.Partition,
		Pack: entry.Pack, Test: entry.Test, Key: entry.Key, Measure: entry.Measure,
		Aggregate: oas.PackRatingEntryAggregate(entry.Aggregate), Unit: entry.Unit,
		Better: oas.PackRatingEntryBetter(entry.Better),
		Value:  entry.Value, Median: entry.Median, Runs: entry.Runs,
		LastRunAt: entry.LastRunAt, RunID: entry.RunID, RunAt: entry.RunAt,
		Origin: oas.PackRatingEntryOrigin(entry.Origin), Labels: entry.Labels, Compare: entry.Compare,
		Class: oas.NewOptString(entry.Class), Hardware: oas.NewOptString(entry.Hardware),
		Provider: oas.NewOptString(entry.Provider), Region: oas.NewOptString(entry.Region),
	}
	if out.Partition == nil {
		out.Partition = oas.PackRatingEntryPartition{}
	}

	if out.Labels == nil {
		out.Labels = oas.PackRatingEntryLabels{}
	}

	if out.Compare == nil {
		out.Compare = oas.PackRatingEntryCompare{}
	}

	if public {
		out.TenantName = oas.NewOptString(entry.TenantName)
	}

	for _, group := range entry.Machines {
		out.Machines = append(out.Machines, oas.PackHardwareGroup{
			Count: group.Count, Model: oas.NewOptString(group.Model), Vcpu: group.VCPU, RAMGB: group.RAMGB,
			Platform: group.Platform, Disks: group.Disks,
		})
	}

	return out
}

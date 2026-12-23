package api

import (
	"context"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/queries"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// The tenant's saved queries: what a measure's recorded values say once
// they are narrowed, grouped and aggregated.

func querySpecOf(body *oas.PackQueryWrite) queries.Query {
	spec := queries.Spec{
		Measure: body.Spec.Measure, Test: body.Spec.Test.Or(""), Aggregate: string(body.Spec.Aggregate),
		Window: string(body.Spec.Window), Rows: body.Spec.Rows,
	}
	if where, ok := body.Spec.Where.Get(); ok {
		spec.Where = make(map[string][]string, len(where))
		for dimension, values := range where {
			spec.Where[dimension] = append([]string{}, values...)
		}
	}

	return queries.Query{Name: body.Name, Description: body.Description.Or(""), Spec: spec}
}

func (h *Handler) queryOf(query queries.Query) *oas.PackQuery {
	out := &oas.PackQuery{
		Name:        query.Name,
		Description: oas.NewOptString(query.Description),
		Spec: oas.PackQuerySpec{
			Measure:   query.Spec.Measure,
			Aggregate: oas.PackQuerySpecAggregate(query.Spec.Aggregate), Window: oas.PackQuerySpecWindow(query.Spec.Window),
			Rows: query.Spec.Rows,
		},
		ID: query.ID, CreatedAt: query.CreatedAt, UpdatedAt: query.UpdatedAt,
	}
	// An empty test is no test: the contract would read it as a key.
	if query.Spec.Test != "" {
		out.Spec.Test = oas.NewOptString(query.Spec.Test)
	}

	if len(query.Spec.Where) > 0 {
		where := oas.PackQuerySpecWhere{}
		for dimension, values := range query.Spec.Where {
			where[dimension] = values
		}

		out.Spec.Where = oas.NewOptPackQuerySpecWhere(where)
	}

	return out
}

func (h *Handler) ListQueries(ctx context.Context, params oas.ListQueriesParams) (*oas.PackQueryList, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	list, err := h.deps.Queries.Queries(ctx, actor, tenant.ID)
	if err != nil {
		return nil, err
	}

	out := &oas.PackQueryList{Items: make([]oas.PackQuery, 0, len(list))}
	for i := range list {
		out.Items = append(out.Items, *h.queryOf(list[i]))
	}

	return out, nil
}

func (h *Handler) CreateQuery(
	ctx context.Context, body *oas.PackQueryWrite, params oas.CreateQueryParams,
) (*oas.PackQuery, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	saved, err := h.deps.Queries.Save(ctx, actor, withAuthor(querySpecOf(body), actor, tenant.ID))
	if err != nil {
		return nil, err
	}

	return h.queryOf(saved), nil
}

func (h *Handler) GetQuery(ctx context.Context, params oas.GetQueryParams) (*oas.PackQuery, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	query, err := h.deps.Queries.Query(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	return h.queryOf(query), nil
}

func (h *Handler) ReplaceQuery(
	ctx context.Context, body *oas.PackQueryWrite, params oas.ReplaceQueryParams,
) (*oas.PackQuery, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	// A replacement keeps the id and the author of the saved query.
	prior, err := h.deps.Queries.Query(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	query := withAuthor(querySpecOf(body), actor, tenant.ID)
	query.ID, query.AuthorID = prior.ID, prior.AuthorID

	saved, err := h.deps.Queries.Save(ctx, actor, query)
	if err != nil {
		return nil, err
	}

	return h.queryOf(saved), nil
}

func (h *Handler) DeleteQuery(ctx context.Context, params oas.DeleteQueryParams) error {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return err
	}

	return h.deps.Queries.Delete(ctx, actor, tenant.ID, params.ID)
}

// withAuthor is the saved query of a tenant, written by the actor when the
// actor is a person.
func withAuthor(query queries.Query, actor auth.Actor, tenantID uuid.UUID) queries.Query {
	query.TenantID = tenantID

	if actor.UserID != uuid.Nil {
		author := actor.UserID
		query.AuthorID = &author
	}

	return query
}

func (h *Handler) ListQueryMeasures(
	ctx context.Context, params oas.ListQueryMeasuresParams,
) (*oas.ListQueryMeasuresOK, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	measures, err := h.deps.Queries.Measures(ctx, actor, tenant.ID)
	if err != nil {
		return nil, err
	}

	out := &oas.ListQueryMeasuresOK{Data: make([]oas.PackQueryMeasure, 0, len(measures))}
	for _, measure := range measures {
		out.Data = append(out.Data, oas.PackQueryMeasure{
			Measure: measure.Measure, Test: measure.Test, Unit: oas.NewOptString(measure.Unit),
			Better: oas.NewOptPackQueryMeasureBetter(oas.PackQueryMeasureBetter(measure.Better)), Rows: measure.Rows,
			Version: measure.Version,
		})
	}

	return out, nil
}

func (h *Handler) DescribeQuery(
	ctx context.Context, body *oas.PackQueryLook, params oas.DescribeQueryParams,
) (*oas.PackQueryCatalog, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	catalog, err := h.deps.Queries.Describe(ctx, actor, tenant.ID, queries.Look{
		Measure: body.Measure, Test: body.Test.Or(""), Window: string(body.Window), Dimensions: body.Dimensions,
	})
	if err != nil {
		return nil, err
	}

	out := new(oas.PackQueryCatalog)

	return out, packPageWire(out, catalog)
}

func (h *Handler) ExecuteQuery(
	ctx context.Context, body *oas.PackQuerySpec, params oas.ExecuteQueryParams,
) (*oas.PackQueryResult, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	spec := querySpecOf(&oas.PackQueryWrite{Spec: *body}).Spec

	result, err := h.deps.Queries.Execute(ctx, actor, tenant.ID, spec)
	if err != nil {
		return nil, err
	}

	out := new(oas.PackQueryResult)

	return out, packPageWire(out, result)
}

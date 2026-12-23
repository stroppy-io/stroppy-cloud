package repositories

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/queries"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
)

// maxMeasures bounds the measures a tenant's recorded choice is read from.
const maxMeasures = 500

// TenantQueryRepo reads the results a saved query answers from and keeps
// the tenants' saved queries.
type TenantQueryRepo struct{ q *db.Queries }

func NewTenantQueryRepo(database tx.DB) *TenantQueryRepo {
	return &TenantQueryRepo{q: db.New(database)}
}

func queryReadError(what string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errs.NotFound(what).Because("query_not_found")
	}

	if isUnique(err) {
		return errs.Conflict(what + " already exists").Because("query_already_exists")
	}

	return fmt.Errorf("tenant queries %s: %w", what, err)
}

// QueryRows reads what one query selects, bounded; one row more than the
// bound tells the caller the selection is too wide.
func (r *TenantQueryRepo) QueryRows(
	ctx context.Context, tenantID uuid.UUID, measure, test string, since time.Time, limit int,
) ([]queries.Row, error) {
	rows, err := r.q.TenantQueryRows(ctx, db.TenantQueryRowsParams{
		TenantID: tenantID, Measure: measure, Test: test, Since: since, MaxRows: int64(limit),
	})
	if err != nil {
		return nil, queryReadError("rows", err)
	}

	out := make([]queries.Row, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		out = append(out, queries.Row{
			Test: row.Test, Version: row.Version, Value: row.Value, Unit: row.Unit, Better: row.Better,
			Labels: stringsOf(row.Labels), Class: row.Class, Hardware: row.Hardware, Origin: row.Origin,
			Provider: row.Provider, Region: row.Region, RunID: row.RunID, RecordedAt: row.RecordedAt,
			Inputs: stringsOf(row.Inputs),
		})
	}

	return out, nil
}

// Measures are the measures the tenant's runs recorded.
func (r *TenantQueryRepo) Measures(ctx context.Context, tenantID uuid.UUID) ([]queries.Measure, error) {
	rows, err := r.q.TenantQueryMeasures(ctx, db.TenantQueryMeasuresParams{
		TenantID: tenantID, MaxMeasures: maxMeasures,
	})
	if err != nil {
		return nil, queryReadError("measures", err)
	}

	out := make([]queries.Measure, 0, len(rows))
	for i := range rows {
		out = append(out, queries.Measure{
			Measure: rows[i].Measure, Test: rows[i].Test, Unit: textOf(rows[i].Unit), Better: textOf(rows[i].Better),
			Rows: int(rows[i].Runs), Version: textOf(rows[i].Version),
		})
	}

	return out, nil
}

// Queries lists a tenant's saved queries, newest first.
func (r *TenantQueryRepo) Queries(ctx context.Context, tenantID uuid.UUID, limit int) ([]queries.Query, error) {
	rows, err := r.q.TenantQueries(ctx, db.TenantQueriesParams{TenantID: tenantID, PageSize: int64(limit)})
	if err != nil {
		return nil, queryReadError("list", err)
	}

	out := make([]queries.Query, 0, len(rows))
	for i := range rows {
		query, err := queryOf(rows[i].ID, tenantID, rows[i].Name, rows[i].Description, rows[i].Spec,
			rows[i].CreatedBy, rows[i].CreatedAt, rows[i].UpdatedAt)
		if err != nil {
			return nil, err
		}

		out = append(out, query)
	}

	return out, nil
}

// Query reads one saved query of the tenant.
func (r *TenantQueryRepo) Query(ctx context.Context, tenantID, id uuid.UUID) (queries.Query, error) {
	row, err := r.q.TenantQuery(ctx, db.TenantQueryParams{TenantID: tenantID, ID: id})
	if err != nil {
		return queries.Query{}, queryReadError("query", err)
	}

	return queryOf(row.ID, tenantID, row.Name, row.Description, row.Spec, row.CreatedBy, row.CreatedAt, row.UpdatedAt)
}

// Put stores a saved query, a new one or in place of the one with its id.
func (r *TenantQueryRepo) Put(ctx context.Context, query queries.Query, create bool) (queries.Query, error) {
	spec, err := json.Marshal(query.Spec)
	if err != nil {
		return queries.Query{}, errs.Wrap(errs.CodeInternal, "encode saved query", err)
	}

	now := time.Now().UTC()
	if create {
		query.CreatedAt = now
	}

	query.UpdatedAt = now

	err = r.q.PutTenantQuery(ctx, db.PutTenantQueryParams{
		ID: query.ID, TenantID: query.TenantID, Name: query.Name, Description: query.Description, Spec: spec,
		CreatedBy: query.AuthorID, CreatedAt: query.CreatedAt, UpdatedAt: query.UpdatedAt,
	})
	if err != nil {
		return queries.Query{}, queryReadError("save", err)
	}

	return query, nil
}

// Delete forgets a saved query; one that is not there is no error.
func (r *TenantQueryRepo) Delete(ctx context.Context, tenantID, id uuid.UUID) error {
	if _, err := r.q.DeleteTenantQuery(ctx, db.DeleteTenantQueryParams{TenantID: tenantID, ID: id}); err != nil {
		return queryReadError("delete", err)
	}

	return nil
}

func queryOf(
	queryID, tenantID uuid.UUID, name, description string, spec json.RawMessage, author *uuid.UUID,
	createdAt, updatedAt time.Time,
) (queries.Query, error) {
	var saved queries.Spec

	decoder := json.NewDecoder(bytes.NewReader(spec))
	decoder.UseNumber()

	if err := decoder.Decode(&saved); err != nil {
		return queries.Query{}, fmt.Errorf("decode saved query %s: %w", queryID, err)
	}

	return queries.Query{
		ID: queryID, TenantID: tenantID, Name: name, Description: description, Spec: saved,
		AuthorID: author, CreatedAt: createdAt, UpdatedAt: updatedAt,
	}, nil
}

// stringsOf is a JSON object of texts; nothing for no object.
func stringsOf(raw json.RawMessage) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}

	// A column that is no object reads as no facts.
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]string{}
	}

	return out
}

func textOf(text *string) string {
	if text == nil {
		return ""
	}

	return *text
}

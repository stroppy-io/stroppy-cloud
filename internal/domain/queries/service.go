package queries

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
)

// Query is a saved spec with a name.
type Query struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	Name        string
	Description string
	Spec        Spec
	AuthorID    *uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Repository reads the results a query answers from.
type Repository interface {
	QueryRows(
		ctx context.Context, tenantID uuid.UUID, measure, test string, since time.Time, limit int,
	) ([]Row, error)
	Measures(ctx context.Context, tenantID uuid.UUID) ([]Measure, error)
}

// Store keeps the tenants' saved queries.
type Store interface {
	Queries(ctx context.Context, tenantID uuid.UUID, limit int) ([]Query, error)
	Query(ctx context.Context, tenantID, id uuid.UUID) (Query, error)
	Put(ctx context.Context, query Query, create bool) (Query, error)
	Delete(ctx context.Context, tenantID, id uuid.UUID) error
}

// Access resolves the caller's role in the tenant.
type Access interface {
	RoleIn(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (slug, role string, err error)
}

// Service is the saved queries of the tenants.
type Service struct {
	repo   Repository
	store  Store
	access Access
	now    func() time.Time
}

// NewService builds the queries over recorded results.
func NewService(repo Repository, store Store, access Access, now func() time.Time) *Service {
	return &Service{repo: repo, store: store, access: access, now: now}
}

func (s *Service) reader(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) error {
	_, _, err := s.access.RoleIn(ctx, actor, tenantID)

	return err
}

func (s *Service) writer(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) error {
	_, role, err := s.access.RoleIn(ctx, actor, tenantID)
	if err != nil {
		return err
	}

	if !tenant.Role(role).AtLeast(tenant.RoleMember) {
		return errs.Forbidden("viewers cannot save queries").Because("viewers_cannot_save_queries")
	}

	return nil
}

// rows reads the recorded rows a spec or a look selects; a selection over
// more rows than one query reads is refused.
func (s *Service) rows(
	ctx context.Context, tenantID uuid.UUID, measure, test, window string,
) ([]Row, error) {
	rows, err := s.repo.QueryRows(ctx, tenantID, measure, test, Since(window, s.now()), maxRows+1)
	if err != nil {
		return nil, err
	}

	if len(rows) > maxRows {
		return nil, limit("the query reads more rows than one answer is built from: narrow the window")
	}

	return rows, nil
}

// Execute answers a spec over the tenant's runs.
func (s *Service) Execute(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, spec Spec,
) (Result, error) {
	if err := s.reader(ctx, actor, tenantID); err != nil {
		return Result{}, err
	}

	if err := spec.Validate(); err != nil {
		return Result{}, err
	}

	rows, err := s.rows(ctx, tenantID, spec.Measure, spec.Test, spec.Window)
	if err != nil {
		return Result{}, err
	}

	result := Aggregate(rows, spec)
	if result.TooManyGroups() {
		return Result{}, limit("the query answers more rows than one table shows: add a filter")
	}

	return result, nil
}

// Describe offers the builder what a measure's rows carry.
func (s *Service) Describe(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, look Look,
) (Catalog, error) {
	if err := s.reader(ctx, actor, tenantID); err != nil {
		return Catalog{}, err
	}

	if !keyPattern.MatchString(look.Measure) || !ValidWindow(look.Window) || len(look.Dimensions) > maxLookDimensions {
		return Catalog{}, errs.Invalid("a catalog names a measure, a window and up to six dimensions").
			Because("query_look_invalid")
	}

	for _, name := range look.Dimensions {
		if !ValidDimension(name) {
			return Catalog{}, unknownDimension(name)
		}
	}

	rows, err := s.rows(ctx, tenantID, look.Measure, look.Test, look.Window)
	if err != nil {
		return Catalog{}, err
	}

	return Describe(rows, look), nil
}

// Measures are the measures the tenant's runs recorded, most the listing shows.
func (s *Service) Measures(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) ([]Measure, error) {
	if err := s.reader(ctx, actor, tenantID); err != nil {
		return nil, err
	}

	measures, err := s.repo.Measures(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	return measures[:min(len(measures), maxMeasures)], nil
}

// Queries lists the tenant's saved queries, newest first.
func (s *Service) Queries(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) ([]Query, error) {
	if err := s.reader(ctx, actor, tenantID); err != nil {
		return nil, err
	}

	return s.store.Queries(ctx, tenantID, maxQueries)
}

// Query reads one saved query.
func (s *Service) Query(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (Query, error) {
	if err := s.reader(ctx, actor, tenantID); err != nil {
		return Query{}, err
	}

	return s.store.Query(ctx, tenantID, id)
}

// Save creates or replaces a saved query.
func (s *Service) Save(ctx context.Context, actor auth.Actor, query Query) (Query, error) {
	if err := s.writer(ctx, actor, query.TenantID); err != nil {
		return Query{}, err
	}

	query.Name = strings.TrimSpace(query.Name)
	create := query.ID == uuid.Nil

	if create {
		query.ID = uuid.New()
	}

	if query.Name == "" || len(query.Name) > maxNameLength {
		return Query{}, errs.Invalid("a query has a name of at most 128 letters").Because("query_name_invalid")
	}

	if err := query.Spec.Validate(); err != nil {
		return Query{}, err
	}

	return s.store.Put(ctx, query, create)
}

// Delete forgets a saved query.
func (s *Service) Delete(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) error {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return err
	}

	return s.store.Delete(ctx, tenantID, id)
}

func limit(detail string) error {
	return errs.New(errs.CodeLimit, detail).Because("query_limit")
}

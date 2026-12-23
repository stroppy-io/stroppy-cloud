package queries

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
)

func row(at int, value float64, inputs map[string]string, labels map[string]string) Row {
	recorded := time.Unix(int64(at), 0).UTC()
	id := uuid.New()

	return Row{
		Test: "acme/smoke", Version: "1.0.0", Value: value, Unit: "reqps", Better: BetterHigher,
		Labels: labels, Provider: "yc", RunID: id, RecordedAt: recorded, Inputs: inputs,
	}
}

// withoutValues is a group as it is before its numbers are read: to
// compare the rest of it.
func withoutValues(group Group) Group {
	group.Value, group.Median = 0, 0

	return group
}

func warehouse(size string) map[string]string {
	return map[string]string{"warehouses": size}
}

func tx(name string) map[string]string {
	return map[string]string{"tx": name}
}

var example = []Row{
	row(1, 100, warehouse("10"), tx("read")),
	row(2, 120, warehouse("10"), tx("write")),
	row(3, 110, warehouse("10"), tx("read")),
	row(4, 300, warehouse("20"), tx("read")),
	row(5, 290, warehouse("20"), tx("write")),
}

// A query with no column is one answer over every run that passes the
// filters: the aggregate, the median, how many runs and the latest of them.
func TestAggregateOneRow(t *testing.T) {
	t.Parallel()

	result := Aggregate(example, Spec{Measure: "tps", Aggregate: AggregateBest, Window: Window30d})

	require.Equal(t, "tps", result.Measure)
	require.Equal(t, "reqps", result.Unit)
	require.Equal(t, BetterHigher, result.Better)
	require.Empty(t, result.Columns)
	require.Len(t, result.Rows, 1)
	require.InDelta(t, 300, result.Rows[0].Value, 0)
	require.InDelta(t, 120, result.Rows[0].Median, 0)
	require.Equal(t, Group{
		Key: map[string]string{}, Runs: 5,
		LastRunAt: time.Unix(5, 0).UTC(), RunID: example[3].RunID,
	}, withoutValues(result.Rows[0]))
}

// A query with columns is a row per combination of their values, the best
// value first.
func TestAggregateByColumns(t *testing.T) {
	t.Parallel()

	result := Aggregate(example, Spec{
		Measure: "tps", Aggregate: AggregateBest, Window: Window30d, Rows: []string{PrefixInput + "warehouses"},
	})

	require.Equal(t, []string{"input.warehouses"}, result.Columns)
	require.Len(t, result.Rows, 2)
	require.InDelta(t, 300, result.Rows[0].Value, 0)
	require.InDelta(t, 295, result.Rows[0].Median, 0)
	require.Equal(t, Group{
		Key: map[string]string{"input.warehouses": "20"}, Runs: 2,
		LastRunAt: time.Unix(5, 0).UTC(), RunID: example[3].RunID,
	}, withoutValues(result.Rows[0]))
	require.InDelta(t, 120, result.Rows[1].Value, 0)
	require.InDelta(t, 110, result.Rows[1].Median, 0)
	require.Equal(t, example[1].RunID, result.Rows[1].RunID, "the run that holds the best value")
}

// A filter keeps the rows under one of its values; a filter on a fact a run
// does not have leaves the run out.
func TestAggregateFilters(t *testing.T) {
	t.Parallel()

	spec := Spec{
		Measure: "tps", Aggregate: AggregateLatest, Window: Window30d,
		Rows:  []string{DimProvider, "label.tx"},
		Where: map[string][]string{PrefixInput + "warehouses": {"10"}, DimProvider: {"yc"}},
	}
	// A later row of the same kind that has no provider: the filter leaves it out.
	late := row(6, 999, warehouse("10"), tx("read"))
	late.Provider = ""
	result := Aggregate(append(slices.Clone(example), late), spec)

	require.Len(t, result.Rows, 2, "read and write")
	read := result.Rows[1]
	require.Equal(t, map[string]string{"provider": "yc", "label.tx": "read"}, read.Key)
	require.InDelta(t, 110, read.Value, 0, "the latest recorded, not the row without a provider")
	require.Equal(t, 2, read.Runs, "the row without a provider is left out")

	none := Aggregate(example, Spec{
		Measure: "tps", Aggregate: AggregateBest, Window: Window30d,
		Where: map[string][]string{DimRegion: {"ru-central1-a"}},
	})
	require.Empty(t, none.Rows, "no run has a region")
}

// What is better follows the direction the measure was recorded with.
func TestAggregateDirection(t *testing.T) {
	t.Parallel()

	rows := []Row{
		{Test: "lat", Value: 30, Better: BetterLower, RunID: uuid.New(), RecordedAt: time.Unix(1, 0).UTC()},
		{Test: "lat", Value: 10, Better: BetterLower, RunID: uuid.New(), RecordedAt: time.Unix(2, 0).UTC()},
	}
	result := Aggregate(rows, Spec{Measure: "latency", Aggregate: AggregateBest, Window: WindowAll})
	require.InDelta(t, 10, result.Rows[0].Value, 0, "the lower latency is the better one")
	require.InDelta(t, 20, result.Rows[0].Median, 0, "halfway between two values")
}

// The facts of a run a query reads, and what is left out of them.
func TestDimension(t *testing.T) {
	t.Parallel()

	r := Row{
		Test: "acme/smoke", Version: "1.2.3-rc.1", Class: "standard-v3", Origin: "provisioned",
		Labels: map[string]string{"tx": "read"}, Inputs: map[string]string{"warehouses": "10"},
	}
	for name, want := range map[string]string{
		DimTest: "acme/smoke", DimVersion: "1.2.3-rc.1",
		DimClass: "standard-v3", DimOrigin: "provisioned",
		"label.tx": "read", "input.warehouses": "10",
	} {
		value, has := dimension(&r, name)
		require.True(t, has, name)
		require.Equal(t, want, value, name)
	}

	for _, name := range []string{DimHardware, DimProvider, DimRegion, "label.nope", "input.nope"} {
		_, has := dimension(&r, name)
		require.False(t, has, name)
	}
}

func TestSpecValidate(t *testing.T) {
	t.Parallel()

	good := Spec{Measure: "tps", Aggregate: AggregateBest, Window: Window7d}
	require.NoError(t, good.Validate())

	for name, spec := range map[string]Spec{
		"no measure":       {Aggregate: AggregateBest, Window: Window7d},
		"an odd measure":   {Measure: "T ps", Aggregate: AggregateBest, Window: Window7d},
		"no aggregate":     {Measure: "tps", Window: Window7d},
		"an odd window":    {Measure: "tps", Aggregate: AggregateBest, Window: "2h"},
		"no window":        {Measure: "tps", Aggregate: AggregateBest},
		"an odd test":      {Measure: "tps", Aggregate: AggregateBest, Window: WindowAll, Test: "smoke"},
		"an odd dimension": {Measure: "tps", Aggregate: AggregateBest, Window: WindowAll, Rows: []string{"nope"}},
		"an odd filter":    {Measure: "tps", Aggregate: AggregateBest, Window: WindowAll, Where: map[string][]string{"nope": {"x"}}},
		"an empty filter":  {Measure: "tps", Aggregate: AggregateBest, Window: WindowAll, Where: map[string][]string{"provider": {}}},
		"an empty value":   {Measure: "tps", Aggregate: AggregateBest, Window: WindowAll, Where: map[string][]string{"provider": {""}}},
		"four columns":     {Measure: "tps", Aggregate: AggregateBest, Window: WindowAll, Rows: []string{"test", "version", "class", "origin"}},
		"too many in a filter": {
			Measure: "tps", Aggregate: AggregateBest, Window: WindowAll,
			Where: map[string][]string{"provider": slices.Repeat([]string{"a"}, maxValues+1)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := spec.Validate()
			// Past a bound is a limit; anything else is an invalid spec.
			isLimit := errs.CodeOf(err) == errs.CodeLimit
			require.Equal(t, name == "too many in a filter" || name == "four columns", isLimit, "%+v", spec)
			require.Contains(t, []errs.Code{errs.CodeLimit, errs.CodeInvalid}, errs.CodeOf(err))
			require.NotEmpty(t, reasonOf(err), "every refusal names its reason")
		})
	}

	// The window opens where it says; `all` opens at the beginning.
	now := time.Unix(1_000_000, 0).UTC()
	require.Equal(t, now.Add(-7*24*time.Hour), Since(Window7d, now))
	require.True(t, Since(WindowAll, now).IsZero())
}

// The catalog names the inputs and labels the measure's rows carry and
// counts the values of the dimensions asked for.
func TestDescribe(t *testing.T) {
	t.Parallel()

	catalog := Describe(example, Look{
		Measure: "tps", Window: Window30d, Dimensions: []string{PrefixInput + "warehouses", DimRegion},
	})

	require.Equal(t, Measure{Measure: "tps", Unit: "reqps", Better: BetterHigher, Rows: 5}, catalog.Measure)
	require.Equal(t, []string{"warehouses"}, catalog.Inputs)
	require.Equal(t, []string{"tx"}, catalog.Labels)
	require.Equal(t, []Value{{Value: "10", Rows: 3}, {Value: "20", Rows: 2}}, catalog.Values["input.warehouses"])
	require.Empty(t, catalog.Values[DimRegion])

	empty := Describe(nil, Look{Measure: "tps"})
	require.Equal(t, []string{}, empty.Inputs)
	require.Equal(t, []string{}, empty.Labels)
	require.Equal(t, map[string][]Value{}, empty.Values)
}

// A spec and an answer read as JSON with the keys the contract names.
func TestJSON(t *testing.T) {
	t.Parallel()

	spec := Spec{
		Measure: "tps", Test: "acme/smoke", Aggregate: AggregateMedian, Window: Window30d,
		Rows: []string{"input.warehouses"}, Where: map[string][]string{"provider": {"yc"}},
	}
	raw, err := json.Marshal(spec)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"measure": "tps", "test": "acme/smoke", "aggregate": "median", "window": "30d",
		"rows": ["input.warehouses"], "where": {"provider": ["yc"]}
	}`, string(raw))

	var back Spec
	require.NoError(t, json.Unmarshal(raw, &back))
	require.Equal(t, spec, back)

	raw, err = json.Marshal(Aggregate(example, spec))
	require.NoError(t, err)
	require.JSONEq(t, `{
		"measure": "tps", "test": "acme/smoke", "unit": "reqps", "better": "higher", "aggregate": "median",
		"columns": ["input.warehouses"],
		"rows": [
			{"key": {"input.warehouses": "20"}, "value": 295, "median": 295, "runs": 2,
			 "last_run_at": "1970-01-01T00:00:05Z", "run_id": "`+example[3].RunID.String()+`"},
			{"key": {"input.warehouses": "10"}, "value": 110, "median": 110, "runs": 3,
			 "last_run_at": "1970-01-01T00:00:03Z", "run_id": "`+example[2].RunID.String()+`"}
		]
	}`, string(raw))
}

func BenchmarkAggregate(b *testing.B) {
	rows := make([]Row, 0, maxRows)
	for i := range maxRows {
		rows = append(rows, row(i%100, float64(i), warehouse([]string{"10", "20", "30"}[i%3]), tx([]string{"read", "write"}[i%2])))
	}
	spec := Spec{Measure: "tps", Aggregate: AggregateBest, Window: WindowAll, Rows: []string{PrefixInput + "warehouses", "label.tx"}}
	b.ReportAllocs()
	for b.Loop() {
		Aggregate(rows, spec)
	}
}

type fakeRepo struct {
	rows     []Row
	measures []Measure
	asked    int
}

func (f *fakeRepo) QueryRows(
	_ context.Context, _ uuid.UUID, _, _ string, _ time.Time, limit int,
) ([]Row, error) {
	f.asked = limit

	return f.rows, nil
}

func (f *fakeRepo) Measures(context.Context, uuid.UUID) ([]Measure, error) {
	return f.measures, nil
}

type fakeStore struct{ queries map[uuid.UUID]Query }

func (f *fakeStore) Queries(_ context.Context, tenantID uuid.UUID, _ int) ([]Query, error) {
	out := make([]Query, 0, len(f.queries))
	for _, query := range f.queries {
		if query.TenantID == tenantID {
			out = append(out, query)
		}
	}
	slices.SortFunc(out, func(a, b Query) int { return b.CreatedAt.Compare(a.CreatedAt) })

	return out, nil
}

func (f *fakeStore) Query(_ context.Context, tenantID, id uuid.UUID) (Query, error) {
	query, has := f.queries[id]
	if !has || query.TenantID != tenantID {
		return Query{}, errs.NotFound("query").Because("query_not_found")
	}

	return query, nil
}

func (f *fakeStore) Put(_ context.Context, query Query, create bool) (Query, error) {
	if prior, has := f.queries[query.ID]; has && create {
		return Query{}, errs.Conflict("query already exists").Because("query_already_exists")
	} else if has {
		query.CreatedAt = prior.CreatedAt
	}

	query.UpdatedAt = time.Unix(7, 0).UTC()
	if create {
		query.CreatedAt = query.UpdatedAt
	}
	f.queries[query.ID] = query

	return query, nil
}

func (f *fakeStore) Delete(_ context.Context, tenantID, id uuid.UUID) error {
	if query, has := f.queries[id]; has && query.TenantID == tenantID {
		delete(f.queries, id)
	}

	return nil
}

type fakeAccess struct{ role string }

func (f fakeAccess) RoleIn(context.Context, auth.Actor, uuid.UUID) (string, string, error) {
	return "tenant", f.role, nil
}

func service(role tenant.Role, repo *fakeRepo) (*Service, *fakeStore) {
	store := &fakeStore{queries: map[uuid.UUID]Query{}}

	return NewService(repo, store, fakeAccess{role: string(role)}, func() time.Time { return time.Unix(1_000_000, 0).UTC() }), store
}

// A query reads at most what one answer is built from, and answers at most
// what one table shows: more is refused with a reason to narrow it.
func TestServiceExecuteBounds(t *testing.T) {
	t.Parallel()

	tenantID, actor := uuid.New(), auth.Actor{}
	spec := Spec{Measure: "tps", Aggregate: AggregateBest, Window: Window7d}

	small := &fakeRepo{rows: example}
	svc, _ := service(tenant.RoleViewer, small)
	result, err := svc.Execute(t.Context(), actor, tenantID, spec)
	require.NoError(t, err, "a viewer may ask")
	require.Equal(t, maxRows+1, small.asked, "one row more than the bound tells a selection is too wide")
	require.Len(t, result.Rows, 1)

	wide := &fakeRepo{rows: slices.Repeat(example, maxRows/len(example)+1)}
	svc, _ = service(tenant.RoleViewer, wide)
	_, err = svc.Execute(t.Context(), actor, tenantID, spec)
	require.Equal(t, errs.CodeLimit, errs.CodeOf(err))

	many := make([]Row, 0, maxGroups+1)
	for i := range maxGroups + 1 {
		many = append(many, row(i+1, float64(i), warehouse(strconv.Itoa(i)), nil))
	}
	svc, _ = service(tenant.RoleViewer, &fakeRepo{rows: many})
	_, err = svc.Execute(t.Context(), actor, tenantID, Spec{
		Measure: "tps", Aggregate: AggregateBest, Window: WindowAll, Rows: []string{PrefixInput + "warehouses"},
	})
	require.Equal(t, errs.CodeLimit, errs.CodeOf(err), "more groups than a table shows")

	_, err = svc.Execute(t.Context(), actor, tenantID, Spec{Measure: "tps"})
	require.Equal(t, errs.CodeInvalid, errs.CodeOf(err))
}

// A catalog is described for a valid look only.
func TestServiceDescribe(t *testing.T) {
	t.Parallel()

	tenantID, actor := uuid.New(), auth.Actor{}
	svc, _ := service(tenant.RoleViewer, &fakeRepo{rows: example})

	catalog, err := svc.Describe(t.Context(), actor, tenantID, Look{
		Measure: "tps", Window: Window7d, Dimensions: []string{DimProvider},
	})
	require.NoError(t, err)
	require.Equal(t, []Value{{Value: "yc", Rows: 5}}, catalog.Values[DimProvider])

	for name, look := range map[string]Look{
		"no measure": {Window: Window7d},
		"no window":  {Measure: "tps"},
		"odd dims":   {Measure: "tps", Window: WindowAll, Dimensions: []string{"nope"}},
		"seven of them": {
			Measure: "tps", Window: WindowAll,
			Dimensions: []string{"test", "version", "class", "origin", "provider", "region", "hardware"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := svc.Describe(t.Context(), actor, tenantID, look)
			require.Equal(t, errs.CodeInvalid, errs.CodeOf(err))
		})
	}
}

// A saved query keeps its spec under a name; a viewer reads and may not
// change; a member saves, lists newest first, reads and forgets.
func TestServiceSavedQueries(t *testing.T) {
	t.Parallel()

	tenantID, other := uuid.New(), uuid.New()
	member, viewer := auth.Actor{}, auth.Actor{}
	// One store behind both roles.
	store := &fakeStore{queries: map[uuid.UUID]Query{}}
	svc := NewService(&fakeRepo{}, store, fakeAccess{role: string(tenant.RoleMember)}, time.Now)
	readonly := NewService(&fakeRepo{}, store, fakeAccess{role: string(tenant.RoleViewer)}, time.Now)

	spec := Spec{Measure: "tps", Aggregate: AggregateMedian, Window: WindowAll}
	saved, err := svc.Save(t.Context(), member, Query{TenantID: tenantID, Name: "  nightly  ", Spec: spec})
	require.NoError(t, err)
	require.Equal(t, "nightly", saved.Name)
	require.NotEqual(t, uuid.Nil, saved.ID, "a new query gets an id")
	require.Equal(t, tenantID, saved.TenantID)

	_, err = readonly.Save(t.Context(), viewer, Query{TenantID: tenantID, Name: "nope", Spec: spec})
	require.Equal(t, errs.CodeForbidden, errs.CodeOf(err))
	require.Equal(t, "viewers_cannot_save_queries", reasonOf(err))

	for name, query := range map[string]Query{
		"no name":       {TenantID: tenantID, Spec: spec},
		"a bad spec":    {TenantID: tenantID, Name: "x", Spec: Spec{Measure: "tps"}},
		"a bad measure": {TenantID: tenantID, Name: "x", Spec: Spec{Measure: "!", Aggregate: AggregateBest, Window: WindowAll}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := svc.Save(t.Context(), member, query)
			require.Equal(t, errs.CodeInvalid, errs.CodeOf(err))
		})
	}

	// Replacing keeps the id and the creation time.
	saved.Name, saved.Description = "nightly tpc-c", "the usual"
	replaced, err := svc.Save(t.Context(), member, saved)
	require.NoError(t, err)
	require.Equal(t, saved.ID, replaced.ID)
	require.Equal(t, saved.CreatedAt, replaced.CreatedAt)
	require.Equal(t, "nightly tpc-c", replaced.Name)

	got, err := readonly.Query(t.Context(), viewer, tenantID, saved.ID)
	require.NoError(t, err)
	require.Equal(t, replaced, got)
	_, err = readonly.Query(t.Context(), viewer, other, saved.ID)
	require.Equal(t, errs.CodeNotFound, errs.CodeOf(err), "another tenant's query is no query")

	second, err := svc.Save(t.Context(), member, Query{TenantID: tenantID, Name: "weekly", Spec: spec})
	require.NoError(t, err)
	second.CreatedAt = time.Unix(9, 0).UTC()
	store.queries[second.ID] = second
	listed, err := readonly.Queries(t.Context(), viewer, tenantID)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{second.ID, saved.ID}, []uuid.UUID{listed[0].ID, listed[1].ID}, "newest first")

	require.Equal(t, errs.CodeForbidden, errs.CodeOf(readonly.Delete(t.Context(), viewer, tenantID, saved.ID)))
	require.NoError(t, svc.Delete(t.Context(), member, tenantID, saved.ID))
	_, err = svc.Query(t.Context(), member, tenantID, saved.ID)
	require.Equal(t, errs.CodeNotFound, errs.CodeOf(err))
}

func reasonOf(err error) string {
	reason, _ := errs.ReasonOf(err)

	return reason
}

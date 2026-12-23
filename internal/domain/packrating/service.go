// Package packrating ranks the versions of one test by the results
// their runs recorded, the way the test's rank declarations say: the rank's
// measure and aggregate, its compare_by inputs and labels that must match,
// and its partition (design §12.4).
package packrating

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// SystemOwner is the owner whose tests the global rating covers: the
// shared area.
const SystemOwner = packages.SharedOwner

// Origins of a recorded result: provisioned machines or brought hardware.
const (
	OriginProvisioned = "provisioned"
	OriginBrought     = "brought"
)

// DefaultLimit is the page size when a query sets none.
const DefaultLimit = 50

// Aggregates of a rank: the best value, the median, or the latest run's.
const (
	AggregateBest   = "best"
	AggregateMedian = "median"
	AggregateLatest = "latest"
)

// half is where the median sits among the sorted values, as percentile_cont
// takes it.
const half = 0.5

// Query narrows the rating of one test.
type Query struct {
	Owner  string
	Name   string
	Rank   string
	Period string // 7d | 30d | 90d | 1y | all
	Origin string // empty is any; provisioned or brought
	Limit  int    // 0 is DefaultLimit
	Offset int
}

// Entry is one rated row: a version of the test in one table. Places count
// inside the table (same rank, row labels, compare_by and partition values),
// so versions of the test compete with each other.
type Entry struct {
	Rank    int
	TableID string
	// Test is the rated release, owner/name@version.
	Test       string
	Key        string
	Measure    string
	Aggregate  string
	Unit       string
	Better     string
	Value      float64
	Median     float64
	Runs       int
	LastRunAt  time.Time
	RunID      uuid.UUID
	RunAt      time.Time
	Class      string
	Hardware   string
	Origin     string
	Provider   string
	Region     string
	Labels     map[string]string
	Compare    map[string]string
	Partition  map[string]string
	TenantName string // the tenant's public name; global rating only
	// Machines are the loaded machines of the run holding the value.
	Machines []spec.HardwareGroup
}

// Page is one page of entries.
type Page struct {
	Entries []Entry
}

// Scope selects the runs a rating reads: one tenant's runs opted into the
// tenant rating, or the runs every tenant published to the global one. Only
// completed, not deleted runs count.
type Scope struct {
	Test     string // owner/name
	TenantID string // empty is the global rating
	Since    time.Time
}

// Row is one recorded result with the facts the rating groups by.
type Row struct {
	Version    string
	Measure    string
	Unit       string
	Better     string
	Value      float64
	Labels     map[string]string
	Class      string
	Hardware   string
	Origin     string
	Provider   string
	Region     string
	RunID      uuid.UUID
	RecordedAt time.Time
	FinishedAt time.Time
	TenantName string
	Inputs     map[string]any // the launch inputs the run stored
	// Machines are the run's loaded machines as people read them; none for
	// a run that did not report them.
	Machines []spec.HardwareGroup
}

// Filter is one rank declaration's rows.
type Filter struct {
	Versions []string
	Measure  string
	Origin   string
}

// Repository reads recorded results under a scope.
type Repository interface {
	// Versions are the versions of the scope's test that recorded rows.
	Versions(ctx context.Context, scope Scope) ([]string, error)
	Rows(ctx context.Context, scope Scope, f Filter) ([]Row, error)
	// Rated are the owner's tests with results published to the global rating
	// since the time, by name.
	Rated(ctx context.Context, owner string, since time.Time) ([]Rated, error)
}

// Rated is a test with globally published results: its name without the owner
// and how many runs published them.
type Rated struct {
	Name string
	Runs int
}

// Releases reads a release under the viewer's area rule.
type Releases interface {
	ReleaseOf(ctx context.Context, tenantID *uuid.UUID, owner, name, ver string) (packages.Release, error)
}

// Service is the rating of tests.
type Service struct {
	repo     Repository
	releases Releases
	now      func() time.Time
}

// NewService builds the rating over recorded results and pinned manifests.
func NewService(repo Repository, releases Releases, now func() time.Time) *Service {
	return &Service{repo: repo, releases: releases, now: now}
}

// Tenant ranks a test over the tenant's runs opted into the tenant rating.
func (s *Service) Tenant(ctx context.Context, tenantID uuid.UUID, query Query) (Page, error) {
	test, err := testOf(query.Owner, query.Name)
	if err != nil {
		return Page{}, err
	}

	return s.page(ctx, test, tenantID.String(), &tenantID, query)
}

// Public ranks a system test over the runs published to the global rating.
func (s *Service) Public(ctx context.Context, query Query) (Page, error) {
	test, err := testOf(SystemOwner, query.Name)
	if err != nil {
		return Page{}, err
	}

	return s.page(ctx, test, "", nil, query)
}

// PublicTests are the system tests with results published to the global
// rating in the period: what the public rating can show.
func (s *Service) PublicTests(ctx context.Context, period string) ([]Rated, error) {
	since, err := sinceOf(period, s.now())
	if err != nil {
		return nil, err
	}

	return s.repo.Rated(ctx, SystemOwner, since)
}

// testOf is a test's name out of its parts.
func testOf(owner, name string) (string, error) {
	mod, err := version.ParseModule(owner + "/" + name + "@v1")
	if err != nil {
		return "", errs.Invalid("owner/name " + owner + "/" + name).Because("pack_inputs_invalid")
	}

	return mod.Path(), nil
}

func (s *Service) page(ctx context.Context, test, tenantID string, viewer *uuid.UUID, query Query) (Page, error) {
	since, err := sinceOf(query.Period, s.now())
	if err != nil {
		return Page{}, err
	}

	scope := Scope{Test: test, TenantID: tenantID, Since: since}

	versions, err := s.repo.Versions(ctx, scope)
	if err != nil {
		return Page{}, err
	}

	decls, err := s.declarations(ctx, viewer, test, versions, query.Rank)
	if err != nil {
		return Page{}, err
	}

	entries := []Entry{}

	for i := range decls {
		decl := &decls[i]
		filter := Filter{Versions: decl.versions, Measure: decl.rank.Measure, Origin: query.Origin}

		rows, err := s.repo.Rows(ctx, scope, filter)
		if err != nil {
			return Page{}, err
		}

		entries = append(entries, decl.tables(rows)...)
	}

	return Page{Entries: placed(entries, query.Limit, query.Offset)}, nil
}

// declaration is one rank as declared: the versions of a test that declare
// it identically share it, so each distinct declaration is read once.
type declaration struct {
	test     string // owner/name
	rank     abi.RankM
	inputs   map[string]bool           // the test's inputs: a compare_by name is an input or a platform label
	defaults map[string]map[string]any // declared defaults by version
	versions []string
}

// shape is what makes two declarations of a test the same.
type shape struct {
	key       string
	measure   string
	aggregate string
	compareBy string
	partition string
}

func shapeOf(rank abi.RankM) shape {
	return shape{
		key: rank.Key, measure: rank.Measure, aggregate: rank.Aggregate,
		compareBy: strings.Join(rank.CompareBy, ","), partition: strings.Join(rank.Partition, ","),
	}
}

// declarations loads the manifests of the test's versions and
// collects their ranks by identical declaration; a version the viewer cannot
// see is left out.
func (s *Service) declarations(ctx context.Context, viewer *uuid.UUID, test string, versions []string, rankKey string,
) ([]declaration, error,
) {
	owner, name, _ := strings.Cut(test, "/")
	collected := &collector{test: test, shapes: map[shape]*declaration{}}

	for _, ver := range versions {
		release, err := s.releases.ReleaseOf(ctx, viewer, owner, name, ver)
		if errs.CodeOf(err) == errs.CodeNotFound {
			continue
		}

		if err != nil {
			return nil, err
		}

		if release.Test != nil {
			collected.add(release.Test, ver, rankKey)
		}
	}

	return collected.sorted(), nil
}

// collector gathers the ranks of the test's releases by identical
// declaration, in the order they were first met.
type collector struct {
	test   string
	shapes map[shape]*declaration
	order  []shape
}

// add takes the test's ranks a reader may compare by; rankKey narrows them
// to one.
func (c *collector) add(test *abi.TestManifest, ver, rankKey string) {
	for _, rank := range test.Ranks {
		if rankKey != "" && rank.Key != rankKey {
			continue
		}

		if !publicComparisonInputs(test, rank) {
			continue
		}

		c.addRank(test, rank, ver)
	}
}

func (c *collector) addRank(test *abi.TestManifest, rank abi.RankM, ver string) {
	form := shapeOf(rank)

	decl, ok := c.shapes[form]
	if !ok {
		decl = newDeclaration(c.test, test, rank)
		c.shapes[form] = decl
		c.order = append(c.order, form)
	}

	decl.versions = append(decl.versions, ver)
	decl.defaults[ver] = defaultsOf(test)
}

// defaultsOf are the test's input defaults by their key.
func defaultsOf(test *abi.TestManifest) map[string]any {
	out := make(map[string]any, len(test.Inputs))

	for _, input := range test.Inputs {
		out[input.Key] = input.Default
	}

	return out
}

// sorted are the declarations by what the rank compares and partitions by and
// how it aggregates.
func (c *collector) sorted() []declaration {
	slices.SortFunc(c.order, func(a, b shape) int {
		return strings.Compare(a.compareBy+"/"+a.partition+"/"+a.aggregate, b.compareBy+"/"+b.partition+"/"+b.aggregate)
	})

	out := make([]declaration, 0, len(c.order))
	for _, form := range c.order {
		out = append(out, *c.shapes[form])
	}

	return out
}

func newDeclaration(name string, test *abi.TestManifest, rank abi.RankM) *declaration {
	decl := &declaration{test: name, rank: rank, inputs: map[string]bool{}, defaults: map[string]map[string]any{}}
	for _, input := range test.Inputs {
		decl.inputs[input.Key] = true
	}

	return decl
}

// Inputs used as grouping keys are shown to readers. A missing or
// ambiguous field descriptor cannot establish that a launch input is safe.
func publicComparisonInputs(test *abi.TestManifest, rank abi.RankM) bool {
	declared := make(map[string]bool, len(test.Inputs))
	for _, input := range test.Inputs {
		declared[input.Key] = true
	}

	var schema schemapb.Schema

	metadata := len(test.Schema) > 0 &&
		(protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(test.Schema, &schema) == nil

	for _, key := range rank.CompareBy {
		if !declared[key] {
			continue
		}

		if !metadata {
			return false
		}

		count := 0

		for _, field := range schema.GetFields() {
			if field.GetName() != key {
				continue
			}

			if field.GetSecret() {
				return false
			}

			count++
		}

		if count != 1 {
			return false
		}
	}

	return true
}

// tableKey is what must match for two results to compete: the version, the
// row's own labels, the compare_by values and the partition values.
type tableKey struct {
	Version   string            `json:"version"`
	Labels    map[string]string `json:"labels,omitempty"`
	Compare   map[string]string `json:"compare,omitempty"`
	Partition map[string]string `json:"partition,omitempty"`
}

// tables groups the rows into competing tables and folds each of them.
func (d *declaration) tables(rows []Row) []Entry {
	groups := map[string][]*Row{}
	keys := map[string]tableKey{}

	for i := range rows {
		key := d.keyOf(&rows[i])
		text := canonical(key)
		groups[text] = append(groups[text], &rows[i])

		keys[text] = key
	}

	out := make([]Entry, 0, len(groups))
	for text, group := range groups {
		out = append(out, d.entry(keys[text], group))
	}

	return out
}

func (d *declaration) keyOf(row *Row) tableKey {
	key := tableKey{Version: row.Version, Labels: row.Labels, Compare: map[string]string{}, Partition: map[string]string{}}

	for _, name := range d.rank.CompareBy {
		if d.inputs[name] {
			key.Compare[name] = textOf(effective(row.Inputs, name, d.defaults[row.Version][name]))
		} else {
			key.Compare[name] = labelOf(name, row)
		}
	}

	for _, name := range d.rank.Partition {
		key.Partition[name] = labelOf(name, row)
	}

	return key
}

// effective is the value an input had at the run: the one the launch set or
// the declared default; nil when neither says.
func effective(inputs map[string]any, name string, fallback any) any {
	if v, ok := inputs[name]; ok {
		return v
	}

	return fallback
}

func labelOf(name string, row *Row) string {
	switch name {
	case "hw_class":
		return row.Class
	case "hw_fingerprint":
		return row.Hardware
	case "origin":
		return row.Origin
	case "provider":
		return row.Provider
	}

	return ""
}

// textOf renders an input value the way the launch stored it: a number
// without exponent, a bool, a string.
func textOf(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	}

	return fmt.Sprint(value)
}

// canonical is the sorted JSON of a key: a stable identity for grouping.
func canonical(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}

	return string(raw)
}

type aggregate struct {
	value     float64
	run       Row
	median    float64
	runs      int
	lastRunAt time.Time
}

func (d *declaration) entry(key tableKey, rows []*Row) Entry {
	agg := aggregateOf(rows, d.rank.Aggregate)

	return Entry{
		Test: d.test + "@" + key.Version, Key: d.rank.Key, Measure: d.rank.Measure, Aggregate: d.rank.Aggregate,
		Unit: agg.run.Unit, Better: agg.run.Better, Value: agg.value, Median: agg.median, Runs: agg.runs,
		LastRunAt: agg.lastRunAt, RunID: agg.run.RunID, RunAt: agg.run.FinishedAt,
		Class: agg.run.Class, Hardware: agg.run.Hardware, Origin: agg.run.Origin, Provider: agg.run.Provider,
		Region: agg.run.Region, Labels: key.Labels, Compare: key.Compare, Partition: key.Partition,
		TenantName: agg.run.TenantName, Machines: agg.run.Machines,
	}
}

// aggregateOf folds a table's rows by the rank's aggregate. The median and
// the run count sit beside every value; the run is the one holding the value
// (for the median, the run nearest to it).
func aggregateOf(rows []*Row, name string) aggregate {
	agg := aggregate{runs: len(rows), median: medianOf(valuesOf(rows)), lastRunAt: rows[0].FinishedAt}
	for _, row := range rows[1:] {
		if row.FinishedAt.After(agg.lastRunAt) {
			agg.lastRunAt = row.FinishedAt
		}
	}

	agg.run = latestOf(rows)

	switch name {
	case AggregateBest:
		agg.run = bestOf(rows, rows[0].Better != "lower")
	case AggregateMedian:
		agg.run = nearestOf(rows, agg.median)
	}

	agg.value = agg.run.Value

	return agg
}

func valuesOf(rows []*Row) []float64 {
	values := make([]float64, 0, len(rows))
	for _, row := range rows {
		values = append(values, row.Value)
	}

	return values
}

// bestOf is the best value by the measure's direction; the later recording
// wins a tie.
func bestOf(rows []*Row, higher bool) Row {
	best := rows[0]
	for _, row := range rows[1:] {
		beats := row.Value != best.Value && (row.Value > best.Value) == higher
		later := row.Value == best.Value && row.RecordedAt.After(best.RecordedAt)

		if beats || later {
			best = row
		}
	}

	return *best
}

func latestOf(rows []*Row) Row {
	last := rows[0]
	for _, row := range rows[1:] {
		if row.RecordedAt.After(last.RecordedAt) {
			last = row
		}
	}

	return *last
}

// nearestOf is the run whose value is nearest to the median; the later
// recording wins a tie.
func nearestOf(rows []*Row, median float64) Row {
	near, nearDist := rows[0], math.Abs(rows[0].Value-median)
	for _, row := range rows[1:] {
		dist := math.Abs(row.Value - median)

		if dist < nearDist || dist == nearDist && row.RecordedAt.After(near.RecordedAt) {
			near, nearDist = row, dist
		}
	}

	return *near
}

// medianOf is the middle of the values, interpolated as percentile_cont does.
func medianOf(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}

	slices.Sort(values)
	pos := half * float64(len(values)-1)
	lo, hi := int(math.Floor(pos)), int(math.Ceil(pos))

	return values[lo] + (values[hi]-values[lo])*(pos-float64(lo))
}

// placed numbers the entries inside their tables, orders the tables and cuts
// the page: limit + 1 entries, so the caller sees whether a next page exists.
func placed(entries []Entry, limit, offset int) []Entry {
	if limit <= 0 {
		limit = DefaultLimit
	}

	leagues := map[string][]int{}
	keys := []string{}

	for i := range entries {
		league := leagueOf(&entries[i])
		if _, ok := leagues[league]; !ok {
			keys = append(keys, league)
		}

		leagues[league] = append(leagues[league], i)
	}

	slices.Sort(keys)

	out := make([]Entry, 0, len(entries))

	for _, league := range keys {
		members := leagues[league]
		slices.SortFunc(members, func(left, right int) int { return compareEntries(&entries[left], &entries[right]) })

		group := sha256.Sum256([]byte(league))

		for pos, i := range members {
			entries[i].Rank = pos + 1
			entries[i].TableID = hex.EncodeToString(group[:])
			out = append(out, entries[i])
		}
	}

	if offset >= len(out) {
		return []Entry{}
	}

	if offset > 0 {
		out = out[offset:]
	}

	if len(out) > limit+1 {
		out = out[:limit+1]
	}

	return out
}

// leagueOf names the table an entry competes in, without its version.
func leagueOf(entry *Entry) string {
	return canonical(struct {
		Measure   string            `json:"measure"`
		Unit      string            `json:"unit"`
		Better    string            `json:"better"`
		Aggregate string            `json:"aggregate"`
		Key       string            `json:"key"`
		Labels    map[string]string `json:"labels,omitempty"`
		Compare   map[string]string `json:"compare,omitempty"`
		Partition map[string]string `json:"partition,omitempty"`
	}{
		entry.Measure, entry.Unit, entry.Better, entry.Aggregate,
		entry.Key, entry.Labels, entry.Compare, entry.Partition,
	})
}

func compareEntries(left, right *Entry) int {
	if left.Value != right.Value {
		if (left.Value > right.Value) == (left.Better != "lower") {
			return -1
		}

		return 1
	}

	if !left.LastRunAt.Equal(right.LastRunAt) {
		return right.LastRunAt.Compare(left.LastRunAt)
	}

	return strings.Compare(left.Test, right.Test)
}

// sinceOf is the start of the period; "all" is the beginning of time.
func sinceOf(period string, now time.Time) (time.Time, error) {
	switch period {
	case "", "30d":
		return now.AddDate(0, 0, -30), nil
	case "7d":
		return now.AddDate(0, 0, -7), nil
	case "90d":
		return now.AddDate(0, 0, -90), nil
	case "1y":
		return now.AddDate(-1, 0, 0), nil
	case "all":
		return time.Time{}, nil
	}

	return time.Time{}, errs.Invalid("period " + period).Because("pack_inputs_invalid")
}

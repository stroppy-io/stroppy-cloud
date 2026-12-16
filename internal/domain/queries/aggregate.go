package queries

import (
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Row is one recorded value with the facts of its run, as the store reads it.
type Row struct {
	Pack     string
	Test     string
	Value    float64
	Unit     string
	Better   string
	Labels   map[string]string
	Class    string
	Hardware string
	Origin   string
	Provider string
	Region   string
	RunID    uuid.UUID
	// RecordedAt is when the value was recorded; Inputs are the launch
	// inputs that are no secrets, as text.
	RecordedAt time.Time
	Inputs     map[string]string
}

// dimension is what a row is under a dimension: there for a fact the run
// has, absent for one it has not.
func dimension(row *Row, name string) (string, bool) {
	if key, isLabel := strings.CutPrefix(name, PrefixLabel); isLabel {
		value, has := row.Labels[key]

		return value, has
	}

	if key, isInput := strings.CutPrefix(name, PrefixInput); isInput {
		value, has := row.Inputs[key]

		return value, has
	}

	switch name {
	case DimTest:
		return row.Test, row.Test != ""
	case DimPack:
		return row.Pack, row.Pack != ""
	case DimVersion:
		_, version, found := strings.Cut(row.Pack, "@")

		return version, found
	case DimClass:
		return row.Class, row.Class != ""
	case DimHardware:
		return row.Hardware, row.Hardware != ""
	case DimOrigin:
		return row.Origin, row.Origin != ""
	case DimProvider:
		return row.Provider, row.Provider != ""
	case DimRegion:
		return row.Region, row.Region != ""
	default:
		return "", false
	}
}

// Group is one answer row: the runs that were the same under the query's
// dimensions, with their aggregate.
type Group struct {
	// Key is the group's value under each dimension of the spec's rows.
	Key       map[string]string `json:"key"`
	Value     float64           `json:"value"`
	Median    float64           `json:"median"`
	Runs      int               `json:"runs"`
	LastRunAt time.Time         `json:"last_run_at"`
	// RunID is the run that holds the value.
	RunID uuid.UUID `json:"run_id"`
}

// Result is what a query answers.
type Result struct {
	Measure   string   `json:"measure"`
	Test      string   `json:"test,omitempty"`
	Unit      string   `json:"unit,omitempty"`
	Better    string   `json:"better,omitempty"`
	Aggregate string   `json:"aggregate"`
	Columns   []string `json:"columns"`
	Rows      []Group  `json:"rows"`
}

// TooManyGroups reports whether the answer is more than one table shows.
func (r Result) TooManyGroups() bool {
	return len(r.Rows) > maxGroups
}

// Aggregate reads the rows that pass the filters as the spec says: a row
// per combination of the columns' values, the best first.
func Aggregate(rows []Row, spec Spec) Result {
	out := Result{
		Measure: spec.Measure, Test: spec.Test, Aggregate: spec.Aggregate,
		Columns: append([]string{}, spec.Rows...), Rows: []Group{},
	}
	groups := map[string][]int{}

	for index := range rows {
		if !passes(&rows[index], spec.Where) {
			continue
		}

		if out.Unit == "" {
			out.Unit, out.Better = rows[index].Unit, rows[index].Better
		}

		key := groupKey(&rows[index], spec.Rows)
		groups[key] = append(groups[key], index)
	}

	for _, key := range slices.Sorted(maps.Keys(groups)) {
		out.Rows = append(out.Rows, aggregate(rows, groups[key], spec.Aggregate, out.Better, spec.Rows))
	}

	sortRows(out.Rows, out.Better)

	return out
}

// passes: the row is under every filter one of the named values; a filter
// on a fact the run does not have leaves the row out.
func passes(row *Row, where map[string][]string) bool {
	for name, values := range where {
		value, has := dimension(row, name)
		if !has || !slices.Contains(values, value) {
			return false
		}
	}

	return true
}

// groupKey is a row's key as one text, whatever the order of its map.
func groupKey(row *Row, columns []string) string {
	parts := make([]string, 0, len(columns))
	for _, column := range columns {
		value, _ := dimension(row, column)
		parts = append(parts, column+"="+value)
	}

	return strings.Join(parts, "\x00")
}

// keyOf is the row's value under each column; a column the row has no fact
// for is left out.
func keyOf(row *Row, columns []string) map[string]string {
	key := make(map[string]string, len(columns))
	for _, column := range columns {
		if value, has := dimension(row, column); has {
			key[column] = value
		}
	}

	return key
}

// aggregate is one group: its value as the aggregate reads it, the median,
// how many runs and when the latest of them recorded.
func aggregate(rows []Row, members []int, aggregate, direction string, columns []string) Group {
	values := make([]float64, 0, len(members))
	holds, last := &rows[members[0]], &rows[members[0]]

	for _, index := range members {
		row := &rows[index]
		values = append(values, row.Value)

		if row.RecordedAt.After(last.RecordedAt) {
			last = row
		}

		if better(row, holds, direction) {
			holds = row
		}
	}

	sort.Float64s(values)

	value := holds.Value

	switch aggregate {
	case AggregateMedian:
		// The median itself is the value; the run nearest to it holds it.
		holds = medianHolder(values, rows, members)
		value = median(values)
	case AggregateLatest:
		holds = last
	case AggregateBest:
	}

	return Group{
		Key: keyOf(&rows[members[0]], columns), Value: value, Median: median(values), Runs: len(members),
		LastRunAt: last.RecordedAt, RunID: holds.RunID,
	}
}

// better: the row's value is the better one under the measure's direction
// — the greater unless lower is better —, a later recording winning a tie.
func better(row, holds *Row, direction string) bool {
	if row.Value == holds.Value {
		return row.RecordedAt.After(holds.RecordedAt)
	}

	if direction == BetterLower {
		return row.Value < holds.Value
	}

	return row.Value > holds.Value
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}

	position := half * float64(len(values)-1)
	low := int(math.Floor(position))

	if low == len(values)-1 {
		return values[low]
	}

	return values[low] + (position-float64(low))*(values[low+1]-values[low])
}

// medianHolder is the run recorded nearest to the median, for the median to
// be shown with a run.
func medianHolder(values []float64, rows []Row, members []int) *Row {
	want := median(values)
	nearest := &rows[members[0]]

	for _, index := range members {
		if math.Abs(rows[index].Value-want) < math.Abs(nearest.Value-want) {
			nearest = &rows[index]
		}
	}

	return nearest
}

// sortRows puts the best value first; what "best" is follows the measure's
// direction, and is the greater value when none is recorded. Rows of one
// value keep the order of their keys.
func sortRows(rows []Group, direction string) {
	lower := direction == BetterLower

	sort.SliceStable(rows, func(first, second int) bool {
		if rows[first].Value == rows[second].Value {
			return false
		}

		if lower {
			return rows[first].Value < rows[second].Value
		}

		return rows[first].Value > rows[second].Value
	})
}

// Measure is a measure the tenant's runs recorded, with the last unit and
// direction they gave it.
type Measure struct {
	Measure string `json:"measure"`
	Test    string `json:"test"`
	Unit    string `json:"unit,omitempty"`
	Better  string `json:"better,omitempty"`
	Rows    int    `json:"rows"`
	// Pack is the release (owner/name@version) of the latest row; its words
	// name the measure and the test.
	Pack string `json:"pack"`
}

// Value is one value of a dimension with the rows behind it.
type Value struct {
	Value string `json:"value"`
	Rows  int    `json:"rows"`
}

// Catalog is what the builder offers for a measure: the inputs and labels
// its rows carry and the values of the dimensions asked for.
type Catalog struct {
	Measure Measure            `json:"measure"`
	Inputs  []string           `json:"inputs"`
	Labels  []string           `json:"labels"`
	Values  map[string][]Value `json:"values"`
	// Truncated: a dimension had more values than are listed.
	Truncated bool `json:"truncated,omitempty"`
}

// Look is what a catalog describes: a measure's rows in a window and the
// dimensions whose values are listed.
type Look struct {
	Measure    string   `json:"measure"`
	Test       string   `json:"test,omitempty"`
	Window     string   `json:"window"`
	Dimensions []string `json:"dimensions"`
}

// Describe reads the builder's catalog over the measure's rows.
func Describe(rows []Row, look Look) Catalog {
	out := Catalog{
		Measure: Measure{Measure: look.Measure, Test: look.Test},
		Inputs:  []string{}, Labels: []string{}, Values: map[string][]Value{},
	}
	inputs, labels := map[string]bool{}, map[string]bool{}
	counts := map[string]map[string]int{}

	for index := range rows {
		row := &rows[index]
		if out.Measure.Unit == "" {
			out.Measure.Unit, out.Measure.Better = row.Unit, row.Better
		}

		out.Measure.Rows++

		for key := range row.Inputs {
			inputs[key] = true
		}

		for key := range row.Labels {
			labels[key] = true
		}

		for _, name := range look.Dimensions {
			value, has := dimension(row, name)
			if !has {
				continue
			}

			if counts[name] == nil {
				counts[name] = map[string]int{}
			}

			counts[name][value]++
		}
	}

	out.Inputs, out.Labels = listed(inputs), listed(labels)

	for _, name := range look.Dimensions {
		values := make([]Value, 0, len(counts[name]))

		for value, count := range counts[name] {
			values = append(values, Value{Value: value, Rows: count})
		}

		slices.SortFunc(values, func(first, second Value) int { return strings.Compare(first.Value, second.Value) })

		if len(values) > maxValues {
			values, out.Truncated = values[:maxValues], true
		}

		out.Values[name] = values
	}

	return out
}

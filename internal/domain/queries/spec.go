package queries

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Aggregates of a query: the best value, the median or the latest run's.
const (
	AggregateBest   = "best"
	AggregateMedian = "median"
	AggregateLatest = "latest"
)

// Windows of a query, as the contract lists them.
const (
	Window7d  = "7d"
	Window30d = "30d"
	Window90d = "90d"
	Window1y  = "1y"
	WindowAll = "all"
)

// Better directions a measure is recorded with.
const (
	BetterHigher = "higher"
	BetterLower  = "lower"
)

// The facts of a run a query can narrow and group by, beside the labels the
// measure recorded (`label.<key>`) and the launch inputs that are no
// secrets (`input.<key>`).
const (
	DimTest     = "test"
	DimVersion  = "version"
	DimClass    = "class"
	DimHardware = "hardware"
	DimOrigin   = "origin"
	DimProvider = "provider"
	DimRegion   = "region"

	PrefixLabel = "label."
	PrefixInput = "input."
)

const (
	// maxRows bounds what one query reads; more is refused, not read in part.
	maxRows = 20000
	// maxGroups bounds what one query answers.
	maxGroups = 500
	// maxColumns is how many dimensions a query groups by.
	maxColumns = 3
	// maxLookDimensions is how many dimensions a catalog lists the values of:
	// the columns and the filters'.
	maxLookDimensions = 2 * maxColumns
	// maxValues bounds the values one filter names and one dimension lists.
	maxValues = 50
	// maxMeasures bounds the measures a tenant's choice is read from.
	maxMeasures = 500
	// maxValueLength bounds a filter value's text.
	maxValueLength = 256
	// maxNameLength bounds a saved query's name.
	maxNameLength = 128
	// maxQueries bounds the saved queries one listing returns.
	maxQueries = 100
	// half is where the median sits among the sorted values.
	half = 0.5
	// The windows' lengths; `all` has none.
	day     = 24 * time.Hour
	week    = 7 * day
	month   = 30 * day
	quarter = 90 * day
	year    = 365 * day
)

var (
	// keyPattern is a measure's or an input's key.
	keyPattern = regexp.MustCompile(abi.KeyPattern)
	// testPattern is a test's name, owner/name.
	testPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*/[a-z][a-z0-9_-]*$`)
)

// Spec is a query: a measure, the runs' window, the filters and the columns.
type Spec struct {
	Measure   string `json:"measure"`
	Test      string `json:"test,omitempty"`
	Aggregate string `json:"aggregate"`
	Window    string `json:"window"`
	// Rows are the dimensions each answer row is one combination of, in the
	// order the columns show them.
	Rows  []string            `json:"rows,omitempty"`
	Where map[string][]string `json:"where,omitempty"`
}

// Validate refuses a spec the query cannot answer.
func (s Spec) Validate() error {
	if !keyPattern.MatchString(s.Measure) {
		return errs.Invalid("a query names a measure").Because("query_measure_required")
	}

	if !validAggregate(s.Aggregate) {
		return errs.Invalid("aggregate must be best, median or latest").Because("query_aggregate_invalid")
	}

	if !ValidWindow(s.Window) {
		return errs.Invalid("window must be 7d, 30d, 90d, 1y or all").Because("query_window_invalid")
	}

	if s.Test != "" && !testPattern.MatchString(s.Test) {
		return errs.Invalid("test must be owner/name").Because("query_test_invalid")
	}

	return s.validateColumns()
}

func (s Spec) validateColumns() error {
	if len(s.Rows) > maxColumns {
		return limit("a query groups by at most three dimensions")
	}

	for _, column := range s.Rows {
		if !ValidDimension(column) {
			return unknownDimension(column)
		}
	}

	return s.validateWhere()
}

func (s Spec) validateWhere() error {
	for dimension, values := range s.Where {
		if !ValidDimension(dimension) {
			return unknownDimension(dimension)
		}

		if err := validateValues(values); err != nil {
			return err
		}
	}

	return nil
}

func validateValues(values []string) error {
	if len(values) == 0 {
		return errs.Invalid("a filter names at least one value").Because("query_value_invalid")
	}

	if len(values) > maxValues {
		return limit("a filter names at most fifty values")
	}

	for _, value := range values {
		if value == "" || len(value) > maxValueLength {
			return errs.Invalid("a filter value is a short non-empty text").Because("query_value_invalid")
		}
	}

	return nil
}

func unknownDimension(name string) error {
	return errs.Invalid("unknown dimension "+name).Because("query_dimension_invalid", "dimension", name)
}

func validAggregate(aggregate string) bool {
	switch aggregate {
	case AggregateBest, AggregateMedian, AggregateLatest:
		return true
	default:
		return false
	}
}

// ValidWindow names the windows a query opens over.
func ValidWindow(window string) bool {
	switch window {
	case Window7d, Window30d, Window90d, Window1y, WindowAll:
		return true
	default:
		return false
	}
}

// windowLength is how long a window is; `all` has no length.
func windowLength(window string) (time.Duration, bool) {
	switch window {
	case Window7d:
		return week, true
	case Window30d:
		return month, true
	case Window90d:
		return quarter, true
	case Window1y:
		return year, true
	case WindowAll:
		return 0, false
	default:
		return 0, false
	}
}

// Since is where the window opens at a moment; the zero time for `all`.
func Since(window string, now time.Time) time.Time {
	if length, timed := windowLength(window); timed {
		return now.Add(-length)
	}

	return time.Time{}
}

// ValidDimension names the dimensions a query reads: the platform's facts,
// a label the measure recorded, a launch input.
func ValidDimension(name string) bool {
	switch name {
	case DimTest, DimVersion, DimClass, DimHardware, DimOrigin, DimProvider, DimRegion:
		return true
	}

	for _, prefix := range []string{PrefixLabel, PrefixInput} {
		if key, found := strings.CutPrefix(name, prefix); found && keyPattern.MatchString(key) {
			return true
		}
	}

	return false
}

// listed is a set's keys in order, an empty slice for an empty set.
func listed(set map[string]bool) []string {
	keys := slices.Sorted(maps.Keys(set))
	if keys == nil {
		return []string{}
	}

	return keys
}

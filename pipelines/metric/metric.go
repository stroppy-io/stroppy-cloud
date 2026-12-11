// Package metric is one instant query against Victoria as a run's measures
// use it: the expression, the labels every returned series must carry, the
// series that answer now. The run workflow asks through an activity, and the
// server reads a live step's progress with the same query.
package metric

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/graphene-ci/pipeline/pkg/obs"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
)

// Timeout bounds one instant query.
const Timeout = 15 * time.Second

// ErrVictoria is a query Victoria refused or could not answer.
var ErrVictoria = errors.New("victoria")

// Request is an instant query against Victoria: the expression
// (a measure's series) and the labels every returned series must carry
// (the run's own).
type Request struct {
	URL    string            `json:"url"`
	Query  string            `json:"query"`
	At     time.Time         `json:"at,omitzero"`
	Labels map[string]string `json:"labels,omitempty"`
}

// Sample is one series' current value.
type Sample struct {
	Metric map[string]string `json:"metric,omitempty"`
	Value  float64           `json:"value"`
}

// Result is what Victoria answers now.
type Result struct {
	Samples []Sample `json:"samples"`
}

// victoriaAnswer is Victoria's instant query answer.
// victoriaAnswerMaxBytes bounds an answer of Victoria: an instant vector of
// a run's series is far below it, and a runaway one never fills the memory.
const victoriaAnswerMaxBytes = 4 << 20

type victoriaAnswer struct {
	Status string `json:"status"`
	Data   struct {
		Result []struct {
			Metric map[string]string `json:"metric"`
			Value  []json.RawMessage `json:"value"`
		} `json:"result"`
	} `json:"data"`
	Error string `json:"error,omitempty"`
}

// Query asks Victoria for the expression's instant values and keeps
// the series carrying every label; an error status is an error.
func Query(ctx context.Context, req Request) (Result, error) {
	query, err := check.ScopeMetricQuery(req.Query, req.Labels)
	if err != nil {
		return Result{}, fmt.Errorf("query scope: %w", err)
	}

	params := url.Values{"query": {query}}

	if !req.At.IsZero() {
		params.Set("time", req.At.UTC().Format(time.RFC3339Nano))
	}

	address := strings.TrimRight(req.URL, "/") + "/api/v1/query?" + params.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return Result{}, fmt.Errorf("query request: %w", err)
	}

	client := &http.Client{Timeout: Timeout}

	response, err := client.Do(request)
	if err != nil {
		return Result{}, fmt.Errorf("victoria: %w", err)
	}

	defer response.Body.Close()

	var answer victoriaAnswer
	if err := json.NewDecoder(io.LimitReader(response.Body, victoriaAnswerMaxBytes)).Decode(&answer); err != nil {
		return Result{}, fmt.Errorf("victoria: %s: %w", response.Status, err)
	}

	if response.StatusCode != http.StatusOK || answer.Status != "success" {
		return Result{}, fmt.Errorf("%w: %s: %s", ErrVictoria, response.Status, answer.Error)
	}

	out := Result{Samples: []Sample{}}

	for _, series := range answer.Data.Result {
		if len(series.Value) < 2 || scopeMismatch(series.Metric, req.Labels) {
			continue
		}

		value, err := strconv.ParseFloat(strings.Trim(string(series.Value[1]), `"`), 64)
		if err != nil {
			return Result{}, fmt.Errorf("victoria: value %s: %w", series.Value[1], err)
		}

		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}

		out.Samples = append(out.Samples, Sample{Metric: series.Metric, Value: value})
	}

	obs.Debug(ctx, "metric query", obs.Int("series", len(out.Samples)))

	return out, nil
}

// Aggregation may remove the scoping labels. If a label is present,
// still reject a vector inconsistent with the requested scope.
func scopeMismatch(metric, labels map[string]string) bool {
	for key, want := range labels {
		if got, found := metric[key]; found && got != want {
			return true
		}
	}

	return false
}

// Value is the expression's first value now and whether Victoria has one; a
// refused ask is no value.
func Value(ctx context.Context, req Request) (float64, bool) {
	result, err := Query(ctx, req)
	if err != nil || len(result.Samples) == 0 {
		return 0, false
	}

	return result.Samples[0].Value, true
}

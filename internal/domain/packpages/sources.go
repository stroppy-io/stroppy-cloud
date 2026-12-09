package packpages

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// SourceRequest is an authorized source from a pinned manifest, not a request
// expression supplied by the web client.
type SourceRequest struct {
	Source abi.Source
	Scope  observe.Scope
	Range  Range
	File   spec.FileRef
}

type Sources interface {
	Read(ctx context.Context, request *SourceRequest) ([]Frame, error)
}

type NoSources struct{}

func (NoSources) Read(context.Context, *SourceRequest) ([]Frame, error) {
	return nil, sourceUnavailable()
}

func (r *renderer) measureFrames(ctx context.Context, source abi.Source) ([]Frame, error) {
	measure, ok := r.measures[source.Measure]
	if !ok {
		return nil, nil
	}

	if source.Kind == abi.SrcMeasureSeries && measure.Series != nil && measure.Series.Kind == abi.SrcMetric {
		frames, err := r.external(ctx, *measure.Series)
		if err != nil {
			return nil, err
		}

		return asMeasure(frames, measure), nil
	}

	return measureFrames(r.rows, source)
}

// asMeasure names a measure's live series as the measure, with its unit,
// the way its recorded rows are named: whoever draws the series names the
// measure, not the metric's "value".
func asMeasure(frames []Frame, measure abi.MeasureM) []Frame {
	for i := range frames {
		frames[i].Name = measure.Key

		for j := range frames[i].Fields {
			field := &frames[i].Fields[j]
			if field.Type != "number" {
				continue
			}

			field.Name = measure.Key
			if field.Unit == "" {
				field.Unit = measure.Unit
			}
		}
	}

	return frames
}

func measureFrames(rows []ResultRow, source abi.Source) ([]Frame, error) {
	byLabels := map[string]int{}

	var frames []Frame

	for _, row := range rows {
		labels := frameLabels(row)
		if row.Measure != source.Measure || !hasLabels(labels, source.Labels) {
			continue
		}

		key, err := json.Marshal(labels)
		if err != nil {
			return nil, fmt.Errorf("encode result labels: %w", err)
		}

		index, exists := byLabels[string(key)]
		if !exists {
			index = len(frames)
			byLabels[string(key)] = index

			frame := Frame{Name: row.Measure, Fields: []Field{{
				Name: row.Measure, Type: "number", Unit: row.Unit,
				Labels: labels,
			}}}
			if source.Kind == abi.SrcMeasureSeries {
				frame.Fields = append(frame.Fields, Field{Name: "time", Type: "time"})
			}

			frames = append(frames, frame)
		}

		fields := frames[index].Fields
		if source.Kind == abi.SrcMeasureValue {
			fields[0].Values = []any{row.Value}
		} else {
			fields[0].Values = append(fields[0].Values, row.Value)
			fields[1].Values = append(fields[1].Values, row.RecordedAt.UnixMilli())
		}
	}

	return slices.Clip(frames), nil
}

// frameLabels are a row's labels and, for a step that ran several times,
// its run under the label `run`: each run of a step is its own frame.
func frameLabels(row ResultRow) map[string]string {
	labels := maps.Clone(row.Labels)
	if row.Run == "" {
		return labels
	}

	if labels == nil {
		labels = map[string]string{}
	}

	labels["run"] = row.Run

	return labels
}

func hasLabels(labels, filter map[string]string) bool {
	for key, want := range filter {
		if got, ok := labels[key]; !ok || got != want {
			return false
		}
	}

	return true
}

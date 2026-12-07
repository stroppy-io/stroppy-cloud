package packpages

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/results"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

type resultStore interface {
	Record(ctx context.Context, runID uuid.UUID, platform results.Platform, values []results.Value) error
}

// ResultRecorder is the projector's write side. Metadata comes from the
// same pinned manifest as the result and page read side.
type ResultRecorder struct {
	service *Service
	store   resultStore
}

func (s *Service) Recorder(store resultStore) *ResultRecorder {
	return &ResultRecorder{service: s, store: store}
}

func (r *ResultRecorder) Record(ctx context.Context, row *run.Run, output spec.PackResult) error {
	if len(output.Rows) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	var input spec.PackRun
	if err := json.Unmarshal(row.RunSpec, &input); err != nil {
		return fmt.Errorf("record package results: decode run: %w", err)
	}

	release, test, err := r.service.pinned(ctx, row.TenantID, &input)
	if err != nil {
		return fmt.Errorf("record package results: %w", err)
	}

	snap := snapshot{output: output}
	definitions := measuresOf(test)

	recorded, err := snap.resultRows(definitions)
	if err != nil {
		return fmt.Errorf("record package results: %w", err)
	}

	platform := results.Platform{
		Class: output.Class, Hardware: output.Hardware, Origin: "provisioned", Provider: string(input.Provider.Kind),
		Region: input.Machines.Zone, Pack: release.Address(), Test: test.Key,
	}
	if len(input.Stands) != 0 {
		platform.Origin = "brought"
	}

	values := make([]results.Value, 0, len(recorded))
	scalar := map[string]run.PackMeasureResult{}
	latest := map[string]time.Time{}

	for _, point := range recorded {
		scalarMeasure := len(definitions[point.Measure].By) == 0 && len(point.Labels) == 0
		if scalarMeasure && !point.RecordedAt.Before(latest[point.Measure]) {
			scalar[point.Measure] = run.PackMeasureResult{Value: point.Value, Unit: point.Unit, Better: point.Better}
			latest[point.Measure] = point.RecordedAt
		}

		values = append(values, results.Value{
			Measure: point.Measure, Unit: point.Unit, Better: point.Better, Value: point.Value,
			Labels: point.Labels, RecordedAt: point.RecordedAt,
		})
	}

	if err := r.store.Record(ctx, row.ID, platform, values); err != nil {
		return err
	}

	row.Summary.PackageMeasures = scalar

	return nil
}

package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packlibrary"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/schedule"
)

// scheduleLauncher adapts package launches to schedules.
type scheduleLauncher struct{ packs *packlibrary.Service }

// LaunchPackTarget uses the schedule's firing identity as the admission key.
func (l scheduleLauncher) LaunchPackTarget(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID,
	kind schedule.TargetKind, targetID uuid.UUID, opts run.PackLaunchOptions, key string,
) (schedule.RunRef, error) {
	if kind == schedule.TargetPreset {
		r, err := l.packs.LaunchPreset(ctx, actor, tenantID, targetID, opts, key)
		if err != nil {
			return schedule.RunRef{Kind: "run"}, err
		}

		return schedule.RunRef{Kind: "run", ID: &r.ID, Name: r.Label(), Status: string(r.Status)}, nil
	}

	mr, err := l.packs.LaunchMatrix(ctx, actor, tenantID, targetID, opts, key)
	if err != nil {
		return schedule.RunRef{Kind: "matrix_run"}, err
	}

	return schedule.RunRef{Kind: "matrix_run", ID: &mr.ID, Name: mr.Name, Status: string(run.StatusPending)}, nil
}

func (l scheduleLauncher) TargetName(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, kind schedule.TargetKind, id uuid.UUID) (string, error) {
	switch kind {
	case schedule.TargetPreset:
		p, err := l.packs.Preset(ctx, actor, tenantID, id)

		return p.Name, err
	case schedule.TargetMatrix:
		m, err := l.packs.Matrix(ctx, actor, tenantID, id)

		return m.Name, err
	default:
		return "", errs.Invalid("unknown schedule target")
	}
}

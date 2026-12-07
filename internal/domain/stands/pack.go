package stands

import (
	"context"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// PackLeases stores the atomic lease changes for a package run.
type PackLeases interface {
	LeasePackStands(ctx context.Context, tenantID, runID uuid.UUID, names []string) (bool, error)
	FinishPackStand(ctx context.Context, standID, runID uuid.UUID, dirty bool) error
}

func (s *Service) WithPackLeases(leases PackLeases) { s.packLeases = leases }

// PreviewRun reads a stand without taking its lease or clearing its dirt.
func (s *Service) PreviewRun(
	ctx context.Context, tenantID uuid.UUID, name string,
) (Brought, map[string]spec.Calib, error) {
	stand, err := owned(ctx, s.repo, tenantID, name)
	if err != nil {
		return Brought{}, nil, err
	}

	return s.broughtInput(ctx, stand)
}

// LeaseRun takes all of the run's leases or none in the admission transaction.
func (s *Service) LeaseRun(ctx context.Context, tenantID, runID uuid.UUID, names []string) (bool, error) {
	return s.packLeases.LeasePackStands(ctx, tenantID, runID, names)
}

// FinishRun keeps only this run's outcome and only releases its own lease.
func (s *Service) FinishRun(ctx context.Context, tenantID uuid.UUID, name string, outcome Outcome) error {
	stand, err := owned(ctx, s.repo, tenantID, name)
	if err != nil {
		return err
	}

	if stand.LeasedTo == nil || *stand.LeasedTo != outcome.Run {
		return nil
	}

	for machine, calib := range outcome.Calibs {
		if err := s.calibs.PutCalib(ctx, stand.ID, machine, calib); err != nil {
			return err
		}
	}

	return s.packLeases.FinishPackStand(ctx, stand.ID, outcome.Run, len(outcome.Dirty) > 0)
}

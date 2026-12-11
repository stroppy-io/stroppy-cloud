package run

import (
	"context"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// StandOpKind is what a run does to a stand instead of running a test.
type StandOpKind string

// Stand operations.
const (
	// StandOpEnroll takes machines over ssh into the stand.
	StandOpEnroll StandOpKind = "enroll"
	// StandOpDeploy deploys a test's stand on the stand without running it.
	StandOpDeploy StandOpKind = "deploy"
)

// StandOpKinds lists every stand operation (the contract's enum mirrors it).
func StandOpKinds() []StandOpKind { return []StandOpKind{StandOpEnroll, StandOpDeploy} }

// StandOpSnapshot is the stand operation a run performs: the stand, the
// kind and, for an enrollment, the machines it takes.
type StandOpSnapshot struct {
	Stand    string      `json:"stand"`
	Kind     StandOpKind `json:"kind"`
	Machines []string    `json:"machines,omitempty"`
}

// standOpOf is the snapshot of a stand operation.
func standOpOf(operation *spec.StandOp) *StandOpSnapshot {
	snap := &StandOpSnapshot{Stand: operation.ID, Kind: StandOpEnroll}
	if operation.Deploy {
		snap.Kind = StandOpDeploy
	}

	for _, machine := range operation.Machines {
		snap.Machines = append(snap.Machines, machine.Name)
	}

	return snap
}

// LaunchStandEnroll queues a run that takes machines over ssh into a stand.
// It is an ordinary run of the interpreter with no test: it waits for the
// stand's lease like any run bound to the stand, and its status, events and
// logs are the run's.
func (s *Service) LaunchStandEnroll(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, stand string, machines []spec.SSHMachine, key string,
) (Run, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Run{}, err
	}

	operation := &spec.StandOp{ID: stand, Machines: machines}
	if err := operation.Validate(); err != nil {
		return Run{}, errs.Wrap(errs.CodeInvalid, err.Error(), err).Because("stand_op_invalid")
	}

	hash, err := packRequestHash(packrun.Request{}, PackLaunchOptions{Stand: operation})
	if err != nil {
		return Run{}, err
	}

	if previous, found, err := s.replayPack(ctx, tenantID, key, hash); err != nil || found {
		return previous, err
	}

	slug, namespace, err := s.tenantScope(ctx, actor, tenantID)
	if err != nil {
		return Run{}, err
	}

	runID := uuid.New()
	input := s.pack.prepare.Enrollment(slug)
	input.RunID, input.Stand = runID.String(), operation
	input.Registry.TokenSecret = packrun.RegistrySecret(input.RunID)

	if err := input.Validate(); err != nil {
		return Run{}, err
	}

	row, err := packRow(actor, tenantID, &packrun.Input{ID: runID, Namespace: namespace, Run: input},
		PackValidation{}, PackLaunchOptions{Name: stand, Stand: operation}, hash)
	if err != nil {
		return Run{}, err
	}

	return s.queuePack(ctx, &row, key)
}

// LaunchStandDeploy queues a run that deploys a test's stand on a stand
// without running the test: the test's ordinary launch with the stand
// operation in its input.
func (s *Service) LaunchStandDeploy(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, stand string, req packrun.Request, key string,
) (Run, error) {
	op := &spec.StandOp{ID: stand, Deploy: true}

	return s.LaunchPackWith(ctx, actor, tenantID, req, PackLaunchOptions{Name: stand, Stand: op}, key)
}

// standLeaseNames are the stands a run holds while it runs: those its roles
// are bound to and the one its stand operation acts on.
func standLeaseNames(input *spec.PackRun) []string {
	names := boundStandNames(input.Binding)
	if input.Stand == nil {
		return names
	}

	for _, name := range names {
		if name == input.Stand.ID {
			return names
		}
	}

	return append(names, input.Stand.ID)
}

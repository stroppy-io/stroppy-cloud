package stands

import (
	"context"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Launcher starts a run of a stand operation in a tenant's namespace.
type Launcher interface {
	Launch(ctx context.Context, namespace string, tenantID uuid.UUID, run *spec.PackRun, labels map[string]string) error
}

// Runs is how the run of a stand operation is born: an enrollment from the
// server's settings (no test, no closure), a deployment from the prepared
// run of its test — closure, provider, registry token — as the run door
// prepares it.
type Runs interface {
	Enrollment(tenant string) spec.PackRun
	Prepare(
		ctx context.Context, actor auth.Actor, tenantID uuid.UUID, test string, inputs map[string]any,
	) (spec.PackRun, error)
}

// Operations are the stand's runs: machines over ssh, a test's stand
// deployed without the test. The run is the run door's to track.
type Operations struct {
	repo     Repository
	access   Access
	launcher Launcher
	runs     Runs
}

// NewOperations wires the operations.
func NewOperations(repo Repository, access Access, launcher Launcher, runs Runs) *Operations {
	return &Operations{repo: repo, access: access, launcher: launcher, runs: runs}
}

// Enroll takes machines over ssh: a run installs the agent on each and
// hands them to the stand. The run's id is the answer.
func (o *Operations) Enroll(
	ctx context.Context, actor auth.Actor, tenantID, standID uuid.UUID, machines []SSHMachine,
) (uuid.UUID, error) {
	if err := requireWriter(ctx, o.access, actor, tenantID); err != nil {
		return uuid.Nil, err
	}

	stand, err := owned(ctx, o.repo, tenantID, standID)
	if err != nil {
		return uuid.Nil, err
	}

	for _, machine := range machines {
		if machine.DataDir == "" {
			continue
		}

		if err := spec.ValidMountPoint(machine.DataDir); err != nil {
			return uuid.Nil, errs.Wrap(errs.CodeInvalid, err.Error(), err).
				Because("stand_data_dir_invalid", "machine", machine.Name, "dir", machine.DataDir)
		}
	}

	run, err := o.operation(ctx, actor, tenantID, &spec.StandOp{ID: stand.Name, Machines: machines}, nil)
	if err != nil {
		return uuid.Nil, err
	}

	runID, err := uuid.Parse(run.RunID)
	if err != nil {
		return uuid.Nil, errs.Wrap(errs.CodeInternal, "the id of the launched run", err)
	}

	return runID, nil
}

// Deploy deploys a test's stand on the stand without running the test.
func (o *Operations) Deploy(
	ctx context.Context, actor auth.Actor, tenantID, standID uuid.UUID, test string, inputs map[string]any,
) (uuid.UUID, error) {
	if err := requireWriter(ctx, o.access, actor, tenantID); err != nil {
		return uuid.Nil, err
	}

	stand, err := owned(ctx, o.repo, tenantID, standID)
	if err != nil {
		return uuid.Nil, err
	}

	prepared, err := o.runs.Prepare(ctx, actor, tenantID, test, inputs)
	if err != nil {
		return uuid.Nil, err
	}

	run, err := o.operation(ctx, actor, tenantID, &spec.StandOp{ID: stand.Name, Deploy: true}, &prepared)
	if err != nil {
		return uuid.Nil, err
	}

	runID, err := uuid.Parse(run.RunID)
	if err != nil {
		return uuid.Nil, errs.Wrap(errs.CodeInternal, "the id of the launched run", err)
	}

	return runID, nil
}

// operation builds and launches the run of a stand operation in the
// tenant's namespace. An enrollment starts from the settings alone; a
// deployment from the prepared run of its test.
func (o *Operations) operation(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, request *spec.StandOp, prepared *spec.PackRun,
) (spec.PackRun, error) {
	if err := request.Validate(); err != nil {
		return spec.PackRun{}, errs.Wrap(errs.CodeInvalid, err.Error(), err).Because("stand_op_invalid")
	}

	slug, _, err := o.access.RoleIn(ctx, actor, tenantID)
	if err != nil {
		return spec.PackRun{}, err
	}

	namespace, err := o.access.NamespaceOf(ctx, tenantID)
	if err != nil {
		return spec.PackRun{}, err
	}

	run := o.runs.Enrollment(slug)
	if request.Deploy {
		run = *prepared
	}

	run.RunID, run.Stand = uuid.NewString(), request
	if run.Registry.TokenSecret == "" {
		run.Registry.TokenSecret = packrun.RegistrySecret(run.RunID)
	}

	if err := run.Validate(); err != nil {
		return spec.PackRun{}, err
	}

	labels := map[string]string{"stroppy-stand": request.ID}
	if err := o.launcher.Launch(ctx, namespace, tenantID, &run, labels); err != nil {
		return spec.PackRun{}, err
	}

	return run, nil
}

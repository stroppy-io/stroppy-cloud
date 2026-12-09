package stands

import (
	"context"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Runs queues the run of a stand operation as an ordinary run of the
// tenant: it waits for the stand's lease, shows its status, events and logs
// like any run, and ends the lease when it ends. The answer is the run's id.
type Runs interface {
	LaunchStandEnroll(
		ctx context.Context, actor auth.Actor, tenantID uuid.UUID, stand string, machines []SSHMachine, key string,
	) (uuid.UUID, error)
	LaunchStandDeploy(
		ctx context.Context, actor auth.Actor, tenantID uuid.UUID, stand string, deploy Deploy, key string,
	) (uuid.UUID, error)
}

// Deploy is what a deployment launches: a test's stand with its inputs on
// a provider profile (nil: the tenant's only ready one).
type Deploy struct {
	Test      string
	Inputs    map[string]any
	ProfileID *uuid.UUID
}

// Operations are the stand's runs: machines over ssh, a test's stand
// deployed without the test.
type Operations struct {
	repo   Repository
	access Access
	runs   Runs
}

// NewOperations wires the operations.
func NewOperations(repo Repository, access Access, runs Runs) *Operations {
	return &Operations{repo: repo, access: access, runs: runs}
}

// Enroll takes machines over ssh: a run installs the agent on each and
// hands them to the stand. The run's id is the answer.
func (o *Operations) Enroll(
	ctx context.Context, actor auth.Actor, tenantID, standID uuid.UUID, machines []SSHMachine, key string,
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

	return o.runs.LaunchStandEnroll(ctx, actor, tenantID, stand.Name, machines, key)
}

// Deploy deploys a test's stand on the stand without running the test.
func (o *Operations) Deploy(
	ctx context.Context, actor auth.Actor, tenantID, standID uuid.UUID, deploy Deploy, key string,
) (uuid.UUID, error) {
	if err := requireWriter(ctx, o.access, actor, tenantID); err != nil {
		return uuid.Nil, err
	}

	stand, err := owned(ctx, o.repo, tenantID, standID)
	if err != nil {
		return uuid.Nil, err
	}

	return o.runs.LaunchStandDeploy(ctx, actor, tenantID, stand.Name, deploy, key)
}

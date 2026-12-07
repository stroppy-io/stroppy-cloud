package workflows

import (
	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/packrun"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// PackRunPipelineID is the pipeline id of stroppy-pack-run, the 0.8
// interpreter (the server's end-to-end tests simulate it beside the old run).
const PackRunPipelineID = packrun.PipelineID

// PackRun is the body of stroppy-pack-run.
func PackRun(ctx pipeline.Context, in *spec.PackRun) (spec.PackResult, error) {
	return packrun.Run(ctx, in)
}

// Wire names of the pack run's run-queue activities (the agent-side ones
// are the old run's: files, pull, health, net probe, net snapshot).
const (
	ActivityClosureFetch = activities.NameClosureFetch
	ActivityHostCommand  = activities.NameHostCommand
	ActivityFileRead     = activities.NameFileRead
	ActivityFileWrite    = activities.NameFileWrite
	ActivityMetricQuery  = activities.NameMetricQuery
)

// Milestones of a pack run beyond the phases' and the machines'.
const (
	StepStarted       = packrun.StepStarted
	StepFinished      = packrun.StepFinished
	RunProgress       = packrun.RunProgress
	MeasureRecorded   = packrun.MeasureRecorded
	FileSaved         = packrun.FileSaved
	RunPaused         = packrun.RunPaused
	RunContinued      = packrun.RunContinued
	RunFailed         = packrun.RunFailed
	RunAlert          = packrun.RunAlert
	RunRefused        = packrun.RunRefused
	PlatformCalibrate = packrun.PlatformCalibrate
	PlatformDeploy    = packrun.PlatformDeploy
	PlatformNetcheck  = packrun.PlatformNetcheck
	PlatformCollect   = packrun.PlatformCollect
	PlatformTeardown  = packrun.PlatformTeardown
)

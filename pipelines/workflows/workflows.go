// Package workflows is the public door to the stroppy-run body: its id, entry points, the wire names of the
// activities they dispatch and the milestones they emit. The implementation
// stays in internal/; this is what a simulation needs to run the REAL
// workflow on pipelinetest — the server's end-to-end tests drive it in
// virtual time and answer the agent activities themselves. (The probe
// pipelines are one activity each over cloud SDKs; nothing outside needs
// their bodies.)
package workflows

import (
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/events"
)

// Wire names of the activities. Worker-side ones run on the run queue,
// agent-side ones on the agent's run queue.
const (
	ActivityEmit                 = events.ActivityName
	ActivityEnsureProviderConfig = activities.NameEnsureProviderConfig
	ActivityResolveYandexImages  = activities.NameResolveYandexImages
	ActivityHostPrep             = activities.NameHostPrep
	ActivityWriteFiles           = activities.NameWriteFiles
	ActivityPullImage            = activities.NamePullImage
	ActivityWaitHealthy          = activities.NameWaitHealthy
	ActivityNetProbe             = activities.NameNetProbe
	ActivityNetSnapshot          = activities.NameNetSnapshot
)

// Activity payloads.
type (
	EnsureProviderConfigRequest = activities.EnsureProviderConfigRequest
	EnsureProviderConfigResult  = activities.EnsureProviderConfigResult
	ResolveYandexImagesRequest  = activities.ResolveYandexImagesRequest
	ResolveYandexImagesResult   = activities.ResolveYandexImagesResult
	HostPrepRequest             = activities.HostPrepRequest
	HostPrepResult              = activities.HostPrepResult
	WriteFilesRequest           = activities.WriteFilesRequest
	WriteFilesResult            = activities.WriteFilesResult
	PullImageRequest            = activities.PullImageRequest
	PullImageResult             = activities.PullImageResult
	WaitHealthyRequest          = activities.WaitHealthyRequest
	WaitHealthyResult           = activities.WaitHealthyResult
	NetProbeRequest             = activities.NetProbeRequest
	NetProbeResult              = activities.NetProbeResult
	NetTarget                   = activities.NetTarget
	NetPairResult               = activities.NetPairResult
	NetSnapshotRequest          = activities.NetSnapshotRequest
	NetSnapshotResult           = activities.NetSnapshotResult
)

// Milestones (the `name` of an entity-note).
const (
	PhaseStarted     = events.PhaseStarted
	PhaseFinished    = events.PhaseFinished
	PhaseFailed      = events.PhaseFailed
	MachineReady     = events.MachineReady
	ContainerReady   = events.ContainerReady
	SegmentStarted   = events.SegmentStarted
	SegmentFinished  = events.SegmentFinished
	SegmentFailed    = events.SegmentFailed
	BaselineStarted  = events.BaselineStarted
	BaselineFinished = events.BaselineFinished
	StandKept        = events.StandKept
	ResultPublished  = events.ResultPublished
	NetworkChecked   = events.NetworkChecked
)

// NetOutcomes is every outcome of a connectivity-check path (the
// network.checked payload's pairs[].outcome).
var NetOutcomes = activities.NetOutcomes

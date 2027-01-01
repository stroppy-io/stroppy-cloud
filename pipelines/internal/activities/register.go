package activities

import "github.com/graphene-ci/pipeline/pkg/pipeline"

// Register makes every body discoverable in the registration pass. The
// pipeline's recording walk calls it once; outside the pass it is a no-op.
func Register(ctx pipeline.Context) {
	ctx.RecordActivity(NameEnsureProviderConfig, EnsureProviderConfig)
	ctx.RecordActivity(NameResolveYandexImages, ResolveYandexImages)
	ctx.RecordActivity(NameHostPrep, HostPrep)
	ctx.RecordActivity(NamePullImage, PullImage)
	ctx.RecordActivity(NameWaitHealthy, WaitHealthy)
	ctx.RecordActivity(NameContainerStates, ContainerStates)
	ctx.RecordActivity(NameNetProbe, NetProbe)
	ctx.RecordActivity(NameNetSnapshot, NetSnapshot)
	ctx.RecordActivity(NameWriteFiles, WriteFiles)
	ctx.RecordActivity(NameWorkspaceSSHIdentity, WorkspaceSSHIdentity)
	ctx.RecordActivity(NameTLSAuthority, TLSEnsureAuthority)
	ctx.RecordActivity(NameTLSKey, TLSEnsureKey)
	ctx.RecordActivity(NameTLSSign, TLSSign)
	ctx.RecordActivity(NameStageManagedYDB, StageManagedYDB)
	ctx.RecordActivity(NameRemoveManagedYDB, RemoveManagedYDBConfig)
	ctx.RecordActivity(NameClosureFetch, NewClosureFetcher(nil).FetchClosure)
	ctx.RecordActivity(NameHostCommand, HostCommand)
	ctx.RecordActivity(NameFileRead, HostFS{}.ReadFile)
	ctx.RecordActivity(NameFileDigest, HostFS{}.Digest)
	ctx.RecordActivity(NameFileWrite, HostFS{}.WriteFiles)
	ctx.RecordActivity(NameMetricQuery, MetricQuery)
	ctx.RecordActivity(NameMetricAwait, MetricAwait)
	ctx.RecordActivity(NameHostStat, HostStat)
	ctx.RecordActivity(NameNoiseSample, NoiseSample)
	ctx.RecordActivity(NameMachineFacts, MachineFacts)
	ctx.RecordActivity(NameCollector, Collector)
}

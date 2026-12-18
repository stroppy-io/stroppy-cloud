package spec

// Identities a run's telemetry is found by. Graphene stamps every log line
// and every scraped series with the run, namespace, agent and entity it
// came from (graphene pkg/obs: graphene.namespace, graphene.run,
// graphene.agent, graphene.entity); Stroppy's own exporter writes the run
// labels with underscores. A reader that knows the RunSpec turns a machine
// or a container into these values with the functions below — the same
// ones the pipeline names its agents and containers with.

// Telemetry attribute keys.
const (
	AttrNamespace = "graphene.namespace"
	AttrRun       = "graphene.run"
	AttrAgent     = "graphene.agent"
	AttrEntity    = "graphene.entity"
	// AttrJob is the Docker name of a one-shot job (ctx.container) on the
	// lines it writes; their entity is the run itself, not a docker record.
	AttrJob = "job"
	// Native Stroppy series carry the run labels in Prometheus spelling.
	LabelNativeNamespace = "graphene_namespace"
	LabelNativeRun       = "graphene_run"
	LabelNativeSegment   = "stroppy_segment"
)

// AgentName is the agent of a machine. Unique per run inside the
// namespace: two concurrent runs may both have a "db-1".
func AgentName(runID, machine string) string {
	id := runID
	if len(id) > 8 {
		id = id[:8]
	}
	return id + "-" + machine
}

// The platform's own exporter of a machine's host: CPU, memory, disks,
// filesystems and network, on every machine of every run, whatever the
// package declares. The key marks it among the services a stand keeps; it
// is not a package key (those take no hyphen). The image is
// quay.io/prometheus/node-exporter:v1.12.1 copied into our own registry and
// pinned by digest: YC machines hung pulling from Quay's CDN, and the
// public mirror group cannot tell Quay's namespace from Docker Hub's.
const (
	NodeExporterImage = "registry.stroppy.io/stroppy-io/node-exporter:v1.12.1" +
		"@sha256:da83fae85603c4e47e6c68369a7d746e2dda683dc35ea2e234b4f171e0d92798"
	NodeExporterKey  = "node-exporter"
	NodeExporterPort = 9100
)

// ContainerName is the Docker record of a container. Container records
// share a Graphene namespace across all runs; the full run UUID separates
// identical logical names, including concurrent suite cells.
func ContainerName(runID, container string) string {
	return runID + "-" + container
}

// ArtifactName is the record of a file a run saves (ctx.save): `file` is the
// declared key and, when the step ran several times, the name of that run
// after it. Artifact records share a Graphene namespace across all runs, as
// container records do, and the door knows a record by its name alone: a
// name without the run made every run of a pipeline declare one record, the
// next one attaching to the one before it and losing its own report.
func ArtifactName(runID, file string) string {
	return runID + "-file-" + file
}

// SnapshotArtifactName is the artifact of a machine's network snapshot:
// the moment (probe, failure, final) and the machine, under the run's id
// like every record of the run. A package file key takes no hyphen, so the
// two never meet.
func SnapshotArtifactName(runID, label, machine string) string {
	return runID + "-netdiag-" + label + "-" + machine
}

// ContainerEntity is the telemetry entity of a container.
func ContainerEntity(runID, container string) string {
	return "docker/" + ContainerName(runID, container)
}

// The identity the run gives its containers (OTEL_RESOURCE_ATTRIBUTES):
// labels of the series a container sends itself.
const (
	LabelRunID  = "stroppy_run_id"
	LabelTenant = "stroppy_tenant"
)

// The labels the executor puts on every series of a run, whatever its
// source — a container's own telemetry or an exporter it scraped — and a
// container cannot set: a query of the run, and the console reading its
// progress, selects by them. Victoria keeps the dotted names as they are.
const (
	ScopeRun       = "graphene.run"
	ScopeNamespace = "graphene.namespace"
)

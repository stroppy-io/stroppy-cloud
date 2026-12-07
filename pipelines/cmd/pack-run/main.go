// stroppy-pack-run is the Graphene pipeline that executes one published
// test's run(ctx, i, st) on a stand the platform provisions, deploys and
// tears down around it (design §11). The server starts it; a person can too:
//
//	stroppy-pack-run run --params @packrun.json --watch
//
// The binary manages its own pipeline record (push/run/plan) and serves as
// the run worker or as the machine executor depending on GRAPHENE_ROLE.
package main

import (
	"github.com/graphene-ci/pipeline/pkg/pipeline"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/packrun"
)

func main() {
	// Runs are independent: the server bounds concurrency through tenant
	// limits, not through the pipeline's own queue.
	pipeline.Main(packrun.PipelineID, packrun.Run, pipeline.WithConcurrency(pipeline.Parallel))
}

//go:build integration

package packrun

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/graphene-ci/pipeline/pkg/id"
	"github.com/graphene-ci/pipeline/pkg/obs"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"github.com/graphene-ci/pipeline/pkg/wire"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	temporalotel "go.temporal.io/sdk/contrib/opentelemetry"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

const (
	sourceRunID = "pack-source-qa"
	sourceAgent = "fixture-agent"
	sourceFile  = "demo/sample@0.1.0/bench/main.star"
)

func TestStarlarkCommandSourceOnTemporal(t *testing.T) {
	t.Parallel()

	cli := os.Getenv("TEMPORAL_CLI")
	if cli == "" {
		t.Skip("set TEMPORAL_CLI to an installed Temporal CLI")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { require.NoError(t, provider.Shutdown(context.Background())) })
	tracing, err := temporalotel.NewTracingInterceptor(temporalotel.TracerOptions{Tracer: provider.Tracer("packrun-test")})
	require.NoError(t, err)
	server, err := testsuite.StartDevServer(ctx, testsuite.DevServerOptions{ExistingPath: cli, LogLevel: "error"})
	require.NoError(t, err)
	defer func() { require.NoError(t, server.Stop()) }()
	cl := server.Client()
	opts := worker.Options{Interceptors: []interceptor.WorkerInterceptor{tracing, &obs.Interceptor{}}}
	runWorker := worker.New(cl, wire.RunQueue(sourceRunID), opts)
	agentWorker := worker.New(cl, wire.AgentRunQueue(sourceAgent, sourceRunID), opts)
	doorWorker := worker.New(cl, wire.ServerQueue, opts)
	runWorker.RegisterWorkflow(starlarkSourceWorkflow)
	agentWorker.RegisterActivityWithOptions(recordSourceCommand, activity.RegisterOptions{Name: activities.NameHostCommand})
	doorWorker.RegisterActivityWithOptions(func(context.Context, wire.EnsureContainerRequest) error { return nil }, activity.RegisterOptions{Name: wire.EnsureContainerActivity})
	doorWorker.RegisterActivityWithOptions(func(context.Context, id.AgentId, []wire.NeedSpec) (pipeline.AgentState, error) {
		return pipeline.AgentState{AgentConnected: true}, nil
	}, activity.RegisterOptions{Name: wire.AttachAgentActivity})
	for _, w := range []worker.Worker{runWorker, agentWorker, doorWorker} {
		require.NoError(t, w.Start())
		defer w.Stop()
	}
	result, err := cl.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: "run/" + sourceRunID, TaskQueue: wire.RunQueue(sourceRunID)}, starlarkSourceWorkflow)
	require.NoError(t, err)
	require.NoError(t, result.Get(ctx, nil))
	assertStarlarkSourceSpans(t, recorder.Ended())
}

func assertStarlarkSourceSpans(t *testing.T, spans []sdktrace.ReadOnlySpan) {
	t.Helper()

	var commands, ensures int
	for _, span := range spans {
		attrs := make(map[attribute.Key]attribute.Value)
		for _, entry := range span.Attributes() {
			attrs[entry.Key] = entry.Value
		}
		switch span.Name() {
		case "RunActivity:" + activities.NameHostCommand:
			commands++
			require.Equal(t, attribute.StringValue(sourceFile), attrs["code.file.path"])
			require.Equal(t, attribute.Int64Value(1), attrs["code.line.number"])
			require.Equal(t, attribute.Int64Value(12), attrs["code.column.number"])
		case "RunActivity:" + wire.EnsureContainerActivity:
			ensures++
			require.NotContains(t, attrs, attribute.Key("code.file.path"))
		}
	}
	require.Equal(t, 2, commands)
	require.Equal(t, 1, ensures)
}

func starlarkSourceWorkflow(ctx workflow.Context) error {
	pctx := pipeline.Context{Context: ctx}
	r := &run{brought: map[string]pipeline.AttachedAgent{sourceAgent: pipeline.AttachAgent(pctx, sourceAgent)}}
	module, err := builtins.Module(abi.Default(), r.impls(), abi.ModCtx)
	if err != nil {
		return err
	}
	thread := &starlark.Thread{Name: "fixture"}
	thread.SetLocal(frameKey, &threadFrame{run: r, ctx: pctx})
	machine := decl.MachineValue(&decl.Machine{Name: sourceAgent}, &abi.Role{Key: "fixture"}, nil)
	_, err = starlark.ExecFileOptions(&syntax.FileOptions{}, thread, sourceFile, `ctx.command(machine, ["fixture"])`, starlark.StringDict{"ctx": module["ctx"], "machine": machine})
	return err
}

func recordSourceCommand(ctx context.Context, _ activities.HostCommandRequest) (activities.HostCommandResult, error) {
	if activity.GetInfo(ctx).Attempt == 1 {
		return activities.HostCommandResult{}, temporal.NewApplicationError("fixture retries once", "fixture_transient")
	}
	return activities.HostCommandResult{}, nil
}

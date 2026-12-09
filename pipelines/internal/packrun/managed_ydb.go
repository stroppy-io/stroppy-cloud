package packrun

import (
	"fmt"
	"strings"
	"time"

	dockermount "github.com/docker/docker/api/types/mount"
	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/activity"
	"github.com/graphene-ci/pipeline/pkg/pipeline"
	"go.starlark.net/starlark"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/provider/yandex"
)

const ydbRuntimeConfig = "/run/stroppy/managed-ydb.json"

func (r *run) managedEndpoint(key string) string {
	for _, res := range r.bound.Stand.Resources {
		if res.Key != key || (res.Type != yandex.TYDBServerless && res.Type != yandex.TYDBDedicated) {
			continue
		}

		object, ok := builtins.AsObject(res.Value, res.Type)
		if !ok {
			continue
		}

		value, _ := object.Attr("endpoint")
		endpoint, _ := starlark.AsString(value)

		return endpoint
	}

	return ""
}

func (r *run) runContainerJob(
	ctx pipeline.Context, agent pipeline.Agent, job dockerlib.JobSpec, managed string, source activity.SourcePosition,
) (dockerlib.JobReport, error) {
	if managed == "" {
		return executeDockerJob(ctx, agent, job, atSource(source, agentOptions()...)...)
	}

	endpoint := r.managedEndpoint(managed)
	if endpoint == "" || len(job.Config.Cmd) == 0 || job.Config.Cmd[0] != "run" {
		return dockerlib.JobReport{}, fmt.Errorf(
			"managed YDB %q requires a bound database and a Stroppy run: %w", managed, ErrActivity,
		)
	}

	for _, arg := range job.Config.Cmd[1:] {
		if arg == "-f" || arg == "--file" || strings.HasPrefix(arg, "--file=") || strings.HasPrefix(arg, "-f=") {
			return dockerlib.JobReport{}, fmt.Errorf("managed YDB cannot override its runtime config: %w", ErrActivity)
		}
	}

	now := workflow.Now(ctx.Context)

	limit := min(containerTimeout, time.Duration(r.in.Limits.RunTimeoutMS)*time.Millisecond)
	if deadline := r.deadline(); !deadline.IsZero() {
		limit = min(limit, deadline.Sub(now))
	}

	if limit <= 0 {
		return dockerlib.JobReport{}, ErrCancelled
	}

	defer r.removeYDBConfig(ctx, agent, job.Name)

	credentialPath, err := activity.Activity(ctx, agent,
		activity.Fn(activities.NameStageManagedYDB, activities.StageManagedYDB, activities.ManagedYDBAuthRequest{
			Job: job.Name, Endpoint: endpoint, Secret: r.in.Provider.CredentialsSecret, ValidThrough: now.Add(limit),
		}), activity.WithTimeout(filesTimeout))
	if err != nil {
		return dockerlib.JobReport{}, fmt.Errorf("stage managed YDB authorization: %w", err)
	}

	job.Config.Cmd = append(job.Config.Cmd, "--file", ydbRuntimeConfig)
	job.Host.Mounts = append(job.Host.Mounts, dockermount.Mount{
		Type: dockermount.TypeBind, Source: credentialPath, Target: ydbRuntimeConfig, ReadOnly: true,
	})

	return executeDockerJob(ctx, agent, job, atSource(source,
		activity.WithTimeout(limit), activity.WithHeartbeat(time.Minute),
	)...)
}

func (r *run) removeYDBConfig(ctx pipeline.Context, agent pipeline.Agent, job string) {
	cleanup, cancel := workflow.NewDisconnectedContext(ctx.Context)
	defer cancel()

	_, err := activity.Activity(pipeline.Context{Context: cleanup}, agent,
		activity.Fn(activities.NameRemoveManagedYDB, activities.RemoveManagedYDBConfig, job),
		activity.WithTimeout(filesTimeout))
	if err != nil {
		r.ctx.Logger().Warn("remove managed YDB runtime authorization", wordError, err.Error())
	}
}

func executeDockerJob(
	ctx pipeline.Context, agent pipeline.Agent, job dockerlib.JobSpec, opts ...activity.Option,
) (dockerlib.JobReport, error) {
	report, err := activity.Activity(ctx, agent, dockerlib.Job(job), opts...)
	if err != nil {
		return report, fmt.Errorf("execute job: %w", err)
	}

	return report, nil
}

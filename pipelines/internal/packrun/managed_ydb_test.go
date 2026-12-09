package packrun

import (
	"strings"
	"testing"

	dockerlib "github.com/graphene-ci/library/docker"
	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestSimulatedManagedYDBUsesProfileAuthorization(t *testing.T) {
	t.Parallel()

	const stand = `
def stand(i, env):
    runner = role("db", size = "s", generator = True)
    return [runner, ydb_dedicated("database", node_count = 4)]
`
	src := `load("@provider/yandex", "ydb_dedicated")` + "\n" + mountModule(stand)
	src = strings.Replace(src, "def run(ctx, i, st):\n", `def run(ctx, i, st):
    endpoint = st.database.endpoint
    r = ctx.container(st.db.first(), "v6.6", args = ["run", "simple", "-d", "ydb", "-D", "url=" + endpoint], managed_ydb = "database", step = s_run)
    if not r.ok:
        fail("managed YDB job failed")
`, 1)
	closure := mountClosure("0.1.0", src)
	digest, err := closure.Digest()
	require.NoError(t, err)
	in := simInput(digest, "0.1.0")
	in.Calibration = spec.Calibration{}
	in.Network.Subnets = append(in.Network.Subnets, spec.Subnet{Zone: "ru-central1-e", CIDR: "10.130.0.16/28"})
	s := newSim(t, closure, packruntest.Options{})

	var request activities.ManagedYDBAuthRequest
	var removed string
	var captured dockerlib.JobSpec
	pipelinetest.Handle1(s.w, activities.NameStageManagedYDB,
		func(_ workflow.Context, req activities.ManagedYDBAuthRequest) (string, error) {
			request = req

			return "/private-test-workspace/ydb/config.json", nil
		})
	pipelinetest.Handle1(s.w, activities.NameRemoveManagedYDB, func(_ workflow.Context, job string) (bool, error) {
		removed = job

		return true, nil
	})
	pipelinetest.Handle1(s.w, "docker.job", func(_ workflow.Context, job dockerlib.JobSpec) (dockerlib.JobReport, error) {
		if len(job.Config.Cmd) > 0 && job.Config.Cmd[0] == "run" {
			captured = job
		}

		return dockerlib.JobReport{}, nil
	})

	_, err = s.execute(t, in, nil)
	require.NoError(t, err)
	require.NotEmpty(t, request.Job)
	require.Equal(t, in.Provider.CredentialsSecret, request.Secret)
	require.True(t, strings.HasPrefix(request.Endpoint, "grpcs://"))
	require.Equal(t, request.Job, removed)
	require.Contains(t, captured.Config.Cmd, ydbRuntimeConfig)
	require.Len(t, captured.Host.Mounts, 1)
	require.True(t, captured.Host.Mounts[0].ReadOnly)
	require.Equal(t, ydbRuntimeConfig, captured.Host.Mounts[0].Target)
}

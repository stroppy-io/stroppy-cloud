package packrun

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/stretchr/testify/require"
	compute "github.com/yandex-cloud/crossplane-provider-yc/apis/cluster/compute/v1alpha1"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

func TestSimulatedPackRunDisks(t *testing.T) {
	t.Parallel()

	const stand = `
def stand(i, env):
    db = role("db", count = 1, disks = [
        disk("data", need = 93.5, cls = "ssd", mount = "/data"),
        disk("raw", need = 1, cls = "ssd"),
    ])
    svc = service("svc", on = db.first(), image = "ghcr.io/stroppy-io/svc:1")
    return [db, svc, link(db, svc)]
`

	for _, tc := range []struct {
		name    string
		brought bool
		fail    bool
		invalid bool
	}{
		{name: "created VM"},
		{name: "preparation fails before deployment", fail: true},
		{name: "brought VM", brought: true},
		{name: "invalid mapping before allocation", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			module := strings.Replace(mountModule(stand), happyBody, `    if st.db.first().disk("data").gb != 93.5:
        ctx.fail(broken, check = "logical disk size changed")
`+happyBody, 1)
			closure := mountClosure("0.1.0", module)
			digest, err := closure.Digest()
			require.NoError(t, err)
			in := simInput(digest, "0.1.0")
			in.Machines.DiskClasses = map[string]string{"ssd": "network-ssd-io-m3"}
			if tc.invalid {
				in.Machines.DiskClasses["ssd"] = "typo"
			}

			var order []string
			s := newSim(t, closure, packruntest.Options{Calib: func(_ string) (activities.Calib, bool) {
				order = append(order, "calibrate")

				return activities.Calib{}, false
			}})
			if tc.brought {
				s.seedStand(labMachines())
				in.Stands = map[string]spec.BroughtStand{labStand: {ID: labStand, Machines: labMachines()}}
				in.Binding = spec.Binding{Stands: map[string]spec.StandBinding{"db": {Stand: labStand, Machines: []string{"pg-1"}}}}
			}

			var (
				disks     = map[string]compute.DiskParameters{}
				decodeErr error
				staged    []activities.HostPrepRequest
				agents    []string
				allocated bool
				options   workflow.ActivityOptions
			)
			s.w.OnDeclare(func(resource pipelinetest.Resource) {
				kind, name, _ := strings.Cut(string(resource.Ref), "/")
				allocated = allocated || strings.HasPrefix(kind, "k8s.")
				switch {
				case strings.HasSuffix(kind, ".Disk"):
					var disk struct {
						Manifest compute.Disk `json:"manifest"`
					}
					decodeErr = errors.Join(decodeErr, json.Unmarshal(resource.Spec, &disk))
					_, key, _ := strings.Cut(name, "-db-1-")
					disks[key] = disk.Manifest.Spec.ForProvider
				case strings.HasSuffix(name, "-svc") && strings.HasPrefix(kind, "docker"):
					order = append(order, "service")
				}
			})
			pipelinetest.Handle1(s.w, activities.NameHostPrep, func(ctx workflow.Context, req activities.HostPrepRequest) (activities.HostPrepResult, error) {
				options = workflow.GetActivityOptions(ctx)
				staged = append(staged, req)
				agents = append(agents, string(pipelinetest.Agent(ctx)))
				order = append(order, "prepare")
				if tc.fail {
					return activities.HostPrepResult{}, temporal.NewNonRetryableApplicationError("refused", "permanent", nil)
				}

				return activities.HostPrepResult{}, nil
			})

			_, err = s.execute(t, in, nil)
			require.NoError(t, decodeErr)
			if tc.invalid {
				require.ErrorContains(t, err, "typo")
				require.False(t, allocated)
				require.Empty(t, order)

				return
			}
			if tc.brought {
				require.NoError(t, err)
				require.Empty(t, disks)
				require.Empty(t, staged)

				return
			}

			require.Len(t, disks, 2)
			require.NotNil(t, disks["data"].Type)
			require.Equal(t, "network-ssd-io-m3", *disks["data"].Type)
			require.NotNil(t, disks["data"].Size)
			require.InDelta(t, 186, *disks["data"].Size, 0)
			require.NotNil(t, disks["raw"].Size)
			require.InDelta(t, 93, *disks["raw"].Size, 0)
			require.Len(t, staged, 1)
			// A lost call is noticed in a minute, a stuck one in five; both are
			// made again, and the script names each command it is at.
			require.Contains(t, staged[0].Content, "\nset -eux\n")
			require.Equal(t, 5*time.Minute, options.StartToCloseTimeout)
			require.Equal(t, time.Minute, options.HeartbeatTimeout)
			require.EqualValues(t, diskPrepAttempts, options.RetryPolicy.MaximumAttempts)
			require.Equal(t, []string{spec.AgentName(in.RunID, "db-1")}, agents)
			require.Contains(t, staged[0].Content, "device='/dev/disk/by-id/virtio-data'")
			require.Contains(t, staged[0].Content, "target='/data'")
			if tc.fail {
				require.Error(t, err)
				require.Equal(t, []string{"prepare"}, order)
			} else {
				require.NoError(t, err)
				require.Equal(t, []string{"prepare", "calibrate", "service"}, order)
			}
		})
	}
}

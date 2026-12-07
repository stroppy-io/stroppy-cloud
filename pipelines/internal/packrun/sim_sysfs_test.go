package packrun

import (
	"os"
	"testing"

	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/workflow"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/packruntest"
)

func TestSimulatedPackRunSysfsRestore(t *testing.T) {
	t.Parallel()

	const (
		enabled = "/sys/kernel/mm/transparent_hugepage/enabled"
		defrag  = "/sys/kernel/mm/transparent_hugepage/defrag"
		scalar  = "/sys/kernel/mm/transparent_hugepage/khugepaged/defrag"
		stand   = `
def stand(i, env):
    db = role("db", count = 1, size = "m")
    settings = [
        host.sysfs("/sys/kernel/mm/transparent_hugepage/enabled", "never", on = db),
        host.sysfs("/sys/kernel/mm/transparent_hugepage/khugepaged/defrag", "0", on = db),
        host.sysfs("/sys/kernel/mm/transparent_hugepage/defrag", "never", on = db),
    ]
    return [db] + settings
`
	)

	type write struct{ path, value string }

	for _, tc := range []struct {
		name    string
		defrag  activities.FileReadResult
		readErr error
		fails   bool
	}{
		{name: "clean teardown", defrag: activities.FileReadResult{Content: "always defer defer+madvise [madvise] never\n"}},
		{name: "unreadable", readErr: os.ErrPermission, fails: true},
		{name: "ambiguous", defrag: activities.FileReadResult{Content: "always [defer] [madvise] never\n"}, fails: true},
		{name: "no selection", defrag: activities.FileReadResult{Content: "always defer madvise never\n"}, fails: true},
		{name: "truncated", defrag: activities.FileReadResult{Content: "[madvise]", Truncated: true}, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			closure := mountClosure("0.1.0", mountModule(stand))
			digest, err := closure.Digest()
			require.NoError(t, err)
			s := newSim(t, closure, packruntest.Options{})

			pipelinetest.Handle1(s.w, activities.NameFileRead, func(_ workflow.Context, req activities.FileReadRequest) (activities.FileReadResult, error) {
				switch req.Path {
				case enabled:
					return activities.FileReadResult{Content: "always [madvise] never\n"}, nil
				case scalar:
					return activities.FileReadResult{Content: "1\n"}, nil
				case defrag:
					return tc.defrag, tc.readErr
				default:
					return activities.FileReadResult{}, os.ErrNotExist
				}
			})

			var writes []write
			pipelinetest.Handle1(s.w, activities.NameFileWrite, func(_ workflow.Context, req activities.HostWriteRequest) (activities.HostWriteResult, error) {
				for path, value := range req.Files {
					writes = append(writes, write{path, value})
				}

				return activities.HostWriteResult{}, nil
			})

			_, err = s.execute(t, simInput(digest, "0.1.0"), nil)
			want := []write{{enabled, "never"}, {scalar, "0"}}
			if tc.fails {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				want = append(want, write{defrag, "never"}, write{defrag, "madvise"})
			}
			want = append(want, write{scalar, "1\n"}, write{enabled, "madvise"})
			require.Equal(t, want, writes)
		})
	}
}

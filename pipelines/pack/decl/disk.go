package decl

import (
	"strconv"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// DiskRefusals are the role's disks the launch sized below what the
// workload takes: the platform's own refusals, each on the input that sized
// it (<role>_disk_gb), found once per role wherever a stand is bound.
func DiskRefusals(thread *starlark.Thread, role *abi.Role, inputs starlark.Value) []spec.Refusal {
	var out []spec.Refusal

	for _, disk := range role.Disks {
		if builtins.IsNone(disk.Need) {
			continue
		}

		need, err := DiskGB(thread, disk.Need, inputs)
		if err != nil || need <= 0 {
			continue // the size itself is reported where it is resolved
		}

		size, err := DiskGB(thread, disk.GB, inputs)
		if err != nil || size >= need {
			continue
		}

		out = append(out, spec.Refusal{
			Key: spec.RefusalDiskBelowNeed, Platform: spec.RefusalDiskBelowNeed, Field: role.Key + "_disk_gb",
			Params: map[string]string{"need_gb": gbText(need), "have_gb": gbText(size)},
		})
	}

	return out
}

// gbText is a disk size as the launch reads it: 30, not 30.0.
func gbText(gb float64) string {
	return strconv.FormatFloat(gb, 'f', -1, 64)
}

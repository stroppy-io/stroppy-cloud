package decl

import (
	"errors"
	"fmt"
	"strconv"

	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/builtins"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// ErrDiskNotSized is a disk with no need the launch gave no size.
var ErrDiskNotSized = errors.New("a disk with no size and no need")

// unsizedError names the disk ErrDiskNotSized is about.
type unsizedError struct{ disk string }

func (e *unsizedError) Error() string { return fmt.Sprintf("disk %q: %v", e.disk, ErrDiskNotSized) }

func (e *unsizedError) Unwrap() error { return ErrDiskNotSized }

// UnsizedDisk is the disk an ErrDiskNotSized names.
func UnsizedDisk(err error) string {
	var unsized *unsizedError
	if errors.As(err, &unsized) {
		return unsized.disk
	}

	return ""
}

// DiskSizes are a created role's disks: the size the launch gives, else
// what the workload needs. A given size below the need is the platform's
// refusal on the binding's disk (machines.<role>.disks.<disk>); a disk with
// neither is ErrDiskNotSized.
func DiskSizes(
	thread *starlark.Thread, role *abi.Role, inputs starlark.Value, given map[string]float64,
) (map[string]float64, []spec.Refusal, error) {
	sizes := make(map[string]float64, len(role.Disks))

	var refusals []spec.Refusal

	for _, disk := range role.Disks {
		need := 0.0

		if !builtins.IsNone(disk.Need) {
			var err error
			if need, err = DiskGB(thread, disk.Need, inputs); err != nil {
				return nil, nil, fmt.Errorf("role %q: disk %q: %w", role.Key, disk.Key, err)
			}
		}

		size, sized := given[disk.Key]

		switch {
		case !sized && need <= 0:
			return nil, nil, fmt.Errorf("role %q: %w", role.Key, &unsizedError{disk: disk.Key})
		case !sized:
			size = need
		case size < need:
			refusals = append(refusals, spec.Refusal{
				Key: spec.RefusalDiskBelowNeed, Platform: spec.RefusalDiskBelowNeed,
				Field: "machines." + role.Key + ".disks." + disk.Key,
				Params: map[string]string{
					kindRole: role.Key, "disk": disk.Key, "need_gb": gbText(need), "have_gb": gbText(size),
				},
			})
		}

		sizes[disk.Key] = size
	}

	return sizes, refusals, nil
}

// DiskNeeds are what the workload needs of a role's disks, by key; a disk
// with no need is left out.
func DiskNeeds(thread *starlark.Thread, role *abi.Role, inputs starlark.Value) (map[string]float64, error) {
	needs := make(map[string]float64, len(role.Disks))

	for _, disk := range role.Disks {
		if builtins.IsNone(disk.Need) {
			continue
		}

		need, err := DiskGB(thread, disk.Need, inputs)
		if err != nil {
			return nil, fmt.Errorf("role %q: disk %q: %w", role.Key, disk.Key, err)
		}

		needs[disk.Key] = need
	}

	return needs, nil
}

// gbText is a disk size as the launch reads it: 30, not 30.0.
func gbText(gb float64) string {
	return strconv.FormatFloat(gb, 'f', -1, 64)
}

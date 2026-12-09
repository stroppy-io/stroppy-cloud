package api

import (
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/library"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

func sizesTo(in map[string]library.RoleSize) oas.RoleSizes {
	out := oas.RoleSizes{}
	for role, rs := range in {
		item := oas.RoleSizesItem{Size: oas.Size(rs.Size)}
		if len(rs.Machine) > 0 {
			item.Machine = oas.NewOptSchemaValue(schemaValueOf(rs.Machine))
		}
		if rs.DiskType != "" || rs.DiskGB > 0 {
			d := oas.RoleSizesItemDisk{}
			if rs.DiskType != "" {
				d.Type = oas.NewOptString(rs.DiskType)
			}
			if rs.DiskGB > 0 {
				d.GB = oas.NewOptInt(rs.DiskGB)
			}
			item.Disk = oas.NewOptRoleSizesItemDisk(d)
		}
		out[role] = item
	}
	return out
}

func keepFrom(s oas.OptString) (*time.Duration, error) {
	v, ok := s.Get()
	if !ok {
		return nil, nil //nolint:nilnil // absent = keep
	}
	if v == "" {
		d := time.Duration(0)
		return &d, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return nil, errs.Invalid("keep is not a duration").Because("keep_is_not_a_duration")
	}
	return &d, nil
}

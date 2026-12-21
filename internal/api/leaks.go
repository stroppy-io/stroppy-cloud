package api

import (
	"context"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/leaks"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// ListLeaks — the tenant's cloud machines no run holds any more.
func (h *Handler) ListLeaks(ctx context.Context, params oas.ListLeaksParams) (*oas.ListLeaksOK, error) {
	_, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	found, err := h.deps.Leaks.Tenant(ctx, t.ID)
	if err != nil {
		return nil, err
	}

	out := &oas.ListLeaksOK{Data: make([]oas.LeakedRun, 0, len(found))}
	for i := range found {
		out.Data = append(out.Data, leakedRunOf(&found[i]))
	}

	return out, nil
}

func leakedRunOf(leak *leaks.Leak) oas.LeakedRun {
	row := oas.LeakedRun{
		Run: leak.Run, Reason: oas.LeakReason(leak.Reason), ProfileID: leak.ProfileID,
		Machines: make([]oas.LeakedRunMachinesItem, 0, len(leak.Machines)),
	}
	if leak.RunID != uuid.Nil {
		row.RunID = oas.NewOptUUID(leak.RunID)
	}

	for _, machine := range leak.Machines {
		item := oas.LeakedRunMachinesItem{Name: machine.Name, CreatedAt: machine.CreatedAt}
		if machine.Zone != "" {
			item.Zone = oas.NewOptString(machine.Zone)
		}

		row.Machines = append(row.Machines, item)
	}

	return row
}

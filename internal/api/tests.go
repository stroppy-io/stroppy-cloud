package api

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// ListTests — the tests a tenant can run, each with how it used it.
func (h *Handler) ListTests(ctx context.Context, params oas.ListTestsParams) (*oas.ListTestsOK, error) {
	caller, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	list, err := h.deps.Packages.List(ctx, &tenant.ID)
	if err != nil {
		return nil, err
	}

	list = slices.DeleteFunc(list, func(p packages.Package) bool { return p.Kind != abi.KindTest })

	entries, err := h.testEntriesOf(ctx, caller, tenant.ID, list)
	if err != nil {
		return nil, err
	}

	return &oas.ListTestsOK{Data: entries}, nil
}

// GetTest — one test. A package under that name is no test.
func (h *Handler) GetTest(ctx context.Context, params oas.GetTestParams) (*oas.TestEntry, error) {
	caller, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	pkg, err := h.deps.Packages.Get(ctx, &tenant.ID, params.Owner, params.Name)
	if err != nil {
		return nil, err
	}

	if pkg.Kind != abi.KindTest {
		return nil, errs.NotFound("test")
	}

	entries, err := h.testEntriesOf(ctx, caller, tenant.ID, []packages.Package{pkg})
	if err != nil {
		return nil, err
	}

	return &entries[0], nil
}

func (h *Handler) testEntriesOf(
	ctx context.Context, caller auth.Actor, tenantID uuid.UUID, tests []packages.Package,
) ([]oas.TestEntry, error) {
	usage, err := h.deps.Runs.TestUsage(ctx, caller, tenantID)
	if err != nil {
		return nil, err
	}

	out := make([]oas.TestEntry, 0, len(tests))
	for _, test := range tests {
		out = append(out, oas.TestEntry{
			Test: packPackageOf(test), Usage: testUsageOf(usage[test.Owner+"/"+test.Name]),
		})
	}

	return out, nil
}

func testUsageOf(used run.TestUsage) oas.TestUsage {
	out := oas.TestUsage{Runs: used.Runs}
	if used.Runs > 0 {
		out.LastRun = oas.NewOptTestUsageLastRun(oas.TestUsageLastRun{
			ID: used.LastID, Status: oas.RunStatus(used.Status), CreatedAt: used.At,
		})
	}

	return out
}

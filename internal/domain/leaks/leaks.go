// Package leaks finds the cloud machines the platform made that no run holds
// any more. A run's machines go when it ends, unless its stand is kept; a
// Graphene that loses a run's workers buries its records without taking the
// cloud objects down, and the machines stay, billed, with nothing to show
// them. The quota pipeline lists the account's platform machines
// (spec.CloudMachine); this package names those whose run is gone.
package leaks

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Reason is why a machine counts as leaked.
type Reason string

// The reasons, a vocabulary of the contract (LeakReason).
const (
	// ReasonRunFinished: the run ended and its stand is not kept.
	ReasonRunFinished Reason = "run_finished"
	// ReasonRunDeleted: the run was deleted.
	ReasonRunDeleted Reason = "run_deleted"
	// ReasonRunUnknown: no run of the tenant has the id the name carries.
	ReasonRunUnknown Reason = "run_unknown"
)

// Reasons lists the vocabulary in contract order.
func Reasons() []Reason { return []Reason{ReasonRunFinished, ReasonRunDeleted, ReasonRunUnknown} }

// Account is one provider profile's machines, as the quota pipeline last
// listed them.
type Account struct {
	ProfileID uuid.UUID
	TenantID  uuid.UUID
	// Tenant is the tenant's slug: the machines' names carry it.
	Tenant   string
	Machines []spec.CloudMachine
}

// Owner is what the server knows of the run a machine's name points at.
type Owner struct {
	ID         uuid.UUID
	Terminal   bool
	FinishedAt *time.Time
	KeepUntil  *time.Time
	Deleted    bool
}

// Store reads the accounts and the runs their machines name.
type Store interface {
	Accounts(ctx context.Context) ([]Account, error)
	// Owners are the tenant's runs (deleted ones included) by the first
	// eight characters of their id.
	Owners(ctx context.Context, tenantID uuid.UUID, shorts []string) (map[string]Owner, error)
}

// Leak is one run's machines that outlived it.
type Leak struct {
	TenantID  uuid.UUID
	ProfileID uuid.UUID
	// Run is the run's id as the machines' names carry it (eight
	// characters); RunID is the whole id when the run is known.
	Run      string
	RunID    uuid.UUID
	Reason   Reason
	Machines []spec.CloudMachine
}

// Finder finds the leaks.
type Finder struct {
	store Store
	now   func() time.Time
	// grace is how long a finished run's machines may take to go, and a
	// fresh machine to get its run row.
	grace time.Duration
}

// New builds a finder.
func New(store Store, now func() time.Time, grace time.Duration) *Finder {
	return &Finder{store: store, now: now, grace: grace}
}

// Find lists every account's leaks, a leak per run, in the accounts' order.
func (f *Finder) Find(ctx context.Context) ([]Leak, error) {
	accounts, err := f.store.Accounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("leaks: accounts: %w", err)
	}

	var out []Leak

	for i := range accounts {
		found, err := f.account(ctx, &accounts[i])
		if err != nil {
			return nil, err
		}

		out = append(out, found...)
	}

	return out, nil
}

// Tenant lists the leaks of one tenant.
func (f *Finder) Tenant(ctx context.Context, tenantID uuid.UUID) ([]Leak, error) {
	all, err := f.Find(ctx)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(all, func(l Leak) bool { return l.TenantID != tenantID }), nil
}

func (f *Finder) account(ctx context.Context, account *Account) ([]Leak, error) {
	byRun := map[string][]spec.CloudMachine{}

	for _, machine := range account.Machines {
		if run, ok := spec.RunOfCloudName(account.Tenant, machine.Name); ok {
			byRun[run] = append(byRun[run], machine)
		}
	}

	if len(byRun) == 0 {
		return nil, nil
	}

	shorts := slices.Sorted(func(yield func(string) bool) {
		for run := range byRun {
			if !yield(run) {
				return
			}
		}
	})

	owners, err := f.store.Owners(ctx, account.TenantID, shorts)
	if err != nil {
		return nil, fmt.Errorf("leaks: runs of %s: %w", account.Tenant, err)
	}

	var out []Leak

	for _, run := range shorts {
		machines := byRun[run]
		owner, known := owners[run]

		reason, leaked := f.reason(owner, known, machines)
		if !leaked {
			continue
		}

		out = append(out, Leak{
			TenantID: account.TenantID, ProfileID: account.ProfileID,
			Run: run, RunID: owner.ID, Reason: reason, Machines: machines,
		})
	}

	return out, nil
}

// reason says whether a run's machines outlived it, and why.
func (f *Finder) reason(owner Owner, known bool, machines []spec.CloudMachine) (Reason, bool) {
	settled := f.now().Add(-f.grace)

	switch {
	case !known:
		// A machine younger than the grace may belong to a run whose row
		// the reader has not seen yet.
		return ReasonRunUnknown, slices.ContainsFunc(machines, func(m spec.CloudMachine) bool {
			return m.CreatedAt.Before(settled)
		})
	case owner.Deleted:
		return ReasonRunDeleted, true
	case !owner.Terminal, owner.FinishedAt == nil || owner.FinishedAt.After(settled):
		return "", false
	case owner.KeepUntil != nil && owner.KeepUntil.After(f.now()):
		return "", false
	default:
		return ReasonRunFinished, true
	}
}

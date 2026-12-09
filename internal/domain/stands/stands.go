// Package stands is the stand entity (design §9): a tenant's named set of
// machines in Graphene, with the lease, the dirt and the origin the server
// keeps. Graphene owns what the stand holds — the machines' agent records
// and the service containers; this package owns who may run on it and what
// the last run did to it.
package stands

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Origin is how a stand came to be.
type Origin string

// The origins: a run's keep, machines added over ssh, a test's stand
// deployed without a run.
const (
	OriginKeep   Origin = "keep"
	OriginSSH    Origin = "ssh"
	OriginDeploy Origin = "deploy"
)

// State is who holds the stand.
type State string

// The states: free for any run; busy — leased to a run; dirty — a run ran
// arbitrary commands on its machines.
const (
	StateFree  State = "free"
	StateBusy  State = "busy"
	StateDirty State = "dirty"
)

// Origins are every origin a stand has: the list the contract's enum equals
// (internal/api/vocab_test.go).
func Origins() []Origin {
	return []Origin{OriginKeep, OriginSSH, OriginDeploy}
}

// States are every state a stand has.
func States() []State {
	return []State{StateFree, StateBusy, StateDirty}
}

// The errors of a stand: each with the rule it names.
var (
	// ErrNotFound is a stand that is not there.
	ErrNotFound = errors.New("stand not found")
	// ErrName is a stand name outside the rule.
	ErrName = errors.New("stand name must be 1..64 of [a-z0-9-]")
	// ErrNameTaken is a name the tenant already has.
	ErrNameTaken = errors.New("a stand of this name exists")
	// ErrLeased is a stand another run holds.
	ErrLeased = errors.New("the stand is leased to another run")
	ErrRename = errors.New("a stand cannot be renamed: Graphene's stand id is its name")
	// ErrGraphene is Graphene's refusal of a stand operation.
	ErrGraphene = errors.New("graphene refused the stand operation")
)

// nameRule is Graphene's stand id rule as a tenant spells it.
var nameRule = regexp.MustCompile(`^[a-z0-9]$|^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$`)

// Stand is one named stand.
type Stand struct {
	ID       uuid.UUID
	TenantID uuid.UUID
	Name     string
	Origin   Origin
	State    State
	Labels   map[string]string
	// FromRun is the run whose keep made the stand (origin keep).
	FromRun *uuid.UUID
	// LeasedTo is the run holding the lease (state busy).
	LeasedTo *uuid.UUID
	// DirtyBy is the run that made it dirty (state dirty).
	DirtyBy *uuid.UUID
	// KeepUntil is when Graphene tears the stand down by itself.
	KeepUntil *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Leased tells a run other than this one holds the stand.
func (s Stand) Leased(run uuid.UUID) bool {
	return s.LeasedTo != nil && *s.LeasedTo != run
}

// KeptService is a service container the stand keeps on a machine.
type KeptService struct {
	Name  string
	Key   string
	Image string
	Ports []int
	// Mounts are the mount sources the service declared, disk[/path].
	Mounts []string
}

// Machine is a machine of a stand as Graphene knows it, with what the
// server adds: its calibration.
type Machine struct {
	Name   string
	Labels map[string]string
	// Agent is installed and connected.
	Agent    bool
	IP       string
	Facts    *spec.MachineFacts
	Calib    *spec.Calib
	Services []KeptService
	// DataDir is the directory the owner gave the platform at enrollment
	// (empty: none).
	DataDir string
}

// Write is what a create or a patch sets; a patch leaves the name alone
// when it is empty.
type Write struct {
	Name   string
	Labels map[string]string
}

// SSHMachine is a machine the stand takes over ssh.
type SSHMachine = spec.SSHMachine

// Outcome is what a run left on a stand: the arbitrary commands on its
// brought machines and the machines' measurements.
type Outcome struct {
	Run    uuid.UUID
	Dirty  []spec.Dirty
	Calibs map[string]spec.Calib
}

// Brought is a stand as a run's input carries it.
type Brought = spec.BroughtStand

// Repository stores the stand rows.
type Repository interface {
	Insert(ctx context.Context, stand Stand) error
	// ByID answers ErrNotFound for a stand that is not there.
	ByID(ctx context.Context, id uuid.UUID) (Stand, error)
	// ByName answers ErrNotFound for a name the tenant lacks.
	ByName(ctx context.Context, tenantID uuid.UUID, name string) (Stand, error)
	OfTenant(ctx context.Context, tenantID uuid.UUID) ([]Stand, error)
	Update(ctx context.Context, stand Stand) error
	// Lease takes the lease for a run; false when another run holds it.
	Lease(ctx context.Context, id, run uuid.UUID) (bool, error)
	Dirty(ctx context.Context, id, run uuid.UUID) error
	// Release ends the lease; with forget the dirt is forgotten too.
	Release(ctx context.Context, id uuid.UUID, forget bool) error
	// Delete removes the row; false when a run holds the stand.
	Delete(ctx context.Context, id uuid.UUID) (bool, error)
}

// CalibrationStore keeps the measurements of a stand's machines: what a
// run measured, so the next one does not measure again.
type CalibrationStore interface {
	PutCalib(ctx context.Context, id uuid.UUID, machine string, calib spec.Calib) error
	Calibs(ctx context.Context, id uuid.UUID) (map[string]spec.Calib, error)
}

// Cloud is Graphene's stand door as the server uses it: the stand's record
// and what it holds.
type Cloud interface {
	CreateStand(ctx context.Context, namespace, name string) error
	DeleteStand(ctx context.Context, namespace, name string) error
	// Machines reads the stand's agents with their labels, addresses and
	// the service containers under them.
	Machines(ctx context.Context, namespace, name string) ([]Machine, error)
}

// Access resolves a caller's role in a tenant and the tenant's Graphene
// namespace (the tenant service).
type Access interface {
	RoleIn(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (slug, role string, err error)
	NamespaceOf(ctx context.Context, tenantID uuid.UUID) (string, error)
}

// Recorder notes a mutation in the audit log (the audit service).
type Recorder interface {
	Record(ctx context.Context, entry audit.Entry) error
}

// Service is the stand use cases.
type Service struct {
	packLeases PackLeases
	repo       Repository
	calibs     CalibrationStore
	cloud      Cloud
	access     Access
	recorder   Recorder
	now        func() time.Time
}

// NewService wires the use cases.
func NewService(
	repo Repository, calibs CalibrationStore, cloud Cloud, access Access, recorder Recorder,
) *Service {
	return &Service{
		repo: repo, calibs: calibs, cloud: cloud, access: access, recorder: recorder, now: time.Now,
	}
}

// record notes a mutation in the audit log.
func (s *Service) record(ctx context.Context, tenantID uuid.UUID, action string, stand Stand, details map[string]any) {
	_ = s.recorder.Record(ctx, audit.Entry{
		TenantID: &tenantID, Action: action,
		Target: audit.Target{Kind: "stand", ID: stand.ID.String(), Name: stand.Name}, Details: details,
	})
}

// leased is the refusal of a run that asks for a stand another run holds.
func leased(stand Stand) error {
	refused := errs.Wrap(errs.CodeConflict, "the stand is leased to another run: "+stand.Name, ErrLeased)

	return refused.Because("stand_leased")
}

// grapheneRefusal is Graphene's refusal of a stand operation, its cause kept.
func grapheneRefusal(err error) error {
	cause := fmt.Errorf("%w: %w", ErrGraphene, err)
	refused := errs.Wrap(errs.CodeUnavailable, "graphene refused the stand operation", cause)

	return refused.Because("stand_graphene_refused")
}

// ValidName tells a stand name follows the rule.
func ValidName(name string) bool { return nameRule.MatchString(name) }

// readOf types a failed read of a stand: the domain's not-found becomes the
// door's typed refusal; everything else passes as it is.
func readOf(err error) error {
	if errors.Is(err, ErrNotFound) {
		return errs.Wrap(errs.CodeNotFound, "stand not found", ErrNotFound).Because("stand_not_found")
	}

	return err
}

// requireWriter is the tenant's write permission as every stand mutation
// needs it: a member or above. A viewer — a person's, a run's scoped
// token — reads and changes nothing.
func requireWriter(ctx context.Context, access Access, actor auth.Actor, tenantID uuid.UUID) error {
	_, role, err := access.RoleIn(ctx, actor, tenantID)
	if err != nil {
		return err
	}

	if !tenant.Role(role).AtLeast(tenant.RoleMember) {
		return errs.Forbidden("viewers cannot change stands").Because("viewers_cannot_change_stands")
	}

	return nil
}

// Create makes an empty named stand: Graphene's record and the row.
func (s *Service) Create(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, w Write) (Stand, error) {
	if err := requireWriter(ctx, s.access, actor, tenantID); err != nil {
		return Stand{}, err
	}

	stand, err := s.fresh(ctx, tenantID, w, OriginSSH)
	if err != nil {
		return Stand{}, err
	}

	namespace, err := s.access.NamespaceOf(ctx, stand.TenantID)
	if err != nil {
		return Stand{}, err
	}

	if err := s.cloud.CreateStand(ctx, namespace, stand.Name); err != nil {
		return Stand{}, grapheneRefusal(err)
	}

	if err := s.repo.Insert(ctx, stand); err != nil {
		return Stand{}, err
	}

	s.record(ctx, tenantID, "stand.create", stand, map[string]any{"origin": stand.Origin})

	return stand, nil
}

// fresh validates a write and refuses a taken name.
func (s *Service) fresh(ctx context.Context, tenantID uuid.UUID, write Write, origin Origin) (Stand, error) {
	name := strings.TrimSpace(write.Name)
	if !ValidName(name) {
		reason := fmt.Sprintf("stand name must be 1..64 of [a-z0-9-]: %q", name)

		return Stand{}, errs.Wrap(errs.CodeInvalid, reason, ErrName).Because("stand_name_invalid")
	}

	if _, err := s.repo.ByName(ctx, tenantID, name); err == nil {
		reason := fmt.Sprintf("a stand of this name exists: %q", name)

		return Stand{}, errs.Wrap(errs.CodeConflict, reason, ErrNameTaken).Because("stand_name_taken")
	} else if !errors.Is(err, ErrNotFound) {
		return Stand{}, err
	}

	now := s.now()

	return Stand{
		ID: uuid.New(), TenantID: tenantID, Name: name, Origin: origin, State: StateFree,
		Labels: copyLabels(write.Labels), CreatedAt: now, UpdatedAt: now,
	}, nil
}

// ForKeep is the stand a kept run's records go to: an existing one by
// name, or a new one the run's keep makes. Called by the run's preparation
// before anything runs; the row's from_run names the run.
func (s *Service) ForKeep(
	ctx context.Context, tenantID, run uuid.UUID, name string, keep time.Duration,
) (Stand, error) {
	if stand, err := s.repo.ByName(ctx, tenantID, name); err == nil {
		if stand.Leased(run) {
			return Stand{}, leased(stand)
		}

		return stand, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Stand{}, err
	}

	stand, err := s.fresh(ctx, tenantID, Write{Name: name}, OriginKeep)
	if err != nil {
		return Stand{}, err
	}

	stand.FromRun, stand.LeasedTo = &run, &run
	stand.State = StateBusy
	until := s.now().Add(keep)
	stand.KeepUntil = &until

	namespace, err := s.access.NamespaceOf(ctx, stand.TenantID)
	if err != nil {
		return Stand{}, err
	}

	if err := s.cloud.CreateStand(ctx, namespace, stand.Name); err != nil {
		return Stand{}, grapheneRefusal(err)
	}

	if err := s.repo.Insert(ctx, stand); err != nil {
		return Stand{}, err
	}

	return stand, nil
}

// ForRun leases a stand to a run and gives it as the run's input carries
// it: the machines with their services, and the measurements the stand
// keeps by machine name.
func (s *Service) ForRun(
	ctx context.Context, tenantID, run uuid.UUID, name string,
) (Brought, map[string]spec.Calib, error) {
	stand, err := owned(ctx, s.repo, tenantID, name)
	if err != nil {
		return Brought{}, nil, err
	}

	if ok, err := s.repo.Lease(ctx, stand.ID, run); err != nil {
		return Brought{}, nil, err
	} else if !ok {
		return Brought{}, nil, leased(stand)
	}

	return s.broughtInput(ctx, stand)
}

func (s *Service) broughtInput(ctx context.Context, stand Stand) (Brought, map[string]spec.Calib, error) {
	machines, err := s.loaded(ctx, stand)
	if err != nil {
		return Brought{}, nil, err
	}

	calibs := make(map[string]spec.Calib, len(machines))
	for _, machine := range machines {
		if machine.Calib != nil {
			calibs[machine.Name] = *machine.Calib
		}
	}

	return Brought{ID: stand.Name, Machines: brought(machines)}, calibs, nil
}

// loaded is the stand's machines as Graphene holds them, with the
// measurements the server keeps.
func (s *Service) loaded(ctx context.Context, stand Stand) ([]Machine, error) {
	namespace, err := s.access.NamespaceOf(ctx, stand.TenantID)
	if err != nil {
		return nil, err
	}

	machines, err := s.cloud.Machines(ctx, namespace, stand.Name)
	if err != nil {
		return nil, grapheneRefusal(err)
	}

	calibs, err := s.calibs.Calibs(ctx, stand.ID)
	if err != nil {
		return nil, err
	}

	for name, calib := range calibs {
		for i := range machines {
			if machines[i].Name == name {
				machines[i].Calib = &calib
			}
		}
	}

	return machines, nil
}

// brought is the machines as the wire carries them.
func brought(machines []Machine) []spec.BroughtMachine {
	out := make([]spec.BroughtMachine, 0, len(machines))
	for _, machine := range machines {
		services := make([]spec.BroughtService, 0, len(machine.Services))
		for _, service := range machine.Services {
			services = append(services, spec.BroughtService{
				Name: service.Name, Key: service.Key, Image: service.Image, Ports: service.Ports, Mounts: service.Mounts,
			})
		}

		out = append(out, spec.BroughtMachine{
			Name: machine.Name, Labels: machine.Labels, IP: machine.IP, Facts: machine.Facts, Services: services,
			DataDir: machine.DataDir,
		})
	}

	return out
}

// Finished is a run's end on a stand: the lease ends, arbitrary commands
// make it dirty, its machines' measurements are kept for the next run.
func (s *Service) Finished(ctx context.Context, tenantID uuid.UUID, name string, outcome Outcome) error {
	stand, err := owned(ctx, s.repo, tenantID, name)
	if err != nil {
		return err
	}

	if stand.LeasedTo != nil && *stand.LeasedTo != outcome.Run {
		return leased(stand)
	}

	if len(outcome.Dirty) > 0 {
		if err := s.repo.Dirty(ctx, stand.ID, outcome.Run); err != nil {
			return err
		}
	}

	if err := s.repo.Release(ctx, stand.ID, false); err != nil {
		return err
	}

	for machine, calib := range outcome.Calibs {
		if err := s.calibs.PutCalib(ctx, stand.ID, machine, calib); err != nil {
			return err
		}
	}

	return nil
}

// Get is one stand with its machines.
func (s *Service) Get(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (Stand, []Machine, error) {
	if _, _, err := s.access.RoleIn(ctx, actor, tenantID); err != nil {
		return Stand{}, nil, err
	}

	stand, err := owned(ctx, s.repo, tenantID, id)
	if err != nil {
		return Stand{}, nil, err
	}

	machines, err := s.loaded(ctx, stand)
	if err != nil {
		return Stand{}, nil, err
	}

	return stand, machines, nil
}

// List is the tenant's stands.
func (s *Service) List(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) ([]Stand, error) {
	if _, _, err := s.access.RoleIn(ctx, actor, tenantID); err != nil {
		return nil, err
	}

	return s.repo.OfTenant(ctx, tenantID)
}

// Patch renames or relabels; a taken name is refused.
func (s *Service) Patch(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID, write Write) (Stand, error) {
	if err := requireWriter(ctx, s.access, actor, tenantID); err != nil {
		return Stand{}, err
	}

	stand, err := owned(ctx, s.repo, tenantID, id)
	if err != nil {
		return Stand{}, err
	}

	if name := strings.TrimSpace(write.Name); name != "" && name != stand.Name {
		if !ValidName(name) {
			reason := fmt.Sprintf("stand name must be 1..64 of [a-z0-9-]: %q", name)

			return Stand{}, errs.Wrap(errs.CodeInvalid, reason, ErrName).Because("stand_name_invalid")
		}

		if _, err := s.repo.ByName(ctx, tenantID, name); err == nil {
			reason := fmt.Sprintf("a stand of this name exists: %q", name)

			return Stand{}, errs.Wrap(errs.CodeConflict, reason, ErrNameTaken).Because("stand_name_taken")
		} else if !errors.Is(err, ErrNotFound) {
			return Stand{}, err
		}

		refusal := errs.Wrap(errs.CodeInvalid, "a stand cannot be renamed: Graphene's stand id is its name", ErrRename)

		return Stand{}, refusal.Because("stand_rename_refused")
	}

	if write.Labels != nil {
		stand.Labels = copyLabels(write.Labels)
	}

	stand.UpdatedAt = s.now()

	if err := s.repo.Update(ctx, stand); err != nil {
		return Stand{}, err
	}

	s.record(ctx, tenantID, "stand.update", stand, nil)

	return stand, nil
}

// Release ends the lease; with forget the dirt is forgotten too.
func (s *Service) Release(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID, forget bool) (Stand, error) {
	if err := requireWriter(ctx, s.access, actor, tenantID); err != nil {
		return Stand{}, err
	}

	stand, err := owned(ctx, s.repo, tenantID, id)
	if err != nil {
		return Stand{}, err
	}

	if err := s.repo.Release(ctx, stand.ID, forget); err != nil {
		return Stand{}, err
	}

	s.record(ctx, tenantID, "stand.release", stand, map[string]any{"forget": forget})

	return s.repo.ByID(ctx, stand.ID)
}

// Delete tears the stand down with everything it holds; a leased stand is
// refused.
func (s *Service) Delete(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) error {
	if err := requireWriter(ctx, s.access, actor, tenantID); err != nil {
		return err
	}

	stand, err := owned(ctx, s.repo, tenantID, id)
	if err != nil {
		return err
	}

	if stand.State == StateBusy {
		return fmt.Errorf("%w: %s", ErrLeased, stand.Name)
	}

	namespace, err := s.access.NamespaceOf(ctx, stand.TenantID)
	if err != nil {
		return err
	}

	if err := s.cloud.DeleteStand(ctx, namespace, stand.Name); err != nil {
		return fmt.Errorf("%w: %w", ErrGraphene, err)
	}

	if _, err := s.repo.Delete(ctx, stand.ID); err != nil {
		return err
	}

	s.record(ctx, tenantID, "stand.delete", stand, nil)

	return nil
}

// owned is the tenant's stand by name or id.
func owned(ctx context.Context, repo Repository, tenantID uuid.UUID, ref any) (Stand, error) {
	var (
		stand Stand
		err   error
	)

	switch r := ref.(type) {
	case uuid.UUID:
		stand, err = repo.ByID(ctx, r)
	case string:
		stand, err = repo.ByName(ctx, tenantID, r)
	}

	if err != nil {
		return Stand{}, readOf(err)
	}

	if stand.TenantID != tenantID {
		return Stand{}, errs.Wrap(errs.CodeNotFound, "stand not found", ErrNotFound).Because("stand_not_found")
	}

	return stand, nil
}

func copyLabels(labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels))
	for key, value := range labels {
		out[key] = value
	}

	return out
}

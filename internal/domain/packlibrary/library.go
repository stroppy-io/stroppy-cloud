// Package packlibrary stores presets and expands matrices into durable package run requests.
package packlibrary

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/matrices"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/presets"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Entry is a tenant-scoped named definition. Runs never depend on its mutable copy.
type Entry[T any] struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	Name        string
	Description string
	Definition  T
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type (
	Preset = Entry[packrun.Request]
	Matrix = Entry[matrices.Definition]
)

// Query describes one bounded cursor page.
type Query struct {
	MatrixID   uuid.UUID
	BeforeTime time.Time
	BeforeID   uuid.UUID
	Search     string
	Limit      int
}

// Cell is one frozen request and its persisted submission outcome.
type Cell struct {
	Index         int32           `json:"index"`
	PresetID      uuid.UUID       `json:"preset_id"`
	Name          string          `json:"name"`
	Request       packrun.Request `json:"request"`
	Pin           string          `json:"pin,omitempty"`
	ClosureSHA256 string          `json:"closure_sha256,omitempty"`
	ExpectedMS    int64           `json:"expected_ms,omitempty"`
	// Machine is the machine axis's value the cell gave every role the
	// preset orders; nil without a machine axis.
	Machine *spec.MachineBinding `json:"machine,omitempty"`
	RunID   *uuid.UUID           `json:"run_id,omitempty"`
	Refusal string               `json:"refusal,omitempty"`
	// Refusals are those the package declared, with what they name: the
	// console words them from the test's own texts.
	Refusals []spec.Refusal `json:"refusals,omitempty"`
}

// MatrixRun is a frozen matrix submission, not a second run queue.
type MatrixRun struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	MatrixID  uuid.UUID
	Name      string
	Key       string
	Plan      MatrixPlan
	CreatedAt time.Time
}

type MatrixPlan struct {
	Options run.PackLaunchOptions `json:"options"`
	Cells   []Cell                `json:"cells"`
}

type PresetsRepository interface {
	Preset(ctx context.Context, tenantID, presetID uuid.UUID) (Preset, error)
	Presets(ctx context.Context, tenantID uuid.UUID, query Query) ([]Preset, error)
	WritePreset(ctx context.Context, preset Preset, create bool) (Preset, error)
	DeletePreset(ctx context.Context, tenantID, presetID uuid.UUID) error
}

type MatricesRepository interface {
	Matrix(ctx context.Context, tenantID, matrixID uuid.UUID) (Matrix, error)
	Matrices(ctx context.Context, tenantID uuid.UUID, query Query) ([]Matrix, error)
	WriteMatrix(ctx context.Context, matrix Matrix, create bool) (Matrix, error)
	DeleteMatrix(ctx context.Context, tenantID, matrixID uuid.UUID) error
}

type MatrixRunsRepository interface {
	MatrixRun(ctx context.Context, tenantID, matrixRunID uuid.UUID) (MatrixRun, error)
	MatrixRuns(ctx context.Context, tenantID uuid.UUID, query Query) ([]MatrixRun, error)
	MatrixRunByKey(ctx context.Context, tenantID, matrixID uuid.UUID, key string) (MatrixRun, bool, error)
	PutMatrixRun(ctx context.Context, submission MatrixRun) (MatrixRun, error)
	RecordCell(ctx context.Context, submission MatrixRun, cell Cell) error
	// ReplaceCell writes the outcome of a cell again: a retried cell's.
	ReplaceCell(ctx context.Context, submission MatrixRun, cell Cell) error
}

type Repository interface {
	PresetsRepository
	MatricesRepository
	MatrixRunsRepository
}

type Access interface {
	RoleIn(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) (string, string, error)
}

type Runs interface {
	ValidatePack(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, request packrun.Request) (
		run.PackValidation, error)
	LaunchPackPreset(
		ctx context.Context, actor auth.Actor, tenantID, presetID uuid.UUID, options run.PackLaunchOptions, key string,
		load func(context.Context) (packrun.Request, string, error),
	) (run.Run, error)
	LaunchPackWith(
		ctx context.Context, actor auth.Actor, tenantID uuid.UUID, request packrun.Request,
		options run.PackLaunchOptions, key string,
	) (run.Run, error)
	List(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, query run.ListQuery) ([]run.Run, error)
	// Get reads a run of the tenant; Cancel asks a live one to stop.
	Get(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID) (run.Run, error)
	Cancel(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID) (run.Run, error)
}

type Service struct {
	repo     Repository
	access   Access
	resolver presets.Resolver
	runs     Runs
	// profiles names provider profiles for documents; nil carries none.
	profiles Profiles
}

func New(repo Repository, access Access, resolver presets.Resolver, runs Runs) *Service {
	return &Service{repo: repo, access: access, resolver: resolver, runs: runs}
}

func (s *Service) check(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, floor tenant.Role) error {
	_, role, err := s.access.RoleIn(ctx, actor, tenantID)
	if err != nil {
		return err
	}

	if !tenant.Role(role).AtLeast(floor) {
		return errs.Forbidden("viewers cannot change presets or matrices")
	}

	return nil
}

func (s *Service) Preset(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (Preset, error) {
	if err := s.check(ctx, actor, tenantID, tenant.RoleViewer); err != nil {
		return Preset{}, err
	}

	return s.repo.Preset(ctx, tenantID, id)
}

func (s *Service) Presets(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, q Query) ([]Preset, error) {
	if err := s.check(ctx, actor, tenantID, tenant.RoleViewer); err != nil {
		return nil, err
	}

	return s.repo.Presets(ctx, tenantID, q)
}

func (s *Service) WritePreset(ctx context.Context, actor auth.Actor, preset Preset) (Preset, error) {
	if err := s.check(ctx, actor, preset.TenantID, tenant.RoleMember); err != nil {
		return Preset{}, err
	}

	preset.Name = strings.TrimSpace(preset.Name)
	if preset.Name == "" {
		return Preset{}, errs.Invalid("preset name is required").Because("name_is_required")
	}

	if err := packrun.CheckExternalBindings(preset.Definition.Binding); err != nil {
		return Preset{}, err
	}

	if _, err := s.resolver.Resolve(ctx, preset.TenantID, preset.Definition.Test, preset.Definition.Inputs); err != nil {
		return Preset{}, err
	}

	create := preset.ID == uuid.Nil
	if create {
		preset.ID = uuid.New()
	}

	return s.repo.WritePreset(ctx, preset, create)
}

func (s *Service) DeletePreset(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) error {
	if err := s.check(ctx, actor, tenantID, tenant.RoleMember); err != nil {
		return err
	}

	return s.repo.DeletePreset(ctx, tenantID, id)
}

func (s *Service) ClonePreset(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID,
	name string,
) (Preset, error) {
	params, err := s.Preset(ctx, actor, tenantID, id)
	if err != nil {
		return Preset{}, err
	}

	params.ID, params.Name = uuid.Nil, name

	return s.WritePreset(ctx, actor, params)
}

func (s *Service) ValidatePreset(ctx context.Context, actor auth.Actor, tenantID,
	id uuid.UUID,
) (run.PackValidation, error) {
	p, err := s.Preset(ctx, actor, tenantID, id)
	if err != nil {
		return run.PackValidation{}, err
	}

	return s.runs.ValidatePack(ctx, actor, tenantID, p.Definition)
}

// DescribePreset is the test a preset names now: a major line moves with
// the package's stable releases, so it is read at every call.
func (s *Service) DescribePreset(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (
	presets.Resolved, error,
) {
	p, err := s.Preset(ctx, actor, tenantID, id)
	if err != nil {
		return presets.Resolved{}, err
	}

	return s.resolver.Resolve(ctx, tenantID, p.Definition.Test, p.Definition.Inputs)
}

func (s *Service) LaunchPreset(ctx context.Context, actor auth.Actor, tenantID, presetID uuid.UUID,
	opts run.PackLaunchOptions, key string,
) (run.Run, error) {
	return s.runs.LaunchPackPreset(ctx, actor, tenantID, presetID, opts, key, func(ctx context.Context) (
		packrun.Request, string, error,
	) {
		p, err := s.repo.Preset(ctx, tenantID, presetID)

		return p.Definition, p.Name, err
	})
}

func (s *Service) Matrix(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (Matrix, error) {
	if err := s.check(ctx, actor, tenantID, tenant.RoleViewer); err != nil {
		return Matrix{}, err
	}

	return s.repo.Matrix(ctx, tenantID, id)
}

func (s *Service) Matrices(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, q Query) ([]Matrix, error) {
	if err := s.check(ctx, actor, tenantID, tenant.RoleViewer); err != nil {
		return nil, err
	}

	return s.repo.Matrices(ctx, tenantID, q)
}

func (s *Service) WriteMatrix(ctx context.Context, actor auth.Actor, matrix Matrix) (Matrix, error) {
	if err := s.check(ctx, actor, matrix.TenantID, tenant.RoleMember); err != nil {
		return Matrix{}, err
	}

	matrix.Name = strings.TrimSpace(matrix.Name)
	if matrix.Name == "" {
		return Matrix{}, errs.Invalid("matrix name is required").Because("name_is_required")
	}

	if _, err := matrices.Expand(matrix.Definition); err != nil {
		return Matrix{}, err
	}

	for _, id := range matrix.Definition.Presets {
		if _, err := s.repo.Preset(ctx, matrix.TenantID, id); err != nil {
			return Matrix{}, err
		}
	}

	create := matrix.ID == uuid.Nil
	if create {
		matrix.ID = uuid.New()
	}

	return s.repo.WriteMatrix(ctx, matrix, create)
}

func (s *Service) DeleteMatrix(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) error {
	if err := s.check(ctx, actor, tenantID, tenant.RoleMember); err != nil {
		return err
	}

	return s.repo.DeleteMatrix(ctx, tenantID, id)
}

func (s *Service) PreviewMatrix(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) ([]Cell, error) {
	m, err := s.Matrix(ctx, actor, tenantID, id)
	if err != nil {
		return nil, err
	}

	cells, err := s.plan(ctx, m)
	if err != nil {
		return nil, err
	}

	for i := range cells {
		cell := &cells[i]
		if cell.Refusal != "" {
			continue
		}

		validation, err := s.runs.ValidatePack(ctx, actor, tenantID, cell.Request)
		if err == nil {
			cell.ExpectedMS = validation.Plan.ExpectedMS

			continue
		}

		if fatal := refuseCell(cell, err); fatal != nil {
			return nil, fatal
		}
	}

	return cells, nil
}

func (s *Service) plan(ctx context.Context, matrix Matrix) ([]Cell, error) {
	cells, err := matrices.Expand(matrix.Definition)
	if err != nil {
		return nil, err
	}

	byID := make(map[uuid.UUID]Preset, len(matrix.Definition.Presets))
	for _, presetID := range matrix.Definition.Presets {
		p, err := s.repo.Preset(ctx, matrix.TenantID, presetID)
		if err != nil {
			return nil, err
		}

		byID[presetID] = p
	}

	out := make([]Cell, 0, len(cells))
	for _, cell := range cells {
		preset := byID[cell.PresetID]
		req := preset.Definition
		req.Inputs = make(map[string]any, len(req.Inputs)+len(cell.Inputs))
		maps.Copy(req.Inputs, preset.Definition.Inputs)
		maps.Copy(req.Inputs, cell.Inputs)
		req.Binding = withMachine(preset.Definition.Binding, cell.Machine)
		row := Cell{Index: cell.Index, PresetID: preset.ID, Name: preset.Name, Request: req, Machine: cell.Machine}

		resolved, err := s.resolver.Resolve(ctx, matrix.TenantID, req.Test, req.Inputs)
		if err != nil {
			if err := refuseCell(&row, err); err != nil {
				return nil, err
			}
		} else {
			row.Pin, row.ClosureSHA256 = resolved.Test, resolved.ClosureSHA256
			row.Request.Test = resolved.Test
		}

		out = append(out, row)
	}

	return out, nil
}

// withMachine is the preset's binding with the machine axis's value on
// every role it orders: vCPU, RAM and platform replaced, its disks kept.
// The preset's own binding is left as it is.
func withMachine(binding spec.Binding, machine *spec.MachineBinding) spec.Binding {
	if machine == nil {
		return binding
	}

	out := binding
	out.Machines = make(map[string]spec.MachineBinding, len(binding.Machines))

	for role, ordered := range binding.Machines {
		ordered.VCPU, ordered.RAMGB, ordered.Platform = machine.VCPU, machine.RAMGB, machine.Platform
		out.Machines[role] = ordered
	}

	return out
}

func (s *Service) MatrixRun(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (MatrixRun, error) {
	if err := s.check(ctx, actor, tenantID, tenant.RoleViewer); err != nil {
		return MatrixRun{}, err
	}

	return s.repo.MatrixRun(ctx, tenantID, id)
}

func (s *Service) MatrixRuns(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, q Query) ([]MatrixRun, error) {
	if err := s.check(ctx, actor, tenantID, tenant.RoleViewer); err != nil {
		return nil, err
	}

	return s.repo.MatrixRuns(ctx, tenantID, q)
}

func (s *Service) LaunchMatrix(ctx context.Context, actor auth.Actor, tenantID, matrixID uuid.UUID,
	opts run.PackLaunchOptions, key string,
) (MatrixRun, error) {
	if err := s.check(ctx, actor, tenantID, tenant.RoleMember); err != nil {
		return MatrixRun{}, err
	}

	if strings.TrimSpace(key) == "" {
		if actor.IsAPIToken() && actor.UserID == uuid.Nil {
			return MatrixRun{}, errs.Invalid("tenant service tokens must supply Idempotency-Key").Because(
				"idempotency_key_required")
		}

		key = uuid.NewString()
	}

	submission, found, err := s.repo.MatrixRunByKey(ctx, tenantID, matrixID, key)
	if err != nil {
		return MatrixRun{}, err
	}

	if !found {
		matrix, err := s.repo.Matrix(ctx, tenantID, matrixID)
		if err != nil {
			return MatrixRun{}, err
		}

		cells, err := s.plan(ctx, matrix)
		if err != nil {
			return MatrixRun{}, err
		}

		submission, err = s.repo.PutMatrixRun(ctx, MatrixRun{
			ID: uuid.New(), TenantID: tenantID, MatrixID: matrixID,
			Name: matrix.Name, Key: key, Plan: MatrixPlan{Options: opts, Cells: cells},
		})
		if err != nil {
			return MatrixRun{}, err
		}
	}

	for i := range submission.Plan.Cells {
		cell := &submission.Plan.Cells[i]
		if cell.RunID != nil || cell.Refusal != "" {
			continue
		}

		outcome, err := s.launchCell(ctx, actor, submission, *cell, "")
		if err != nil {
			return MatrixRun{}, err
		}

		if err := s.repo.RecordCell(ctx, submission, outcome); err != nil {
			return MatrixRun{}, err
		}
	}

	return s.repo.MatrixRun(ctx, tenantID, submission.ID)
}

// CancelMatrixRun asks every run of the launch that is still going to
// stop; a run that finished already is no error.
func (s *Service) CancelMatrixRun(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID) (MatrixRun, error) {
	if err := s.check(ctx, actor, tenantID, tenant.RoleMember); err != nil {
		return MatrixRun{}, err
	}

	submission, err := s.repo.MatrixRun(ctx, tenantID, runID)
	if err != nil {
		return MatrixRun{}, err
	}

	for i := range submission.Plan.Cells {
		cell := &submission.Plan.Cells[i]
		if cell.RunID == nil {
			continue
		}

		if _, err := s.runs.Cancel(ctx, actor, tenantID, *cell.RunID); err != nil &&
			errs.CodeOf(err) != errs.CodeConflict {
			return MatrixRun{}, err
		}
	}

	return s.repo.MatrixRun(ctx, tenantID, runID)
}

// RetryMatrixRun launches again, inside the same submission, the cells that
// made no run — refused at the launch — or whose run failed or was
// stopped. A cell whose run went well is left alone; the same key replays
// the same retry.
func (s *Service) RetryMatrixRun(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID, key string) (
	MatrixRun, error,
) {
	if err := s.check(ctx, actor, tenantID, tenant.RoleMember); err != nil {
		return MatrixRun{}, err
	}

	if strings.TrimSpace(key) == "" {
		if actor.IsAPIToken() && actor.UserID == uuid.Nil {
			return MatrixRun{}, errs.Invalid("tenant service tokens must supply Idempotency-Key").Because(
				"idempotency_key_required")
		}

		key = uuid.NewString()
	}

	submission, err := s.repo.MatrixRun(ctx, tenantID, runID)
	if err != nil {
		return MatrixRun{}, err
	}

	for i := range submission.Plan.Cells {
		cell := &submission.Plan.Cells[i]
		if cell.Refusal == "" && cell.RunID != nil {
			previous, err := s.runs.Get(ctx, actor, tenantID, *cell.RunID)
			if err != nil {
				return MatrixRun{}, err
			}

			if previous.Status != run.StatusFailed && previous.Status != run.StatusCancelled {
				continue
			}
		}

		retry := fmt.Sprintf("retry:%s:%d", key, cell.Index)

		outcome, err := s.launchCell(ctx, actor, submission, *cell, retry)
		if err != nil {
			return MatrixRun{}, err
		}

		if err := s.repo.ReplaceCell(ctx, submission, outcome); err != nil {
			return MatrixRun{}, err
		}
	}

	return s.repo.MatrixRun(ctx, tenantID, runID)
}

// launchCell launches one cell and returns its outcome — the run it made,
// or the refusal that kept it from starting. The launch records the outcome
// once, a retry replaces the old one. `retry` is empty for the launch
// itself and names the retry otherwise, so each is its own idempotent
// request.
func (s *Service) launchCell(
	ctx context.Context, actor auth.Actor, submission MatrixRun, cell Cell, retry string,
) (Cell, error) {
	opts := submission.Plan.Options
	if opts.Name == "" {
		opts.Name = cell.Name
	}

	opts.PresetID = &cell.PresetID
	if opts.Trigger == "" {
		opts.Trigger = run.TriggerMatrix
	}

	key := fmt.Sprintf("matrix:%s:%d", submission.ID, cell.Index)
	if retry != "" {
		key += ":" + retry
	}

	launched, err := s.runs.LaunchPackWith(ctx, actor, submission.TenantID, cell.Request, opts, key)
	if err != nil {
		if err := refuseCell(&cell, err); err != nil {
			return Cell{}, err
		}

		return cell, nil
	}

	cell.RunID = &launched.ID

	return cell, nil
}

// refuseCell records on a cell why its launch is refused: the reason, and
// the refusals the package declared with what they name. A failure the
// launch cannot be blamed for — the platform's own — comes back instead.
func refuseCell(cell *Cell, err error) error {
	switch errs.CodeOf(err) {
	case errs.CodeInvalid, errs.CodeValidation, errs.CodeConflict, errs.CodeNotFound, errs.CodeLimit:
	default:
		return err
	}

	if reason, _ := errs.ReasonOf(err); reason != "" {
		cell.Refusal = reason
	} else {
		cell.Refusal = string(errs.CodeOf(err))
	}

	var coded *errs.Error
	if errors.As(err, &coded) {
		for _, refusal := range coded.Refusals {
			cell.Refusals = append(cell.Refusals, spec.Refusal{Key: refusal.Key, Field: refusal.Field, Params: refusal.Params})
		}
	}

	return nil
}

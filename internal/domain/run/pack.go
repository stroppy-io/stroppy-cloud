package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/stands"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/bind"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/host"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// PackSnapshot pins the published test and keeps its admission demand separate
// from the exact interpreter input in RunSpec.
type PackSnapshot struct {
	Test                 string           `json:"test"`
	ClosureSHA256        string           `json:"closure_sha256"`
	RequestHash          string           `json:"request_hash"`
	InitialQueuePosition int              `json:"initial_queue_position"`
	Machines             []spec.Machine   `json:"machines,omitempty"`
	ManagedYDB           *spec.ManagedYDB `json:"managed_ydb,omitempty"`
	PresetID             *uuid.UUID       `json:"preset_id,omitempty"`
	// VisibleInputs are the launch inputs without their secrets, each with
	// its effective value: what a comparison may show.
	VisibleInputs map[string]string            `json:"visible_inputs,omitempty"`
	Topology      *bind.Plan                   `json:"topology,omitempty"`
	Stands        map[string]spec.StandBinding `json:"stands,omitempty"`
	// RoleMachines are the machines the launch ordered for its roles.
	RoleMachines      map[string]spec.MachineBinding `json:"role_machines,omitempty"`
	ExternalResources []string                       `json:"external_resources,omitempty"`
	// StandOp is the stand operation the run performs instead of running
	// its test (nil: an ordinary run).
	StandOp *StandOpSnapshot `json:"stand_op,omitempty"`
}

// PackLaunchOptions identifies a product operation launching the package test.
type PackLaunchOptions struct {
	Name         string         `json:"name"`
	ProfileID    *uuid.UUID     `json:"profile_id"`
	Keep         *time.Duration `json:"keep"`
	RatingTenant *bool          `json:"rating_tenant,omitempty"`
	Trigger      Trigger        `json:"trigger"`
	PresetID     *uuid.UUID     `json:"preset_id"`
	ScheduleID   *uuid.UUID     `json:"schedule_id"`
	ParentRunID  *uuid.UUID     `json:"parent_run_id,omitempty"`
	SuiteRunID   *uuid.UUID     `json:"suite_run_id"`
	CellID       string         `json:"cell_id"`
	// Stand is the stand operation the run performs instead of its test.
	Stand *spec.StandOp `json:"stand,omitempty"`
}

// PackValidation is the preview of exactly the path launch prepares.
// PackQuotaError distinguishes a package quota refusal from form validation.
type PackQuotaError struct{ Cause error }

func (e *PackQuotaError) Error() string { return e.Cause.Error() }
func (e *PackQuotaError) Unwrap() error { return e.Cause }

type PackValidation struct {
	Test          string
	ClosureSHA256 string
	Plan          bind.Plan
	Quotas        []provider.Quota
}

// PackExecutor evaluates a pinned package in a bounded worker.
type PackExecutor interface {
	Preview(ctx context.Context, files host.Closure, module version.Module, run *spec.PackRun) (bind.Plan, error)
	Roles(ctx context.Context, files host.Closure, module version.Module, run *spec.PackRun) ([]bind.RoleNeed, error)
}

// PackClosures loads files by the published closure rather than re-resolving them.
type PackClosures interface {
	ClosureFiles(ctx context.Context, modules map[string]packages.PinnedModule) (host.Closure, error)
}

// PackPipeline gets and submits the interpreter worker independently of the active tag.
type PackPipeline interface {
	PackPipelineImage(ctx context.Context) (string, error)
	StartPackRun(ctx context.Context, id, image string, input any, labels map[string]string) error
	HasRunSecret(ctx context.Context, name string) (bool, error)
	DeleteSecret(ctx context.Context, name string) error
}

// PackStands snapshots brought machines, acquires their leases as a set and
// reconciles them at run finalization.
type PackStands interface {
	PreviewRun(ctx context.Context, tenantID uuid.UUID, name string) (spec.BroughtStand, map[string]spec.Calib, error)
	LeaseRun(ctx context.Context, tenantID, runID uuid.UUID, names []string) (bool, error)
	FinishRun(ctx context.Context, tenantID uuid.UUID, name string, outcome stands.Outcome) error
}

// PackResultRecorder persists rows before projection closes the run.
type PackResultRecorder interface {
	Record(ctx context.Context, row *Run, output *spec.PackResult) error
}

// PackAdmission owns the additional operations the common run lifecycle uses
// for a package run.
type PackAdmission struct {
	prepare  *packrun.Service
	closures PackClosures
	executor PackExecutor
	pipeline PackPipeline
	stands   PackStands
	results  PackResultRecorder
}

func NewPackAdmission(prepare *packrun.Service, closures PackClosures, executor PackExecutor,
	pipeline PackPipeline, standStore PackStands, recorder PackResultRecorder,
) *PackAdmission {
	return &PackAdmission{
		prepare: prepare, closures: closures, executor: executor,
		pipeline: pipeline, stands: standStore, results: recorder,
	}
}

func (s *Service) WithPackAdmission(pack *PackAdmission)   { s.pack = pack }
func (p *Projector) WithPackAdmission(pack *PackAdmission) { p.pack = pack }

// ValidatePack has no side effects, including when it reports a refusal.
func (s *Service) ValidatePack(ctx context.Context, actor auth.Actor, tenantID uuid.UUID,
	req packrun.Request,
) (PackValidation, error) {
	if err := s.member(ctx, actor, tenantID); err != nil {
		return PackValidation{}, err
	}

	_, validation, err := s.preparePack(ctx, actor, tenantID, req)

	return validation, err
}

// PackRoles is what the stand of the launch's test asks of it on its inputs:
// the roles to give a machine and their disks. It has no side effects.
func (s *Service) PackRoles(ctx context.Context, actor auth.Actor, tenantID uuid.UUID,
	req packrun.Request,
) ([]bind.RoleNeed, error) {
	if err := s.member(ctx, actor, tenantID); err != nil {
		return nil, err
	}

	input, files, err := s.loadPack(ctx, actor, tenantID, req)
	if err != nil {
		return nil, err
	}

	roles, err := s.pack.executor.Roles(ctx, files, input.Module, &input.Run)
	if err != nil {
		return nil, packrun.ScrubRefusal(err, manifestOf(&input), input.Run.Inputs)
	}

	return roles, nil
}

func (s *Service) LaunchPack(ctx context.Context, actor auth.Actor, tenantID uuid.UUID, req packrun.Request,
	key string,
) (Run, error) {
	return s.LaunchPackWith(ctx, actor, tenantID, req, PackLaunchOptions{}, key)
}

func (s *Service) LaunchPackWith(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, req packrun.Request, opts PackLaunchOptions, key string,
) (Run, error) {
	return s.launchPack(ctx, actor, tenantID, req, opts, key, func(context.Context) (packrun.Request, string, error) {
		return req, "", nil
	})
}

// LaunchPackPreset checks replay before reading the mutable preset definition.
func (s *Service) LaunchPackPreset(
	ctx context.Context, actor auth.Actor, tenantID, presetID uuid.UUID, opts PackLaunchOptions, key string,
	load func(context.Context) (packrun.Request, string, error),
) (Run, error) {
	opts.PresetID = &presetID

	return s.launchPack(ctx, actor, tenantID, packrun.Request{}, opts, key, load)
}

// RerunPack starts a new package run with the original pin and inputs.
func (s *Service) RerunPack(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID,
	name string, keep *time.Duration, key string,
) (Run, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Run{}, err
	}

	prev, err := s.owned(ctx, tenantID, runID)
	if err != nil {
		return Run{}, err
	}

	if prev.Snapshot.Pack == nil {
		return Run{}, errs.Invalid("only package runs can be rerun").Because("pack_run_invalid")
	}

	if keep != nil && *keep < 0 {
		return Run{}, errs.Invalid("keep must not be negative").Because("keep_must_not_be_negative")
	}

	var input spec.PackRun

	decoder := json.NewDecoder(bytes.NewReader(prev.RunSpec))
	decoder.UseNumber()

	if err := decoder.Decode(&input); err != nil {
		return Run{}, fmt.Errorf("decode source package run: %w", err)
	}

	profileID := prev.Snapshot.ProviderProfile.ID
	if input.Test == "" || profileID == uuid.Nil || input.Closure.SHA256 == "" ||
		input.Closure.SHA256 != prev.Snapshot.Pack.ClosureSHA256 {
		return Run{}, errs.New(errs.CodeInternal, "original package run has no valid pin or provider profile")
	}

	if name == "" {
		name = prev.Name
	}

	req := packrun.Request{
		Test: input.Test, Inputs: input.Inputs, Binding: input.Binding,
		ProfileID: &profileID, Keep: input.Keep.Std(),
	}
	opts := PackLaunchOptions{
		Name: name, Keep: keep,
		ParentRunID: &prev.ID, PresetID: prev.Snapshot.Pack.PresetID,
	}

	return s.LaunchPackWith(ctx, actor, prev.TenantID, req, opts, key)
}

func (s *Service) launchPack(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, identity packrun.Request, opts PackLaunchOptions,
	key string,
	load func(context.Context) (packrun.Request, string, error),
) (Run, error) {
	if err := s.writer(ctx, actor, tenantID); err != nil {
		return Run{}, err
	}

	if actor.IsAPIToken() && actor.UserID == uuid.Nil && strings.TrimSpace(key) == "" {
		return Run{}, errs.Invalid("tenant service tokens must supply Idempotency-Key").Because("idempotency_key_required")
	}

	hash, err := packRequestHash(identity, opts)
	if err != nil {
		return Run{}, err
	}

	if previous, found, err := s.replayPack(ctx, tenantID, key, hash); err != nil || found {
		return previous, err
	}

	req, name, err := load(ctx)
	if err != nil {
		return Run{}, err
	}

	if opts.Name == "" {
		opts.Name = name
	}

	if opts.ProfileID != nil {
		req.ProfileID = opts.ProfileID
	}

	if opts.Keep != nil {
		req.Keep = *opts.Keep
	}

	input, preview, err := s.preparePack(ctx, actor, tenantID, req)
	if err != nil {
		return Run{}, err
	}

	input.Run.Stand = opts.Stand

	row, err := packRow(actor, tenantID, &input, preview, opts, hash)
	if err != nil {
		return Run{}, err
	}

	return s.queuePack(ctx, &row, key)
}

func (s *Service) queuePack(ctx context.Context, row *Run, key string) (Run, error) {
	tenantID, runID, hash := row.TenantID, row.ID, row.Snapshot.Pack.RequestHash

	err := s.repo.Admit(ctx, tenantID, func(ctx context.Context) error {
		if previous, found, err := s.replayPack(ctx, tenantID, key, hash); err != nil || found {
			*row = previous

			return err
		}

		queued, err := s.repo.QueuedOf(ctx, tenantID)
		if err != nil {
			return err
		}

		queued = append(queued, *row)
		prioritize(queued)
		row.Snapshot.Pack.InitialQueuePosition = slices.IndexFunc(queued, func(r Run) bool { return r.ID == runID }) + 1

		return s.repo.Insert(ctx, *row, key)
	})
	if err != nil {
		return Run{}, err
	}

	if row.ID == runID {
		s.admitTenantNow(ctx, tenantID)
	}

	return s.repo.ByID(ctx, row.ID)
}

func packRequestHash(req packrun.Request, opts PackLaunchOptions) (string, error) {
	raw, err := canonicalParams(struct {
		Request packrun.Request
		Options PackLaunchOptions
	}{req, opts})
	if err != nil {
		return "", fmt.Errorf("pack request: %w", err)
	}

	sum := sha256.Sum256(raw)

	return hex.EncodeToString(sum[:]), nil
}

func (s *Service) replayPack(ctx context.Context, tenantID uuid.UUID, key, hash string) (Run, bool, error) {
	existing, found, err := s.replay(ctx, tenantID, key)
	if err != nil || !found {
		return existing, found, err
	}

	if existing.Snapshot.Pack == nil || existing.Snapshot.Pack.RequestHash != hash {
		return Run{}, false, errs.Conflict("Idempotency-Key already refers to another request").Because(
			"run_idempotency_conflict")
	}

	return existing, true, nil
}

// loadPack is the launch's run input with the stands it brings, and the
// files of its pinned closure.
func (s *Service) loadPack(ctx context.Context, actor auth.Actor, tenantID uuid.UUID,
	req packrun.Request,
) (packrun.Input, host.Closure, error) {
	if err := packrun.CheckExternalBindings(req.Binding); err != nil {
		return packrun.Input{}, nil, err
	}

	slug, namespace, err := s.tenantScope(ctx, actor, tenantID)
	if err != nil {
		return packrun.Input{}, nil, err
	}

	input, err := s.pack.prepare.PrepareInput(ctx, actor, packrun.Scope{
		ID: tenantID, Slug: slug,
		Namespace: namespace,
	}, req)
	if err != nil {
		return packrun.Input{}, nil, err
	}

	if err := s.pack.bring(s.scope(ctx, namespace), tenantID, &input.Run); err != nil {
		return packrun.Input{}, nil, err
	}

	input.Namespace = namespace

	files, err := s.pack.closures.ClosureFiles(ctx, input.Release.Closure)
	if err != nil {
		return packrun.Input{}, nil, fmt.Errorf("pack closure: %w", err)
	}

	return input, files, nil
}

func (s *Service) preparePack(ctx context.Context, actor auth.Actor, tenantID uuid.UUID,
	req packrun.Request,
) (packrun.Input, PackValidation, error) {
	input, files, err := s.loadPack(ctx, actor, tenantID, req)
	if err != nil {
		return packrun.Input{}, PackValidation{}, err
	}

	plan, err := s.pack.executor.Preview(ctx, files, input.Module, &input.Run)
	if err != nil {
		return packrun.Input{}, PackValidation{}, packrun.ScrubRefusal(err, manifestOf(&input), input.Run.Inputs)
	}

	if len(plan.Refusals) > 0 {
		return packrun.Input{}, PackValidation{}, packRefused(plan.Refusals)
	}

	plan.System, err = packrun.ScrubSystem(plan.System, manifestOf(&input), input.Run.Inputs)
	if err != nil {
		return packrun.Input{}, PackValidation{}, err
	}

	demand := packDemand(&input.Run, plan.Machines, plan.ManagedYDB)

	quotas, err := s.quotaSnapshot(ctx, &input.Profile, &demand)
	if err != nil {
		var coded *errs.Error
		if errors.As(err, &coded) && coded.Code == errs.CodeLimit {
			err = &PackQuotaError{Cause: err}
		}

		return packrun.Input{}, PackValidation{}, err
	}

	return input, PackValidation{
		Test: input.PinnedTest, ClosureSHA256: input.Run.Closure.SHA256, Plan: plan,
		Quotas: quotas,
	}, nil
}

// manifestOf is the test the launch pinned, as its release describes it;
// nil when the release does not carry it.
func manifestOf(input *packrun.Input) *abi.TestManifest {
	for _, test := range input.Release.Tests {
		if test != nil && test.Key == pinnedKey(input.PinnedTest) {
			return test
		}
	}

	return nil
}

func packRefused(refusals []spec.Refusal) error {
	out := errs.Invalid("test refused the bound stand").Because("pack_start_refused")

	for _, refusal := range refusals {
		out.Refusals = append(out.Refusals, errs.Refusal{
			Key: refusal.Key, Field: refusal.Field, Params: errs.DisplayParams(refusal.Params), Platform: refusal.Platform,
		})
	}

	return out
}

func (p *PackAdmission) bring(ctx context.Context, tenantID uuid.UUID, input *spec.PackRun) error {
	names := boundStandNames(input.Binding)
	if len(names) == 0 {
		return nil
	}

	input.Stands = make(map[string]spec.BroughtStand, len(names))
	input.Calibs = make(map[string]spec.Calib)

	for _, name := range names {
		stand, calibs, err := p.stands.PreviewRun(ctx, tenantID, name)
		if err != nil {
			return err
		}

		input.Stands[name] = stand
		maps.Copy(input.Calibs, calibs)
	}

	return nil
}

func boundStandNames(binding spec.Binding) []string {
	names := make([]string, 0, len(binding.Stands))
	for _, stand := range binding.Stands {
		names = append(names, stand.Stand)
	}

	slices.Sort(names)

	return slices.Compact(names)
}

func packRow(actor auth.Actor, tenantID uuid.UUID, input *packrun.Input, validation PackValidation,
	opts PackLaunchOptions, hash string,
) (Run, error) {
	raw, err := json.Marshal(input.Run)
	if err != nil {
		return Run{}, fmt.Errorf("pack run input: %w", err)
	}

	trigger := opts.Trigger
	if trigger == "" {
		trigger = TriggerManual
		if actor.IsAPIToken() {
			trigger = TriggerAPI
		}
	}

	name := opts.Name
	if name == "" {
		name = input.PinnedTest
	}

	profile := Ref{ID: input.Profile.ID, Name: input.Profile.Name}
	keep := input.Run.Keep.Std()
	now := time.Now().UTC()
	visible := map[string]string{}

	if test := manifestOf(input); test != nil {
		inputs, err := packrun.VisibleInputs(test, input.Run.Inputs)
		if err != nil {
			return Run{}, err
		}

		visible = packrun.InputTexts(inputs)
	}

	// A launch ranks nothing until its author opts it in; a matrix passes
	// the tenant's default explicitly.
	ratingTenant := opts.RatingTenant != nil && *opts.RatingTenant
	if opts.Stand != nil {
		// A stand operation measures nothing to rank.
		ratingTenant = false
	}

	row := Run{
		ID: input.ID, TenantID: tenantID, GrapheneNamespace: input.Namespace, Name: name,
		Status: StatusPending, Phase: PhaseQueued, Trigger: trigger, AuthorID: authorOf(actor), RatingTenant: ratingTenant,
		ScheduleID: opts.ScheduleID, ParentRunID: opts.ParentRunID, SuiteRunID: opts.SuiteRunID, CellID: opts.CellID,
		Keep: keep, RunSpec: raw, CreatedAt: now, UpdatedAt: now, State: NewState(),
		Labels: map[string]string{},
		Snapshot: Snapshot{
			ProviderProfile: profile, ProviderKind: string(input.Profile.Kind), Keep: keep.String(),
			Pack: &PackSnapshot{
				Test: validation.Test, ClosureSHA256: validation.ClosureSHA256, RequestHash: hash,
				Machines: validation.Plan.Machines, ManagedYDB: validation.Plan.ManagedYDB, PresetID: opts.PresetID,
				VisibleInputs: visible,
				Topology: &bind.Plan{
					Roles: validation.Plan.Roles, Services: validation.Plan.Services,
					Resources: validation.Plan.Resources, Links: validation.Plan.Links, System: validation.Plan.System,
				},
				Stands:            input.Run.Binding.Stands,
				RoleMachines:      input.Run.Binding.Machines,
				ExternalResources: slices.Sorted(maps.Keys(input.Run.Binding.External)),
			},
		},
		Summary: Summary{ProviderProfile: &profile, ProviderKind: string(input.Profile.Kind)},
	}

	if opts.Stand != nil {
		row.Snapshot.Pack.StandOp = standOpOf(opts.Stand)
	}

	if validation.Test == "" {
		// An enrollment plans no stand of a test.
		row.Snapshot.Pack.Topology = nil
	}

	return row, nil
}

// pinnedKey is the test's key in its address, owner/name@vN/version/key.
func pinnedKey(address string) string {
	return address[strings.LastIndex(address, "/")+1:]
}

func packDemand(input *spec.PackRun, machines []spec.Machine, managed *spec.ManagedYDB) spec.Run {
	return spec.Run{Provider: input.Provider, Network: input.Network, Machines: machines, ManagedYDB: managed}
}

func admissionSpec(row *Run) (spec.Run, error) {
	if row.Snapshot.Pack == nil {
		var legacy spec.Run

		if err := json.Unmarshal(row.RunSpec, &legacy); err != nil {
			return spec.Run{}, fmt.Errorf("decode queued run input: %w", err)
		}

		return legacy, nil
	}

	var input spec.PackRun
	if err := json.Unmarshal(row.RunSpec, &input); err != nil {
		return spec.Run{}, fmt.Errorf("stored pack input: %w", err)
	}

	return packDemand(&input, row.Snapshot.Pack.Machines, row.Snapshot.Pack.ManagedYDB), nil
}

func (s *Service) packImage(ctx context.Context, queued []Run) string {
	for i := range queued {
		r := &queued[i]
		if r.Snapshot.Pack == nil {
			continue
		}

		image, err := s.pack.pipeline.PackPipelineImage(s.scope(ctx, r.GrapheneNamespace))
		if err != nil {
			s.warn("queue: pack interpreter image", err)

			return ""
		}

		return image
	}

	return ""
}

func (p *PackAdmission) lease(ctx context.Context, row *Run) (bool, error) {
	var input spec.PackRun
	if err := json.Unmarshal(row.RunSpec, &input); err != nil {
		return false, fmt.Errorf("stored pack binding: %w", err)
	}

	names := standLeaseNames(&input)
	if len(names) == 0 {
		return true, nil
	}

	return p.stands.LeaseRun(ctx, row.TenantID, row.ID, names)
}

func (s *Service) startingDemand(ctx context.Context, starting Starting) (spec.Run, error) {
	var kind struct {
		Closure *spec.ClosureRef `json:"closure"`
	}
	if err := json.Unmarshal(starting.Spec, &kind); err != nil {
		return spec.Run{}, fmt.Errorf("starting spec: %w", err)
	}

	if kind.Closure == nil {
		return admissionSpec(&Run{RunSpec: starting.Spec})
	}

	r, err := s.repo.ByID(ctx, starting.ID)
	if err != nil {
		return spec.Run{}, err
	}

	return admissionSpec(&r)
}

func (p *PackAdmission) submit(ctx context.Context, g Graphene, row *Run) error {
	return submitWith(ctx, g, row.submittedAt(), row.GrapheneID(), row.RunSpec, runLabels(*row),
		func(ctx context.Context, runID string, params any, labels map[string]string) error {
			var input spec.PackRun
			if err := json.Unmarshal(row.RunSpec, &input); err != nil {
				return fmt.Errorf("stored pack input: %w", err)
			}

			name := input.Registry.TokenSecret

			has, err := p.pipeline.HasRunSecret(ctx, name)
			if err != nil {
				return err
			}

			if !has {
				scope := packrun.Scope{ID: row.TenantID, Slug: input.Tenant, Namespace: row.GrapheneNamespace}
				if _, err := p.prepare.MintRegistryToken(ctx, scope, row.GrapheneID(), name,
					input.Limits.RunTimeout()); err != nil {
					return err
				}
			}

			return p.pipeline.StartPackRun(ctx, runID, row.PipelineRevision, params, labels)
		})
}

func (p *PackAdmission) finish(ctx, sctx context.Context, row *Run, result *spec.PackResult) error {
	var input spec.PackRun
	if err := json.Unmarshal(row.RunSpec, &input); err != nil {
		return fmt.Errorf("stored pack input: %w", err)
	}

	for _, name := range standLeaseNames(&input) {
		out := stands.Outcome{Run: row.ID, Calibs: make(map[string]spec.Calib)}

		for _, brought := range input.Stands[name].Machines {
			for i := range result.Machines {
				machine := &result.Machines[i]
				if machine.Name == brought.Name && machine.Calib != nil {
					out.Calibs[machine.Name] = *machine.Calib
				}
			}

			for _, dirty := range result.Dirty {
				if dirty.Machine == brought.Name {
					out.Dirty = append(out.Dirty, dirty)
				}
			}
		}

		if err := p.stands.FinishRun(ctx, row.TenantID, name, out); err != nil {
			return err
		}
	}

	return p.pipeline.DeleteSecret(sctx, input.Registry.TokenSecret)
}

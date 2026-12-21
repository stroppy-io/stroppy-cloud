// Package packpages reads the views of an authorized run against its pinned release.
package packpages

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const (
	readTimeout = 10 * time.Second
	maxRows     = 10000
	maxRunJSON  = 16 << 20
)

// Runs enforces membership and ownership before any read.
type Runs interface {
	Get(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (run.Run, error)
}

// Registry reads an exact release under the tenant's visibility rules.
type Registry interface {
	ReleaseOf(ctx context.Context, tenantID *uuid.UUID, owner, name, version string) (packages.Release, error)
	Pinned(ctx context.Context, owner, name, version string) (packages.Release, error)
	// LatestRelease is the newest stable release of a major line.
	LatestRelease(ctx context.Context, tenantID *uuid.UUID, module version.Module) (packages.Release, error)
}

// Blobs opens immutable release assets, selected from the authorized manifest.
type Blobs interface {
	Open(ctx context.Context, sha string) ([]byte, error)
}

// NoBlobs is for installations without a release blob reader.
type NoBlobs struct{}

func (NoBlobs) Open(context.Context, string) ([]byte, error) {
	return nil, sourceUnavailable()
}

// Service reads results, steps and pages; it does not submit runs.
type Service struct {
	runs     Runs
	registry Registry
	blobs    Blobs
	sources  Sources
	history  History
	clock    func() time.Time
	cel      *cel.Env
	words    *wordCache
	newest   *lineCache
}

// New creates the read service with its explicit data dependencies.
func New(runs Runs, registry Registry, blobs Blobs, sources Sources, history History, clock func() time.Time) (
	*Service, error,
) {
	env, err := cel.NewEnv(
		cel.Variable("inputs", cel.MapType(cel.StringType, cel.DynType)),
		cel.Variable("run", cel.MapType(cel.StringType, cel.DynType)),
	)
	if err != nil {
		return nil, fmt.Errorf("pack page CEL environment: %w", err)
	}

	return &Service{
		runs: runs, registry: registry, blobs: blobs, sources: sources, history: history, clock: clock, cel: env,
		words:  newWordCache(),
		newest: newLineCache(),
	}, nil
}

type snapshot struct {
	run     run.Run
	input   spec.PackRun
	output  spec.PackResult
	release packages.Release
	test    *abi.TestManifest
}

func (s *Service) load(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID) (snapshot, error) {
	current, err := s.authorized(ctx, actor, tenantID, runID)
	if err != nil {
		return snapshot{}, err
	}

	return s.loadRow(ctx, &current)
}

// authorized reads a run the actor may see.
func (s *Service) authorized(ctx context.Context, actor auth.Actor, tenantID, runID uuid.UUID) (run.Run, error) {
	current, err := s.runs.Get(ctx, actor, tenantID, runID)
	if err != nil {
		return run.Run{}, fmt.Errorf("authorize pack run: %w", err)
	}

	if current.TenantID != tenantID || current.ID != runID || current.DeletedAt != nil {
		return run.Run{}, errs.NotFound("run")
	}

	return current, nil
}

// standOp tells a run that operates a stand instead of running a test.
func standOp(row *run.Run) bool {
	return row.Snapshot.Pack != nil && row.Snapshot.Pack.StandOp != nil
}

// loadRow reads a run's pinned release and test. It authorizes nothing:
// the caller has.
func (s *Service) loadRow(ctx context.Context, row *run.Run) (snapshot, error) {
	snap, err := decodeRun(row)
	if err != nil {
		return snapshot{}, err
	}

	if snap.input.Test == "" {
		return snapshot{}, errs.NotFound("pack run").Because("pack_run_not_found")
	}

	release, test, err := s.pinned(ctx, row.TenantID, &snap.input)
	if err != nil {
		return snapshot{}, err
	}

	snap.release, snap.test = release, test

	return snap, nil
}

func decodeRun(row *run.Run) (snapshot, error) {
	snap := snapshot{run: *row}
	if len(row.RunSpec) > maxRunJSON || len(row.Result) > maxRunJSON {
		return snapshot{}, limit("stored run exceeds read budget")
	}

	if err := json.Unmarshal(row.RunSpec, &snap.input); err != nil ||
		!standOp(row) && (snap.input.Test == "" || snap.input.Closure.SHA256 == "") {
		return snapshot{}, errs.NotFound("pack run").Because("pack_run_not_found")
	}

	if !hasResult(row.Result) {
		snap.output.Steps = row.State.PackSteps
		snap.output.Alerts = row.State.PackAlerts

		return snap, nil
	}

	if err := json.Unmarshal(row.Result, &snap.output); err != nil {
		return snapshot{}, errs.Wrap(errs.CodeInternal, "invalid stored pack result", err)
	}

	if snap.output.Test != snap.input.Test {
		return snapshot{}, errs.New(errs.CodeInternal, "stored pack result does not match the pinned test")
	}

	if len(snap.output.Rows) > maxRows || len(snap.output.Steps) > maxRows {
		return snapshot{}, limit("stored result exceeds row budget")
	}

	return snap, nil
}

func hasResult(raw json.RawMessage) bool {
	switch string(raw) {
	case "", "{}", "null":
		return false
	default:
		return true
	}
}

func (s *Service) pinned(ctx context.Context, tenantID uuid.UUID, input *spec.PackRun) (packages.Release,
	*abi.TestManifest, error,
) {
	addr, err := input.Address()
	if err != nil {
		return packages.Release{}, nil, errs.Wrap(errs.CodeInternal, "invalid pinned test", err)
	}

	mod, err := version.ParseModule(addr.Module)
	if err != nil {
		return packages.Release{}, nil, errs.Wrap(errs.CodeInternal, "invalid pinned module", err)
	}

	release, err := s.registry.ReleaseOf(ctx, &tenantID, mod.Owner, mod.Name, addr.Version)
	if err != nil {
		return packages.Release{}, nil, fmt.Errorf("read pinned release: %w", err)
	}

	if release.ClosureSHA256 != input.Closure.SHA256 {
		return packages.Release{}, nil, errs.New(errs.CodeConflict,
			"release does not match the pinned closure").Because("pinned_closure_mismatch")
	}

	for _, test := range release.Tests {
		if test != nil && test.Key == addr.Key {
			return release, test, nil
		}
	}

	return packages.Release{}, nil, errs.NotFound("pinned test").Because("pinned_test_not_found")
}

func limit(detail string) error {
	return errs.New(errs.CodeLimit, detail).Because("pack_page_limit")
}

func sourceUnavailable() error {
	return errs.New(errs.CodeUnavailable, "pack source is not connected")
}

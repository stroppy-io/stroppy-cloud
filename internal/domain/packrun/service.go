// Package packrun prepares a pack run: the input the stroppy-pack-run
// interpreter executes (pipelines/spec.PackRun) — the test's pinned
// closure, the tenant's provider, the run's limits and its registry token.
// Nothing is stored and no run is started: the run's door stores the
// prepared run and submits it, and admission (queue, quotas, subnets) is
// its step too.
package packrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/token"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// registryPrefix names the Graphene secret that holds a run's registry token.
const registryPrefix = "stroppy-pack-registry-"

// RegistrySecret is the name of the Graphene secret that holds a run's
// registry token.
func RegistrySecret(runID string) string { return registryPrefix + runID }

// The identity labels on every series of a run.
const (
	labelRun       = spec.ScopeRun
	labelNamespace = spec.ScopeNamespace
)

// Config is what every pack run is prepared with.
type Config struct {
	// PublicURL is the registry as a run reaches it: the server's origin.
	PublicURL string
	// Limits bound the run; MaxSteps is the Starlark budget of its load.
	// Limits.RunTimeoutMS is the bound of a launch that names none.
	Limits spec.PackLimits
	// MaxRunTimeout is the longest bound a launch may name.
	MaxRunTimeout time.Duration
	// Machines are the defaults a stand's machines are ordered with.
	Machines spec.MachineDefaults
	// Lineup is the ladder the stand's sizes mean; Calibration how the run
	// measures its machines.
	Lineup      spec.Lineup
	Calibration spec.Calibration
	// MetricsURL is the metrics API the run's metric conditions ask; empty
	// refuses a metric condition with that cause.
	MetricsURL string
	// TokenGrace is how long the run's registry token lives past the run's
	// own bound.
	TokenGrace time.Duration
}

// Scope is the tenant a run is prepared in, as its door resolved it.
type Scope struct {
	ID        uuid.UUID
	Slug      string
	Namespace string
}

// Request is what the caller asks to run.
type Request struct {
	// Test is owner/name@vN/<version>/<key>.
	Test   string         `json:"test"`
	Inputs map[string]any `json:"inputs,omitempty"`
	// Binding pins roles to existing stands (refused until stands are
	// leased, 1.6) and resources to given endpoints.
	Binding spec.Binding `json:"bind,omitzero"`
	// ProfileID is the provider profile; nil: the tenant's only ready one.
	ProfileID *uuid.UUID    `json:"provider_profile_id,omitempty"`
	Keep      time.Duration `json:"keep,omitempty"`
	// RunTimeout is the run's bound; zero: the installation's default.
	RunTimeout spec.Duration `json:"run_timeout,omitzero"`
}

// Prepared is a run ready to be stored and submitted.
type Prepared struct {
	Run     spec.PackRun
	RunID   uuid.UUID
	TokenID uuid.UUID
}

// Registry reads releases under the viewer's area rule.
type Registry interface {
	ReleaseOf(ctx context.Context, tenantID *uuid.UUID, owner, name, ver string) (packages.Release, error)
	LatestRelease(ctx context.Context, tenantID *uuid.UUID, module version.Module) (packages.Release, error)
}

// Profiles reads the tenant's provider profiles.
type Profiles interface {
	Get(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID) (provider.Profile, error)
	List(ctx context.Context, actor auth.Actor, tenantID uuid.UUID) ([]provider.Profile, error)
}

// Secrets writes a Graphene secret.
type Secrets interface {
	SetSecret(ctx context.Context, name, value string) error
}

// Tokens mints and revokes the run's registry token.
type Tokens interface {
	MintRun(ctx context.Context, tenantID uuid.UUID, slug, runID string, expires time.Time) (token.Created, error)
	RevokeRun(ctx context.Context, tenantID, tokenID uuid.UUID) error
}

// Service prepares pack runs.
type Service struct {
	cfg      *Config
	registry Registry
	profiles Profiles
	secrets  Secrets
	tokens   Tokens
	// scope narrows a context to the tenant's Graphene namespace.
	scope func(context.Context, string) context.Context
}

// NewService builds the service.
func NewService(
	cfg *Config, registry Registry, profiles Profiles, secrets Secrets, tokens Tokens,
	scope func(context.Context, string) context.Context,
) *Service {
	return &Service{cfg: cfg, registry: registry, profiles: profiles, secrets: secrets, tokens: tokens, scope: scope}
}

// Enrollment is the run input of a stand operation with no test — the
// machines, the ladder, calibration and limits every pack run carries; the
// stands service names the run and its stand operation.
func (s *Service) Enrollment(tenant string) spec.PackRun {
	return spec.PackRun{
		Tenant: tenant, Registry: spec.Registry{URL: s.cfg.PublicURL},
		Machines: s.cfg.Machines, MetricsURL: s.cfg.MetricsURL, Limits: s.cfg.Limits, Lineup: s.cfg.Lineup,
		Calibration: s.cfg.Calibration,
	}
}

// Prepare compiles a run of a published test: nothing is stored, and what
// it leaves behind — the run's token and its secret — expires with the run.
func (s *Service) Prepare(ctx context.Context, actor auth.Actor, scope Scope, req Request) (Prepared, error) {
	input, err := s.PrepareInput(ctx, actor, scope, req)
	if err != nil {
		return Prepared{}, err
	}

	tokenID, err := s.MintRegistryToken(ctx, scope, input.Run.RunID, input.Run.Registry.TokenSecret,
		input.Run.Limits.RunTimeout())
	if err != nil {
		return Prepared{}, err
	}

	return Prepared{Run: input.Run, RunID: input.ID, TokenID: tokenID}, nil
}

// Input is prepared without any writes; the queue stores it before its token
// is minted. Preview uses the same pinned release and provider.
type Input struct {
	ID         uuid.UUID
	Namespace  string
	Run        spec.PackRun
	Profile    provider.Profile
	PinnedTest string
	Release    packages.Release
	Module     version.Module
}

func (s *Service) PrepareInput(ctx context.Context, actor auth.Actor, scope Scope, req Request) (Input, error) {
	module, release, key, err := s.resolve(ctx, scope.ID, req.Test)
	if err != nil {
		return Input{}, err
	}

	profile, err := s.profile(ctx, actor, scope.ID, req.ProfileID)
	if err != nil {
		return Input{}, err
	}

	if profile.Status != provider.StatusReady {
		return Input{}, errs.Invalid(fmt.Sprintf("provider profile %q is %s", profile.Name,
			profile.Status)).Because("profile_not_ready", "name", profile.Name, "status", string(profile.Status))
	}

	limits, err := s.limitsOf(req)
	if err != nil {
		return Input{}, err
	}

	runID := uuid.New()
	run := spec.PackRun{
		RunID: runID.String(), Tenant: scope.Slug, Test: module.String() + "/" + release.Version + "/" + key,
		Inputs: req.Inputs, Binding: req.Binding, Keep: spec.Duration(req.Keep),
		Closure: spec.ClosureRef{SHA256: release.ClosureSHA256}, Registry: spec.Registry{
			URL:         s.cfg.PublicURL,
			TokenSecret: RegistrySecret(runID.String()),
		},
		Machines: s.cfg.Machines, MetricsURL: s.cfg.MetricsURL, Limits: limits, Lineup: s.cfg.Lineup,
		Calibration: s.cfg.Calibration, Profile: profile.Name,
		Provider: spec.Provider{
			Kind: spec.ProviderKind(profile.Kind), Settings: profile.Settings,
			CredentialsSecret: provider.ActiveCredentials(profile), ProviderConfigName: spec.ProviderConfigName(
				scope.Namespace, profile.ID.String()),
		},
		Network: provider.NetworkOf(profile.Settings),
		Observability: spec.Observability{
			Labels: map[string]string{labelRun: runID.String(), labelNamespace: scope.Namespace},
		},
	}

	var region struct {
		Zone string `json:"zone"`
	}
	if len(profile.Settings) > 0 {
		if err := json.Unmarshal(profile.Settings, &region); err != nil {
			return Input{}, fmt.Errorf("provider zone: %w", err)
		}

		if region.Zone != "" {
			run.Machines.Zone = region.Zone
		}
	}

	if err := run.Validate(); err != nil {
		return Input{}, errs.Invalid(err.Error()).Because("pack_run_invalid")
	}

	return Input{
		ID: runID, Namespace: scope.Namespace, Run: run, Profile: profile,
		PinnedTest: release.Address() + "/" + key, Release: release, Module: module,
	}, nil
}

func (s *Service) resolve(ctx context.Context, tenantID uuid.UUID, test string) (version.Module,
	packages.Release, string, error,
) {
	module, named, key, err := parseTest(test)
	if err != nil {
		return version.Module{}, packages.Release{}, "", err
	}

	var release packages.Release
	if named == "" {
		release, err = s.registry.LatestRelease(ctx, &tenantID, module)
	} else {
		release, err = s.registry.ReleaseOf(ctx, &tenantID, module.Owner, module.Name, named)
	}

	if err != nil {
		return module, packages.Release{}, "", err
	}

	if release.Yanked() {
		return module, packages.Release{}, "", errs.Conflict(fmt.Sprintf("%s is yanked: %s", release.Address(),
			release.YankReason)).Because("release_yanked")
	}

	if !hasTest(release.Tests, key) {
		return module, packages.Release{}, "", errs.NotFound(test).Because("test_not_found")
	}

	if release.ClosureSHA256 == "" {
		return module, packages.Release{}, "", errs.Conflict(release.Address() + " has no pinned closure").Because(
			"closure_unavailable")
	}

	return module, release, key, nil
}

const exactAddressParts = 3

var testKey = regexp.MustCompile(abi.KeyPattern)

// parseTest accepts the public address and the exact interpreter address
// already used by the stand operations.
func parseTest(test string) (version.Module, string, string, error) {
	base, tail, _ := strings.Cut(test, "@")
	parts := strings.Split(tail, "/")

	bad := errs.Invalid("test must be owner/name@version/key or owner/name@vN/key").Because("test_address")
	if len(parts) < 2 || len(parts) > exactAddressParts || !testKey.MatchString(parts[len(parts)-1]) {
		return version.Module{}, "", "", bad
	}

	line, key := parts[0], parts[len(parts)-1]

	var named string
	if len(parts) == exactAddressParts {
		named = parts[1]
		if named == "" {
			return version.Module{}, "", "", bad
		}
	} else if !strings.HasPrefix(line, "v") {
		ver, err := version.Parse(line)
		if err != nil || ver.String() != line {
			return version.Module{}, "", "", bad
		}

		named, line = line, "v"+strconv.Itoa(ver.Major)
	}

	module, err := version.ParseModule(base + "@" + line)
	if err != nil || module.String() != base+"@"+line {
		return version.Module{}, "", "", bad
	}

	if named != "" {
		ver, err := version.Parse(named)
		if err != nil || ver.Major != module.Major || ver.String() != named {
			return version.Module{}, "", "", bad
		}
	}

	return module, named, key, nil
}

// limitsOf is the run's limits: the installation's, bounded by the launch's
// own run timeout when it names one, never past the installation's ceiling.
func (s *Service) limitsOf(req Request) (spec.PackLimits, error) {
	limits, bound := s.cfg.Limits, time.Duration(req.RunTimeout)
	if bound <= 0 {
		return limits, nil
	}

	if bound > s.cfg.MaxRunTimeout {
		return spec.PackLimits{}, errs.Invalid(fmt.Sprintf("run timeout %s is above %s", bound,
			s.cfg.MaxRunTimeout)).Because("run_timeout_too_long", "max", s.cfg.MaxRunTimeout.String())
	}

	limits.RunTimeoutMS = bound.Milliseconds()

	return limits, nil
}

// MintRegistryToken mints a run's registry token — a viewer service token
// of the tenant, named after the run, expiring with the run's own bound
// and a grace — and puts it into the tenant's Graphene secret. The
// preparation and the stand door share it; the token's id is the answer.
func (s *Service) MintRegistryToken(
	ctx context.Context, scope Scope, runID, secret string, bound time.Duration,
) (uuid.UUID, error) {
	expires := time.Now().Add(bound + s.cfg.TokenGrace)

	minted, err := s.tokens.MintRun(ctx, scope.ID, scope.Slug, runID, expires)
	if err != nil {
		return uuid.Nil, err
	}

	if err := s.secrets.SetSecret(s.scope(ctx, scope.Namespace), secret, minted.Secret); err != nil {
		if revokeErr := s.tokens.RevokeRun(ctx, scope.ID, minted.ID); revokeErr != nil {
			return uuid.Nil, errors.Join(err, revokeErr)
		}

		return uuid.Nil, err
	}

	return minted.ID, nil
}

// profile is the named profile, or the tenant's only ready one: several
// ready profiles ask the caller to choose.
func (s *Service) profile(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, id *uuid.UUID,
) (provider.Profile, error) {
	if id != nil {
		return s.profiles.Get(ctx, actor, tenantID, *id)
	}

	profiles, err := s.profiles.List(ctx, actor, tenantID)
	if err != nil {
		return provider.Profile{}, err
	}

	var ready []provider.Profile

	for i := range profiles {
		if profiles[i].Status == provider.StatusReady {
			ready = append(ready, profiles[i])
		}
	}

	switch len(ready) {
	case 1:
		return ready[0], nil
	case 0:
		return provider.Profile{}, errs.Invalid("the tenant has no ready provider profile").Because("profile_required")
	default:
		return provider.Profile{}, errs.Invalid(
			fmt.Sprintf("the tenant has %d ready provider profiles; name one", len(ready)),
		).Because("profile_required", "count", strconv.Itoa(len(ready)))
	}
}

// hasTest tells whether a release exports the test key.
func hasTest(tests []*abi.TestManifest, key string) bool {
	for _, test := range tests {
		if test.Key == key {
			return true
		}
	}

	return false
}

// CheckExternalBindings rejects names which would let a package ask the
// interpreter to deliver an arbitrary namespace secret to an endpoint.
func CheckExternalBindings(binding spec.Binding) error {
	for _, resource := range binding.External {
		if resource.Secret != "" {
			return errs.Forbidden("external resource bindings cannot read namespace secrets").Because(
				"pack_external_secret_forbidden")
		}
	}

	return nil
}

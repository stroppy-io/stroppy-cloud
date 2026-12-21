package packrun

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/token"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// memory doubles of the ports.
type fakeRegistry struct {
	release packages.Release
	err     error
}

func (f *fakeRegistry) ReleaseOf(context.Context, *uuid.UUID, string, string, string) (packages.Release, error) {
	return f.release, f.err
}

func (f *fakeRegistry) LatestRelease(context.Context, *uuid.UUID, version.Module) (packages.Release, error) {
	return f.release, f.err
}

type fakeProfiles struct{ listed []provider.Profile }

func (f *fakeProfiles) Get(_ context.Context, _ auth.Actor, _ uuid.UUID, id uuid.UUID) (provider.Profile, error) {
	for _, p := range f.listed {
		if p.ID == id {
			return p, nil
		}
	}

	return provider.Profile{}, errs.NotFound("provider profile")
}

func (f *fakeProfiles) List(context.Context, auth.Actor, uuid.UUID) ([]provider.Profile, error) {
	return f.listed, nil
}

type fakeSecrets struct {
	values     map[string]string
	namespaces []string
	fail       error
}

func (f *fakeSecrets) SetSecret(ctx context.Context, name, value string) error {
	f.namespaces = append(f.namespaces, namespaceOf(ctx))
	f.values[name] = value

	return f.fail
}

type fakeTokens struct {
	minted  token.Created
	fail    error
	revoked []uuid.UUID
	expires time.Time
}

func (f *fakeTokens) MintRun(_ context.Context, _ uuid.UUID, _, _ string, expires time.Time) (token.Created, error) {
	f.expires = expires

	return f.minted, f.fail
}

func (f *fakeTokens) RevokeRun(_ context.Context, _, tokenID uuid.UUID) error {
	f.revoked = append(f.revoked, tokenID)

	return nil
}

// nsKey is the test's namespace marker in a context.
type nsKey struct{}

func scopeCtx(ctx context.Context, ns string) context.Context {
	return context.WithValue(ctx, nsKey{}, ns)
}

func namespaceOf(ctx context.Context) string {
	ns, _ := ctx.Value(nsKey{}).(string)

	return ns
}

const digest = "sha256:0000000000000000000000000000000000000000000000000000000000000001"

// bundle is what a test of the service starts from.
type bundle struct {
	svc     *Service
	secrets *fakeSecrets
	tokens  *fakeTokens
	scope   Scope
	req     Request
}

// newFixture builds the service on fakes of its ports.
func newFixture(t *testing.T) bundle {
	t.Helper()

	profile := provider.Profile{
		ID: uuid.New(), TenantID: uuid.New(), Name: "prod", Kind: provider.Kind("yandex"), Status: provider.StatusReady,
		Settings:    json.RawMessage(`{"cloud_id":"b1g","folder_id":"b1gfolder","zone":"ru-central1-d","network":{"kind":"create"},"public_ips":false}`),
		SecretNames: []string{"yc-sa-key"},
	}
	release := packages.Release{
		Owner: "acme", Name: "x", Version: "0.1.0", ClosureSHA256: digest,
		Tests: []*abi.TestManifest{{Key: "x"}, {Key: "y"}},
	}
	secrets := &fakeSecrets{values: map[string]string{}}
	tokens := &fakeTokens{minted: token.Created{Token: token.Token{ID: uuid.New(), Role: "viewer"}, Secret: "stc_secret"}}

	cfg := Config{
		PublicURL: "https://cloud.example", MetricsURL: "https://vm.example", TokenGrace: time.Hour,
		Limits: spec.PackLimits{
			RunTimeoutMS: 3_600_000, ProgressIntervalMS: 5_000,
			MaxSteps: 1000, MaxRecords: 10, MaxMachines: 4,
		},
		MaxRunTimeout: 48 * time.Hour,
		Machines:      spec.MachineDefaults{Image: "ubuntu-2404-lts", DiskType: "network-ssd", Zone: "ru-central1-d"},
		Lineup:        spec.DefaultLineup(),
		Calibration:   spec.Calibration{Image: "registry.stroppy.io/stroppy-io/calib:1", Version: "1", ReferenceVCPU: 1500, IntervalMS: 30_000},
	}
	svc := NewService(&cfg, &fakeRegistry{release: release}, &fakeProfiles{listed: []provider.Profile{profile}}, secrets, tokens, scopeCtx)
	scope := Scope{ID: uuid.New(), Slug: "acme", Namespace: "ns-acme"}
	req := Request{Test: "acme/x@v0/0.1.0/x", Inputs: map[string]any{"warehouses": 10}, Keep: 30 * time.Minute}

	return bundle{svc: svc, secrets: secrets, tokens: tokens, scope: scope, req: req}
}

// fixture is newFixture for a test that uses every part of it.
func fixture(t *testing.T) (*Service, *fakeSecrets, *fakeTokens, Scope, Request) {
	t.Helper()

	f := newFixture(t)

	return f.svc, f.secrets, f.tokens, f.scope, f.req
}

func TestPrepare(t *testing.T) {
	t.Parallel()

	svc, secrets, tokens, scope, req := fixture(t)
	before := time.Now()

	got, err := svc.Prepare(context.Background(), auth.Actor{UserID: uuid.New()}, scope, req)
	require.NoError(t, err)

	in := got.Run
	require.Equal(t, got.RunID.String(), in.RunID)
	require.Equal(t, "acme", in.Tenant)
	require.Equal(t, digest, in.Closure.SHA256)
	require.Equal(t, "https://cloud.example", in.Registry.URL)
	require.Equal(t, registryPrefix+in.RunID, in.Registry.TokenSecret)
	require.Equal(t, map[string]any{"warehouses": 10}, in.Inputs)
	require.Equal(t, spec.Duration(30*time.Minute), in.Keep)
	require.Equal(t, spec.ProviderYandex, in.Provider.Kind)
	require.JSONEq(t, `{"cloud_id":"b1g","folder_id":"b1gfolder","zone":"ru-central1-d","network":{"kind":"create"},"public_ips":false}`, string(in.Provider.Settings))
	require.Equal(t, "yc-sa-key", in.Provider.CredentialsSecret)
	require.NotEmpty(t, in.Provider.ProviderConfigName)
	// public_ips false in the settings; the CIDR is the default.
	require.Equal(t, spec.Network{CIDR: "10.130.0.0/24", AllowPublicIPs: false}, in.Network)
	require.Equal(t, map[string]string{"graphene.run": in.RunID, "graphene.namespace": "ns-acme"}, in.Observability.Labels)
	require.Equal(t, "https://vm.example", in.MetricsURL)
	// A run names no collector and carries no credential: its containers
	// send their telemetry to the executor's local intake.
	require.Equal(t, spec.Observability{Labels: map[string]string{"graphene.run": in.RunID, "graphene.namespace": "ns-acme"}}, in.Observability)
	require.Equal(t, svc.cfg.Limits, in.Limits)
	require.Equal(t, svc.cfg.Machines, in.Machines)
	require.Equal(t, spec.DefaultLineup(), in.Lineup)
	require.Equal(t, "1", in.Calibration.Version)
	require.NoError(t, in.Validate())

	// The token expires with the run: its bound plus the grace.
	require.WithinDuration(t, before.Add(time.Hour+time.Hour), tokens.expires, 5*time.Second)

	// The secret holds the token, in the tenant's namespace.
	require.Equal(t, []string{"ns-acme"}, secrets.namespaces)
	require.Equal(t, "stc_secret", secrets.values[in.Registry.TokenSecret])
	require.Equal(t, tokens.minted.ID, got.TokenID)
}

// Refusals name their reason, and nothing is minted for a refused run.
func TestPrepareRefuses(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		mutate func(*fakeRegistry, *fakeProfiles, *Request, Scope)
		code   errs.Code
		reason string
	}{
		"address without a key": {
			func(_ *fakeRegistry, _ *fakeProfiles, req *Request, _ Scope) { req.Test = "acme/x@v0/0.1.0" },
			errs.CodeInvalid, "test_address",
		},
		"address of another shape": {
			func(_ *fakeRegistry, _ *fakeProfiles, req *Request, _ Scope) { req.Test = "acme/x" },
			errs.CodeInvalid, "test_address",
		},
		"unknown release": {
			func(reg *fakeRegistry, _ *fakeProfiles, _ *Request, _ Scope) {
				reg.err = errs.NotFound("acme/x@0.1.0").Because("pack_not_found")
			},
			errs.CodeNotFound, "pack_not_found",
		},
		"yanked release": {
			func(reg *fakeRegistry, _ *fakeProfiles, _ *Request, _ Scope) {
				at := time.Now()
				reg.release.YankedAt, reg.release.YankReason = &at, "broken"
			},
			errs.CodeConflict, "release_yanked",
		},
		"unknown test key": {
			func(_ *fakeRegistry, _ *fakeProfiles, req *Request, _ Scope) { req.Test = "acme/x@v0/0.1.0/nope" },
			errs.CodeNotFound, "test_not_found",
		},
		"release without a digest": {
			func(reg *fakeRegistry, _ *fakeProfiles, _ *Request, _ Scope) { reg.release.ClosureSHA256 = "" },
			errs.CodeConflict, "closure_unavailable",
		},
		"no ready profile": {
			func(_ *fakeRegistry, prof *fakeProfiles, _ *Request, _ Scope) { prof.listed = nil },
			errs.CodeInvalid, "profile_required",
		},
		"several ready profiles": {
			func(_ *fakeRegistry, prof *fakeProfiles, _ *Request, _ Scope) {
				second := prof.listed[0]
				second.ID = uuid.New()
				prof.listed = append(prof.listed, second)
			},
			errs.CodeInvalid, "profile_required",
		},
		"named profile not ready": {
			func(_ *fakeRegistry, prof *fakeProfiles, req *Request, _ Scope) {
				prof.listed[0].Status = provider.Status("verifying")
				id := prof.listed[0].ID
				req.ProfileID = &id
			},
			errs.CodeInvalid, "profile_not_ready",
		},
		"named profile of another tenant": {
			func(_ *fakeRegistry, _ *fakeProfiles, req *Request, _ Scope) {
				id := uuid.New()
				req.ProfileID = &id
			},
			errs.CodeNotFound, "",
		},
		"a run bound above the installation's": {
			func(_ *fakeRegistry, _ *fakeProfiles, req *Request, _ Scope) {
				req.RunTimeout = spec.Duration(49 * time.Hour)
			},
			errs.CodeInvalid, "run_timeout_too_long",
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			svc, secrets, tokens, scope, req := fixture(t)
			reg, prof := svc.registry.(*fakeRegistry), svc.profiles.(*fakeProfiles)
			c.mutate(reg, prof, &req, scope)

			_, err := svc.Prepare(context.Background(), auth.Actor{UserID: uuid.New()}, scope, req)
			require.Error(t, err)

			var de *errs.Error
			require.ErrorAs(t, err, &de)
			require.Equal(t, c.code, de.Code)

			if c.reason != "" {
				require.Equal(t, c.reason, de.Reason)
			}

			require.Empty(t, secrets.values, "no secret for a refused run")
			require.Empty(t, tokens.revoked)
		})
	}
}

// The launch bounds its own run, under the installation's ceiling: the run
// and its token live that long.
func TestPrepareTakesTheLaunchsRunBound(t *testing.T) {
	t.Parallel()

	svc, _, tokens, scope, req := fixture(t)
	req.RunTimeout = spec.Duration(36 * time.Hour)
	before := time.Now()

	got, err := svc.Prepare(context.Background(), auth.Actor{UserID: uuid.New()}, scope, req)
	require.NoError(t, err)
	require.Equal(t, (36 * time.Hour).Milliseconds(), got.Run.Limits.RunTimeoutMS)
	require.WithinDuration(t, before.Add(36*time.Hour+time.Hour), tokens.expires, 5*time.Second)
}

// A secret that cannot be written revokes the token minted for it.
func TestPrepareRevokesWhenTheSecretFails(t *testing.T) {
	t.Parallel()

	svc, secrets, tokens, scope, req := fixture(t)
	secrets.fail = errors.New("graphene down")

	_, err := svc.Prepare(context.Background(), auth.Actor{UserID: uuid.New()}, scope, req)
	require.ErrorIs(t, err, secrets.fail)
	require.Equal(t, []uuid.UUID{tokens.minted.ID}, tokens.revoked)
}

// An enrollment runs with the same settings as every pack run: with a run id
// and a stand operation it is a run the interpreter accepts.
func TestEnrollment(t *testing.T) {
	t.Parallel()

	svc := newFixture(t).svc

	run := svc.Enrollment("acme")
	run.RunID = uuid.NewString()
	run.Registry.TokenSecret = RegistrySecret(run.RunID)
	run.Stand = &spec.StandOp{ID: "lab", Machines: []spec.SSHMachine{{
		Name: "px-1", Address: "10.0.0.5:22", User: "ubuntu", KeySecret: "k", TrustFirstHostKey: true,
	}}}
	require.NoError(t, run.Validate())
	require.Equal(t, "acme", run.Tenant)
	require.Equal(t, int64(5_000), run.Limits.ProgressIntervalMS)
	require.Equal(t, "https://cloud.example", run.Registry.URL)
}

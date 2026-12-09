package stands

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// memory doubles of the ports; cloud and repo count what a caller made them
// do, so a refused mutation is proven to have written nothing.
type memRepo struct {
	stands map[uuid.UUID]Stand
	writes int
	calibs map[uuid.UUID]map[string]spec.Calib
}

func (m *memRepo) Insert(_ context.Context, s Stand) error {
	m.writes++
	if _, taken := m.byName(s.TenantID, s.Name); taken {
		return ErrNameTaken
	}
	m.stands[s.ID] = s
	return nil
}

func (m *memRepo) ByID(_ context.Context, id uuid.UUID) (Stand, error) {
	if s, ok := m.stands[id]; ok {
		return s, nil
	}
	return Stand{}, ErrNotFound
}

func (m *memRepo) byName(tenantID uuid.UUID, name string) (Stand, bool) {
	for _, s := range m.stands {
		if s.TenantID == tenantID && s.Name == name {
			return s, true
		}
	}
	return Stand{}, false
}

func (m *memRepo) ByName(_ context.Context, tenantID uuid.UUID, name string) (Stand, error) {
	if s, ok := m.byName(tenantID, name); ok {
		return s, nil
	}
	return Stand{}, ErrNotFound
}

func (m *memRepo) OfTenant(_ context.Context, tenantID uuid.UUID) ([]Stand, error) {
	var out []Stand
	for _, s := range m.stands {
		if s.TenantID == tenantID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memRepo) Update(_ context.Context, s Stand) error {
	m.writes++
	m.stands[s.ID] = s
	return nil
}

func (m *memRepo) Lease(_ context.Context, id, run uuid.UUID) (bool, error) {
	s := m.stands[id]
	if s.State == StateBusy {
		return false, nil
	}
	m.writes++
	s.State, s.LeasedTo = StateBusy, &run
	m.stands[id] = s
	return true, nil
}

func (m *memRepo) Dirty(_ context.Context, id, run uuid.UUID) error {
	m.writes++
	s := m.stands[id]
	s.State, s.DirtyBy = StateDirty, &run
	m.stands[id] = s
	return nil
}

func (m *memRepo) Release(_ context.Context, id uuid.UUID, forget bool) error {
	m.writes++
	s := m.stands[id]
	s.LeasedTo = nil
	s.State = StateFree
	if s.DirtyBy != nil && !forget {
		s.State = StateDirty
	}
	if forget {
		s.DirtyBy = nil
	}
	m.stands[id] = s
	return nil
}

func (m *memRepo) Delete(_ context.Context, id uuid.UUID) (bool, error) {
	if m.stands[id].State == StateBusy {
		return false, nil
	}
	m.writes++
	delete(m.stands, id)
	return true, nil
}

func (m *memRepo) PutCalib(_ context.Context, id uuid.UUID, machine string, c spec.Calib) error {
	m.writes++
	if m.calibs[id] == nil {
		m.calibs[id] = map[string]spec.Calib{}
	}
	m.calibs[id][machine] = c
	return nil
}

func (m *memRepo) Calibs(_ context.Context, id uuid.UUID) (map[string]spec.Calib, error) {
	out := map[string]spec.Calib{}
	for machine, c := range m.calibs[id] {
		out[machine] = c
	}
	return out, nil
}

type memCloud struct {
	creates, deletes, reads int
	machines                []Machine
}

func (c *memCloud) CreateStand(context.Context, string) error { c.creates++; return nil }
func (c *memCloud) DeleteStand(context.Context, string) error { c.deletes++; return nil }
func (c *memCloud) Machines(context.Context, string) ([]Machine, error) {
	c.reads++
	return c.machines, nil
}

type memLauncher struct {
	runs      []spec.PackRun
	namespace string
}

func (l *memLauncher) Launch(_ context.Context, namespace string, _ uuid.UUID, run *spec.PackRun, _ map[string]string) error {
	l.namespace = namespace
	l.runs = append(l.runs, *run)
	return nil
}

type memPreparer struct {
	asks []string
}

// Enrollment is the settings' input of an enrollment.
func (p *memPreparer) Enrollment(tenant string) spec.PackRun { return enrollmentInput(tenant) }

func (p *memPreparer) Prepare(_ context.Context, _ auth.Actor, _ uuid.UUID, test string, _ map[string]any) (spec.PackRun, error) {
	p.asks = append(p.asks, test)
	return spec.PackRun{
		Tenant: "tenant", Test: test, Closure: spec.ClosureRef{SHA256: "sha256:" + strings.Repeat("0", 64)},
		Registry: spec.Registry{URL: "https://cloud.test", TokenSecret: "t"},
		Machines: spec.MachineDefaults{Image: "ubuntu-2404-lts", DiskType: "network-ssd", Zone: "ru-central1-d"},
		Lineup:   spec.DefaultLineup(),
		Limits:   spec.PackLimits{RunTimeoutMS: 60_000, StepTimeoutFactor: 1.5, ProgressIntervalMS: 1_000, PauseTimeoutMS: 1_000, MaxSteps: 1, MaxRecords: 1, MaxMachines: 8},
	}, nil
}

// memAccess gives each caller its role: a token's role is the token's.
type memAccess struct {
	roles map[uuid.UUID]map[uuid.UUID]string
}

func (a *memAccess) RoleIn(_ context.Context, actor auth.Actor, tenantID uuid.UUID) (string, string, error) {
	if role := a.roles[tenantID][actor.UserID]; role != "" {
		return "tenant", role, nil
	}
	return "tenant", "viewer", nil
}

func (a *memAccess) NamespaceOf(_ context.Context, _ uuid.UUID) (string, error) {
	return "ns-tenant", nil
}

type memAudit struct{ entries []audit.Entry }

func (m *memAudit) Record(_ context.Context, e audit.Entry) error {
	m.entries = append(m.entries, e)
	return nil
}

var (
	tenantID = uuid.New()
	owner    = auth.Actor{UserID: uuid.New()}
	viewer   = auth.Actor{UserID: uuid.New()}
	// runViewer is a run's scoped token: a service token of the tenant with
	// the viewer role.
	runViewer = auth.Actor{TokenID: uuid.New(), TokenTenant: tenantID, TokenRole: "viewer"}
)

// kit is the stands service under its doubles.
type kit struct {
	svc      *Service
	repo     *memRepo
	cloud    *memCloud
	launcher *memLauncher
	preparer *memPreparer
	ops      *Operations
}

// enrollmentInput is the settings' run input of an enrollment.

func enrollmentInput(tenant string) spec.PackRun {
	return spec.PackRun{
		Tenant: tenant, Registry: spec.Registry{URL: "https://cloud.test", TokenSecret: "t"},
		Machines: spec.MachineDefaults{Image: "ubuntu-2404-lts", DiskType: "network-ssd", Zone: "ru-central1-d"},
		Lineup:   spec.DefaultLineup(),
		Limits:   spec.PackLimits{RunTimeoutMS: 60_000, StepTimeoutFactor: 1.5, ProgressIntervalMS: 1_000, PauseTimeoutMS: 1_000, MaxSteps: 1, MaxRecords: 1, MaxMachines: 8},
	}
}

func setup() kit {
	repo := &memRepo{stands: map[uuid.UUID]Stand{}, calibs: map[uuid.UUID]map[string]spec.Calib{}}
	cloud := &memCloud{machines: []Machine{{Name: "pg-1", Labels: map[string]string{"tier": "db"}, Agent: true, IP: "10.0.0.11"}}}
	launcher := &memLauncher{}
	access := &memAccess{roles: map[uuid.UUID]map[uuid.UUID]string{tenantID: {owner.UserID: "owner", viewer.UserID: "viewer"}}}
	preparer := &memPreparer{}
	svc := NewService(repo, repo, cloud, access, &memAudit{})
	ops := NewOperations(repo, access, launcher, preparer)
	return kit{svc: svc, ops: ops, repo: repo, cloud: cloud, launcher: launcher, preparer: preparer}
}

// Every mutation is a member's: a viewer — a person's or a run's scoped
// token — is refused before Graphene or the database is touched, and
// keeps reading.
func TestViewerCannotChangeStands(t *testing.T) {
	t.Parallel()

	for name, actor := range map[string]auth.Actor{"a viewer": viewer, "a run's viewer token": runViewer} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			k := setup()
			stand, err := k.svc.Create(context.Background(), owner, tenantID, Write{Name: "perf-lab"})
			require.NoError(t, err)
			before := k.repo.writes
			cloudBefore := k.cloud.creates + k.cloud.deletes

			forbidden := func(err error) {
				var de *errs.Error
				require.ErrorAs(t, err, &de)
				require.Equal(t, errs.CodeForbidden, de.Code)
				require.Equal(t, "viewers_cannot_change_stands", de.Reason)
			}

			_, err = k.svc.Create(context.Background(), actor, tenantID, Write{Name: "another"})
			forbidden(err)
			_, err = k.svc.Patch(context.Background(), actor, tenantID, stand.ID, Write{Labels: map[string]string{"x": "y"}})
			forbidden(err)
			_, err = k.svc.Release(context.Background(), actor, tenantID, stand.ID, true)
			forbidden(err)
			forbidden(k.svc.Delete(context.Background(), actor, tenantID, stand.ID))
			_, err = k.ops.Enroll(context.Background(), actor, tenantID, stand.ID, []SSHMachine{{Name: "px-1", Address: "10.0.0.5:22", User: "u", KeySecret: "k", TrustFirstHostKey: true}})
			forbidden(err)
			_, err = k.ops.Deploy(context.Background(), actor, tenantID, stand.ID, "acme/x@v0/0.1.0/x", nil)
			forbidden(err)

			require.Equal(t, before, k.repo.writes, "no database write")
			require.Equal(t, cloudBefore, k.cloud.creates+k.cloud.deletes, "no Graphene write")
			require.Empty(t, k.launcher.runs, "no run launched")

			// Reading stays open to a viewer.
			_, _, err = k.svc.Get(context.Background(), actor, tenantID, stand.ID)
			require.NoError(t, err)
			_, err = k.svc.List(context.Background(), actor, tenantID)
			require.NoError(t, err)
		})
	}
}

// A member creates, patches, releases and deletes; the stand's machines
// come from Graphene with the measurements the server keeps.
func TestStandLifecycle(t *testing.T) {
	t.Parallel()

	k := setup()
	ctx := context.Background()

	created, err := k.svc.Create(ctx, owner, tenantID, Write{Name: "perf-lab", Labels: map[string]string{"tier": "db"}})
	require.NoError(t, err)
	require.Equal(t, OriginSSH, created.Origin)
	require.Equal(t, StateFree, created.State)
	require.Equal(t, 1, k.cloud.creates)

	_, err = k.svc.Create(ctx, owner, tenantID, Write{Name: "perf-lab"})
	require.ErrorIs(t, err, ErrNameTaken)
	_, err = k.svc.Create(ctx, owner, tenantID, Write{Name: "Bad Name"})
	require.ErrorIs(t, err, ErrName)

	patched, err := k.svc.Patch(ctx, owner, tenantID, created.ID, Write{Labels: map[string]string{"tier": "proxy"}})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"tier": "proxy"}, patched.Labels)

	stand, machines, err := k.svc.Get(ctx, viewer, tenantID, created.ID)
	require.NoError(t, err)
	require.Equal(t, "perf-lab", stand.Name)
	require.Len(t, machines, 1)
	require.Equal(t, "10.0.0.11", machines[0].IP)

	list, err := k.svc.List(ctx, viewer, tenantID)
	require.NoError(t, err)
	require.Len(t, list, 1)

	require.NoError(t, k.svc.Delete(ctx, owner, tenantID, created.ID))
	require.Equal(t, 1, k.cloud.deletes)
	_, _, err = k.svc.Get(ctx, owner, tenantID, created.ID)
	require.ErrorIs(t, err, ErrNotFound)
	require.Empty(t, k.repo.stands)
}

// A run leases the stand, reads its machines, and at its end releases it:
// arbitrary commands make it dirty, its measurements are kept, and the
// next run finds them. A leased stand refuses another run; release forgets
// the dirt when asked.
func TestStandLease(t *testing.T) {
	t.Parallel()

	k := setup()
	ctx := context.Background()
	stand, err := k.svc.Create(ctx, owner, tenantID, Write{Name: "perf-lab"})
	require.NoError(t, err)

	run := uuid.New()
	brought, calibs, err := k.svc.ForRun(ctx, tenantID, run, "perf-lab")
	require.NoError(t, err)
	require.Equal(t, "perf-lab", brought.ID)
	require.Len(t, brought.Machines, 1)
	require.Empty(t, calibs, "nothing measured yet")

	other := uuid.New()
	_, _, err = k.svc.ForRun(ctx, tenantID, other, "perf-lab")
	require.ErrorIs(t, err, ErrLeased)

	calib := spec.Calib{Version: "1", CPUST: 1500, CPUMT: 12000, MeasuredAt: time.Now()}
	require.NoError(t, k.svc.Finished(ctx, tenantID, "perf-lab", Outcome{Run: run, Calibs: map[string]spec.Calib{"pg-1": calib}}))
	held := k.repo.stands[stand.ID]
	require.Equal(t, StateFree, held.State)
	require.Nil(t, held.LeasedTo)
	require.Equal(t, calib, k.repo.calibs[stand.ID]["pg-1"])

	// The next run finds the measurement and dirties the stand.
	run2 := uuid.New()
	_, calibs, err = k.svc.ForRun(ctx, tenantID, run2, "perf-lab")
	require.NoError(t, err)
	require.Equal(t, "1", calibs["pg-1"].Version)

	require.NoError(t, k.svc.Finished(ctx, tenantID, "perf-lab", Outcome{Run: run2, Dirty: []spec.Dirty{{Machine: "pg-1", Step: "run", Command: "rm -rf /"}}}))
	require.Equal(t, StateDirty, k.repo.stands[stand.ID].State)

	_, err = k.svc.Release(ctx, owner, tenantID, stand.ID, true)
	require.NoError(t, err)
	require.Equal(t, StateFree, k.repo.stands[stand.ID].State)
	require.Nil(t, k.repo.stands[stand.ID].DirtyBy)

	// A leased stand cannot be deleted.
	_, _, leaseErr := k.svc.ForRun(ctx, tenantID, uuid.New(), "perf-lab")
	require.NoError(t, leaseErr)
	require.ErrorIs(t, k.svc.Delete(ctx, owner, tenantID, stand.ID), ErrLeased)
}

// A kept run's stand is made for it or reused by name; its records go to
// that stand, and the lease is the run's.
func TestStandForKeep(t *testing.T) {
	t.Parallel()

	k := setup()
	ctx := context.Background()
	run := uuid.New()

	stand, err := k.svc.ForKeep(ctx, tenantID, run, "tpcc-lab", time.Hour)
	require.NoError(t, err)
	require.Equal(t, OriginKeep, stand.Origin)
	require.Equal(t, StateBusy, stand.State)
	require.Equal(t, run, *stand.FromRun)
	require.NotNil(t, stand.KeepUntil)
	require.Equal(t, 1, k.cloud.creates)

	again, err := k.svc.ForKeep(ctx, tenantID, run, "tpcc-lab", time.Hour)
	require.NoError(t, err)
	require.Equal(t, stand.ID, again.ID)
	require.Equal(t, 1, k.cloud.creates, "no second record")

	_, err = k.svc.ForKeep(ctx, tenantID, uuid.New(), "tpcc-lab", time.Hour)
	require.ErrorIs(t, err, ErrLeased)
}

// Enrolling machines and deploying a test start a run each: the run's
// input carries the stand operation and everything the interpreter needs.
func TestStandOperationsLaunch(t *testing.T) {
	t.Parallel()

	k := setup()
	ctx := context.Background()
	stand, err := k.svc.Create(ctx, owner, tenantID, Write{Name: "perf-lab"})
	require.NoError(t, err)

	runID, err := k.ops.Enroll(ctx, owner, tenantID, stand.ID, []SSHMachine{{Name: "px-1", Address: "10.0.0.5:22", User: "ubuntu", KeySecret: "px-key", HostKey: "ssh-ed25519 AAA"}})
	require.NoError(t, err)
	require.Len(t, k.launcher.runs, 1)
	enroll := k.launcher.runs[0]
	require.Equal(t, runID.String(), enroll.RunID)
	require.Equal(t, "tenant", enroll.Tenant)
	require.Equal(t, "ns-tenant", k.launcher.namespace)
	require.Equal(t, "perf-lab", enroll.Stand.ID)
	require.Len(t, enroll.Stand.Machines, 1)
	require.NoError(t, enroll.Validate())

	_, err = k.ops.Deploy(ctx, owner, tenantID, stand.ID, "acme/x@v0/0.1.0/x", map[string]any{"warehouses": 2})
	require.NoError(t, err)
	require.Len(t, k.launcher.runs, 2)
	deploy := k.launcher.runs[1]
	require.True(t, deploy.Stand.Deploy)
	require.Equal(t, "acme/x@v0/0.1.0/x", deploy.Test)
	require.Equal(t, []string{"acme/x@v0/0.1.0/x"}, k.preparer.asks, "the deployment starts from the prepared run")
	require.Equal(t, "sha256:"+strings.Repeat("0", 64), deploy.Closure.SHA256)
	require.NoError(t, deploy.Validate())

	// Nothing to enroll is refused before a run starts.
	_, err = k.ops.Enroll(ctx, owner, tenantID, stand.ID, nil)
	require.ErrorIs(t, err, spec.ErrStand)
	require.Len(t, k.launcher.runs, 2)

	// A data directory inside the system is refused before a run starts.
	_, err = k.ops.Enroll(ctx, owner, tenantID, stand.ID, []SSHMachine{{Name: "px-2", Address: "10.0.0.6:22", User: "ubuntu", KeySecret: "px-key", TrustFirstHostKey: true, DataDir: "/etc/data"}})
	require.ErrorIs(t, err, spec.ErrMountPoint)
	reason, params := errs.ReasonOf(err)
	require.Equal(t, "stand_data_dir_invalid", reason)
	require.Equal(t, map[string]string{"machine": "px-2", "dir": "/etc/data"}, params)
	require.Len(t, k.launcher.runs, 2)

	// The owner's data directory travels with the enrollment.
	_, err = k.ops.Enroll(ctx, owner, tenantID, stand.ID, []SSHMachine{{Name: "px-2", Address: "10.0.0.6:22", User: "ubuntu", KeySecret: "px-key", TrustFirstHostKey: true, DataDir: "/srv/data"}})
	require.NoError(t, err)
	require.Equal(t, "/srv/data", k.launcher.runs[2].Stand.Machines[0].DataDir)
}

// Another tenant's stand is not found; the names follow the rule.
func TestStandOwnershipAndNames(t *testing.T) {
	t.Parallel()

	k := setup()
	ctx := context.Background()
	stand, err := k.svc.Create(ctx, owner, tenantID, Write{Name: "a"})
	require.NoError(t, err)

	_, _, err = k.svc.Get(ctx, owner, uuid.New(), stand.ID)
	require.ErrorIs(t, err, ErrNotFound)

	cases := map[string]bool{
		"a": true, "tpcc-lab": true, "1ab": true, "-ab": false, "ab-": false, "ab_c": false, "": false,
		strings.Repeat("a", 65): false,
	}
	for name, ok := range cases {
		require.Equal(t, ok, ValidName(name), name)
	}
}

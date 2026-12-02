package token

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
)

type memRepo struct {
	byID    map[uuid.UUID]Stored
	revoked map[uuid.UUID]bool
}

func (m *memRepo) Insert(_ context.Context, t Token, secretHash []byte) error {
	m.byID[t.ID] = Stored{Token: t, SecretHash: secretHash}
	return nil
}

func (m *memRepo) ByPrefix(_ context.Context, prefix string) (Stored, error) {
	for _, s := range m.byID {
		if s.Prefix == prefix && !m.revoked[s.ID] {
			return s, nil
		}
	}
	return Stored{}, errs.NotFound("token")
}
func (m *memRepo) OfOwner(context.Context, uuid.UUID) ([]Token, error) { return nil, nil }
func (m *memRepo) ServiceOfTenant(context.Context, uuid.UUID) ([]Token, error) {
	return nil, nil
}

func (m *memRepo) Revoke(_ context.Context, id uuid.UUID, _, _ *uuid.UUID) (bool, error) {
	if _, ok := m.byID[id]; !ok || m.revoked[id] {
		return false, nil
	}
	m.revoked[id] = true
	return true, nil
}
func (m *memRepo) RevokeOfMember(context.Context, uuid.UUID, uuid.UUID) error { return nil }
func (m *memRepo) Touch(context.Context, uuid.UUID) error                     { return nil }
func (m *memRepo) CIList(context.Context) ([]Token, error) {
	var out []Token
	for _, s := range m.byID {
		if s.Kind == KindCI && !m.revoked[s.ID] {
			out = append(out, s.Token)
		}
	}
	return out, nil
}

func (m *memRepo) RevokeCI(_ context.Context, id uuid.UUID) (bool, error) {
	s, ok := m.byID[id]
	if !ok || s.Kind != KindCI || m.revoked[id] {
		return false, nil
	}
	m.revoked[id] = true
	return true, nil
}

type (
	memAccess struct{}
	memAdmin  struct{ admins map[uuid.UUID]bool }
)

func (memAccess) RoleIn(context.Context, auth.Actor, uuid.UUID) (string, string, error) {
	return "acme", "admin", nil
}

func (a memAdmin) IsAdmin(_ context.Context, actor auth.Actor) bool {
	return a.admins[actor.UserID]
}

var _ Repository = (*memRepo)(nil)

// newService builds the service with root as the platform admin when
// root is set.
func newService(root uuid.UUID) (*Service, *memRepo) {
	repo := &memRepo{byID: map[uuid.UUID]Stored{}, revoked: map[uuid.UUID]bool{}}
	admins := map[uuid.UUID]bool{}
	if root != uuid.Nil {
		admins[root] = true
	}
	return NewService(repo, memAccess{}, audit.NewService(&memAudit{}, nil), memAdmin{admins: admins}), repo
}

type memAudit struct{}

func (m *memAudit) Insert(context.Context, audit.Entry) error { return nil }
func (m *memAudit) OfTenant(context.Context, audit.Query) ([]audit.Entry, error) {
	return nil, nil
}

var _ audit.Repository = (*memAudit)(nil)

func TestCIToken(t *testing.T) {
	t.Parallel()
	root := auth.Actor{UserID: uuid.New()}
	svc, repo := newService(root.UserID)
	// Non-admins (and tokens) cannot mint; the admin's token verifies with
	// the ci role, no tenant, its name.
	_, err := svc.CreateCI(context.Background(), auth.Actor{UserID: uuid.New()}, "ci", nil)
	require.ErrorAs(t, err, new(*errs.Error))
	_, err = svc.CreateCI(context.Background(), root, "", nil)
	require.Error(t, err)
	created, err := svc.CreateCI(context.Background(), root, "github-actions", nil)
	require.NoError(t, err)
	require.True(t, IsWire(created.Secret))
	require.Equal(t, KindCI, created.Kind)
	require.Equal(t, RoleCI, created.Role)
	actor, err := svc.Verify(context.Background(), created.Secret)
	require.NoError(t, err)
	require.True(t, IsCI(actor))
	require.Equal(t, uuid.Nil, actor.TokenTenant)
	require.Equal(t, "github-actions", actor.TokenName)
	// A CI token cannot mint tokens.
	_, err = svc.CreateCI(context.Background(), actor, "another", nil)
	require.ErrorAs(t, err, new(*errs.Error))
	list, err := svc.CIList(context.Background(), root)
	require.NoError(t, err)
	require.Len(t, list, 1)
	_, err = svc.CIList(context.Background(), auth.Actor{UserID: uuid.New()})
	require.ErrorAs(t, err, new(*errs.Error))
	// Revoked: gone from the list, refused at verification, second revoke not found.
	require.NoError(t, svc.RevokeCI(context.Background(), root, created.ID))
	_, err = svc.Verify(context.Background(), created.Secret)
	require.ErrorAs(t, err, new(*errs.Error))
	list, err = svc.CIList(context.Background(), root)
	require.NoError(t, err)
	require.Empty(t, list)
	require.ErrorAs(t, svc.RevokeCI(context.Background(), root, created.ID), new(*errs.Error))
	require.Len(t, repo.byID, 1)
}

func TestCITokenExpiry(t *testing.T) {
	t.Parallel()
	root := auth.Actor{UserID: uuid.New()}
	svc, _ := newService(root.UserID)
	past := time.Now().Add(-time.Hour)
	_, err := svc.CreateCI(context.Background(), root, "old", &past)
	require.Error(t, err)
}

// A token without a tenant is refused unless it is a CI token: defense in
// depth behind the query's live-tenant filter and the table's constraint.
func TestVerifyRefusesTenantlessNonCI(t *testing.T) {
	t.Parallel()
	root := auth.Actor{UserID: uuid.New()}
	svc, repo := newService(root.UserID)

	created, err := svc.CreateCI(context.Background(), root, "ci", nil)
	require.NoError(t, err)
	ciActor, err := svc.Verify(context.Background(), created.Secret)
	require.NoError(t, err)
	require.True(t, IsCI(ciActor))

	stray := Stored{Token: Token{ID: uuid.New(), Kind: "personal", Name: "stray", Prefix: "stray000", Role: "owner"}, SecretHash: hash("stray-secret")}
	repo.byID[stray.ID] = stray

	_, err = svc.Verify(context.Background(), wirePrefix+stray.Prefix+"_stray-secret")
	require.ErrorContains(t, err, "token not recognized")
}

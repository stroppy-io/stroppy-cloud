//go:build integration

package application

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"

	"github.com/stretchr/testify/require"
)

/*
CI TOKEN: the shared package scope's key. Minted by the platform admin,
it publishes and yanks in stroppy/* and has no other right: tenant doors,
other admin endpoints and tenant reads refuse it; revoked, it stops
authenticating at once. The audit trail names the token.
*/

func TestIntegrationCIToken(t *testing.T) {
	e := e2eServer(t)
	owner := e.person("root@example.com", "Root")
	ten := e.tenant(owner, "Roots")
	e.member(ten, owner, "admin")
	adminTok := e.token(owner, ten)

	// Only the platform admin mints or lists CI tokens, and only as the
	// person: a token never mints a token.
	e.problem(e.req("POST", "/api/v1/admin/ci-tokens", map[string]any{"name": "ci"}, "stc_bogus_bogus"), 401, "unauthenticated")
	e.problem(e.req("POST", "/api/v1/admin/ci-tokens", map[string]any{"name": "ci"}, adminTok), 403, "forbidden")
	minted, err := e.app.services.Tokens.CreateCI(auth.WithActor(context.Background(), owner), owner, "github-actions", nil)
	require.NoError(t, err)
	var created struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Secret string `json:"secret"`
		Prefix string `json:"prefix"`
	}
	e.want(e.req("GET", "/api/v1/admin/ci-tokens", nil, adminTok), 200, &struct {
		Data []json.RawMessage `json:"data"`
	}{})
	require.Equal(t, "github-actions", minted.Name)
	require.Len(t, minted.Secret, 4+8+1+32)
	created.Secret = minted.Secret
	created.ID = minted.ID.String()
	ciTok := created.Secret

	// The CI token publishes its own package into the shared area (the
	// admin door) and yanks it there; the audit trail names the token.
	var res packRelease
	e.want(e.req("POST", "/api/v1/admin/packs:publish", publishBody(t, "stroppy/ci-check", ciFiles()), ciTok), 200, &res)
	require.True(t, res.OK, "%+v", res)
	require.Equal(t, "stroppy/ci-check@0.1.0", res.Address)

	e.want(e.req("POST", "/api/v1/admin/packs/stroppy/ci-check/0.1.0:yank", map[string]any{"reason": "ci check"}, ciTok), 200, &res)
	require.True(t, res.Yanked)
	var audit struct {
		Data []struct {
			Action string `json:"action"`
			Actor  struct {
				Kind        string `json:"kind"`
				DisplayName string `json:"display_name"`
			} `json:"actor"`
		} `json:"data"`
	}
	e.want(e.req("GET", "/api/v1/admin/audit?action=pack.publish", nil, adminTok), 200, &audit)
	named := false
	for _, entry := range audit.Data {
		if entry.Actor.Kind == "token" && entry.Actor.DisplayName == "github-actions" {
			named = true
		}
	}
	require.True(t, named, "%+v", audit.Data)

	// No other right: the admin listing and CI token management refuse it
	// (403); a tenant door resolves the caller's tenant first, and a CI
	// token belongs to none (404).
	e.problem(e.req("GET", "/api/v1/admin/packs", nil, ciTok), 403, "forbidden")
	e.problem(e.req("GET", "/api/v1/admin/ci-tokens", nil, ciTok), 403, "forbidden")
	e.problem(e.req("POST", "/api/v1/admin/ci-tokens", map[string]any{"name": "x"}, ciTok), 403, "forbidden")
	e.problem(e.req("POST", "/api/v1/t/"+ten.Slug+"/packs:publish", publishBody(t, "roots/x", xFiles()), ciTok), 404, "not_found")
	e.problem(e.req("GET", "/api/v1/t/"+ten.Slug+"/packs", nil, ciTok), 404, "not_found")
	// /me resolves the profile behind the caller: a CI token has none.
	e.problem(e.req("GET", "/api/v1/me", nil, ciTok), 404, "not_found")

	// Revoked: refused everywhere, gone from the list.
	e.want(e.req("POST", "/api/v1/admin/ci-tokens/"+created.ID+":revoke", nil, adminTok), 204, nil)
	e.problem(e.req("POST", "/api/v1/admin/packs:publish", publishBody(t, "stroppy/ci-check", ciFiles()), ciTok), 401, "unauthenticated")
	var list packList
	e.want(e.req("GET", "/api/v1/admin/ci-tokens", nil, adminTok), 200, &list)
	require.Empty(t, list.Data)
}

// ciFiles is the CI token's own fixture: a self-contained shared package
// (no dependency on stroppy/std), so the test shares nothing with the
// others.
func ciFiles() map[string][]byte {
	return map[string][]byte{
		"pack.star": []byte(`pack(name = "stroppy/ci-check", version = "0.1.0", abi = 1, exports = ["ci.star"], locales = "locales")`),
		"ci.star": []byte(`
tps = measure("tps", unit = "reqps", better = "higher")
def stand(i, env):
    return [role("db", count = 1)]
def run(ctx, i, st):
    ctx.record({tps: 1})
ci = test("ci", inputs = [], stand = stand, measures = [tps], run = run)
`),
		"locales/en.json": []byte(`{"tests.ci":"CI check","measures.tps":"TPS","roles.db":"DB"}`),
		"locales/ru.json": []byte(`{"tests.ci":"Проверка CI","measures.tps":"TPS","roles.db":"БД"}`),
	}
}

var _ = base64.StdEncoding

/*
FAIL-CLOSED TOKENS: a tenant token is verified only while its tenant is
live (a deleted tenant refuses it), and the table forbids the two malformed
rows: a CI token with a tenant, a tenant token without one.
*/
func TestIntegrationTenantTokenFailsClosed(t *testing.T) {
	ctx := context.Background()
	e := e2eServer(t)
	owner := e.person("closed@example.com", "Closed")
	ten := e.tenant(owner, "Closed")
	e.member(ten, owner, "admin")
	tok := e.token(owner, ten)

	e.want(e.req("GET", "/api/v1/t/"+ten.Slug+"/packs", nil, tok), 200, &packList{})

	_, err := testDB.TxDB.Exec(ctx, "UPDATE tenants SET deleted_at = now() WHERE id = $1", ten.ID)
	require.NoError(t, err)
	e.problem(e.req("GET", "/api/v1/t/"+ten.Slug+"/packs", nil, tok), 401, "unauthenticated")

	// The constraint: a CI token cannot carry a tenant, a tenant token cannot lack one.
	_, err = testDB.TxDB.Exec(ctx,
		"INSERT INTO api_tokens (id, kind, name, prefix, secret_hash, tenant_id, role) VALUES ($1, 'ci', 'bad', $2, $3, $4, 'member')",
		uuid.New(), "badci000", []byte{1}, ten.ID)
	require.Error(t, err)
	_, err = testDB.TxDB.Exec(ctx,
		"INSERT INTO api_tokens (id, kind, name, prefix, secret_hash, role) VALUES ($1, 'personal', 'bad', $2, $3, 'member')",
		uuid.New(), "badno000", []byte{1})
	require.Error(t, err)
}

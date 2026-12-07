//go:build integration

package application

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// standWire is a stand as the door sends it.
type standWire struct {
	ID       uuid.UUID         `json:"id"`
	Name     string            `json:"name"`
	Origin   string            `json:"origin"`
	State    string            `json:"state"`
	Labels   map[string]string `json:"labels"`
	Machines []map[string]any  `json:"machines"`
	LeasedTo *uuid.UUID        `json:"leased_to"`
	DirtyBy  *uuid.UUID        `json:"dirty_by"`
}

func postJSON(t *testing.T, e *e2e, path, token string, body any) resp {
	t.Helper()

	return e.req(http.MethodPost, path, body, token)
}

// The stand door: a member creates, reads, patches, releases and deletes
// a stand; a viewer — a person's token or a run's scoped token — is
// refused by the public door before anything is written, and still reads.
func TestIntegrationStands(t *testing.T) {
	e := e2eServer(t)
	owner := e.person("dev-stands.test", "Dev Stands")
	ten := e.tenant(owner, "Stands")
	slug := ten.Slug
	member := e.token(owner, ten)

	viewerPerson := e.person("viewer@stands.test", "Viewer")
	e.member(ten, viewerPerson, "viewer")
	viewer := e.token(viewerPerson, ten)
	runToken, err := e.app.services.Tokens.MintRun(t.Context(), ten.ID, slug, uuid.NewString(), time.Now().Add(time.Hour))
	require.NoError(t, err)

	// A viewer cannot create: the door answers forbidden, and the tenant
	// has no stand afterwards.
	for name, token := range map[string]string{"a viewer": viewer, "a run's viewer token": runToken.Secret} {
		res := postJSON(t, e, "/api/v1/t/"+slug+"/stands", token, map[string]any{"name": "nope-lab"})
		e.problem(res, http.StatusForbidden, "forbidden", "viewers_cannot_change_stands")
		_ = name
	}

	var empty struct {
		Data []standWire `json:"data"`
	}
	e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/stands", nil, viewer), http.StatusOK, &empty)
	require.Empty(t, empty.Data, "a refused create wrote nothing")

	// A member creates; the stand is free and empty until machines join.
	var stand standWire
	e.want(postJSON(t, e, "/api/v1/t/"+slug+"/stands", member, map[string]any{"name": "perf-lab", "labels": map[string]string{"tier": "db"}}),
		http.StatusCreated, &stand)
	require.Equal(t, "perf-lab", stand.Name)
	require.Equal(t, "ssh", stand.Origin)
	require.Equal(t, "free", stand.State)
	require.Equal(t, map[string]string{"tier": "db"}, stand.Labels)

	e.problem(postJSON(t, e, "/api/v1/t/"+slug+"/stands", member, map[string]any{"name": "perf-lab"}), http.StatusConflict, "conflict", "stand_name_taken")
	e.problem(postJSON(t, e, "/api/v1/t/"+slug+"/stands", member, map[string]any{"name": "Bad Name"}), http.StatusUnprocessableEntity, "invalid", "stand_name_invalid")

	// Reading is open to a viewer; a patch is not.
	var got standWire
	e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/stands/"+stand.ID.String(), nil, viewer), http.StatusOK, &got)
	require.Equal(t, stand.ID, got.ID)

	var page struct {
		Data []standWire `json:"data"`
	}
	e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/stands", nil, viewer), http.StatusOK, &page)
	require.Len(t, page.Data, 1)

	patch := func(token string, body map[string]any) resp {
		return e.req(http.MethodPatch, "/api/v1/t/"+slug+"/stands/"+stand.ID.String(), body, token)
	}
	e.problem(patch(viewer, map[string]any{"labels": map[string]string{"x": "y"}}), http.StatusForbidden, "forbidden", "viewers_cannot_change_stands")
	e.want(patch(member, map[string]any{"labels": map[string]string{"tier": "proxy"}}), http.StatusOK, &got)
	require.Equal(t, map[string]string{"tier": "proxy"}, got.Labels)

	// A stand is never renamed: Graphene's stand id is its name.
	e.problem(patch(member, map[string]any{"name": "other"}), http.StatusUnprocessableEntity, "invalid", "stand_rename_refused")

	// Release is a member's too; with forget it leaves a free stand.
	e.problem(postJSON(t, e, "/api/v1/t/"+slug+"/stands/"+stand.ID.String()+":release", viewer, map[string]any{"forget": true}),
		http.StatusForbidden, "forbidden", "viewers_cannot_change_stands")
	e.want(postJSON(t, e, "/api/v1/t/"+slug+"/stands/"+stand.ID.String()+":release", member, map[string]any{"forget": true}), http.StatusOK, &got)
	require.Equal(t, "free", got.State)

	// Deploy: a viewer is refused; a member's deploy starts a run (the
	// test is unknown, so the preparation refuses — nothing is launched).
	e.problem(postJSON(t, e, "/api/v1/t/"+slug+"/stands/"+stand.ID.String()+":deploy", viewer,
		map[string]any{"test": "acme/x@v0/0.1.0/x"}), http.StatusForbidden, "forbidden", "viewers_cannot_change_stands")
	e.problem(postJSON(t, e, "/api/v1/t/"+slug+"/stands/"+stand.ID.String()+":deploy", member,
		map[string]any{"test": "acme/x@v0/0.1.0/x"}), http.StatusNotFound, "not_found", "pack_not_found")

	// Machines over ssh need the key's secret and a trust rule.
	e.problem(postJSON(t, e, "/api/v1/t/"+slug+"/stands/"+stand.ID.String()+"/machines", member,
		map[string]any{"machines": []map[string]any{{"name": "px-1", "address": "10.0.0.5:22", "user": "ubuntu", "key_secret": "px-key"}}}),
		http.StatusUnprocessableEntity, "invalid", "stand_op_invalid")

	// Delete is a member's; afterwards the stand is gone.
	e.problem(e.req(http.MethodDelete, "/api/v1/t/"+slug+"/stands/"+stand.ID.String(), nil, viewer),
		http.StatusForbidden, "forbidden", "viewers_cannot_change_stands")
	res := e.req(http.MethodDelete, "/api/v1/t/"+slug+"/stands/"+stand.ID.String(), nil, member)
	require.Equal(t, http.StatusNoContent, res.Status, string(res.Body))
	e.problem(e.req(http.MethodGet, "/api/v1/t/"+slug+"/stands/"+stand.ID.String(), nil, member), http.StatusNotFound, "not_found", "stand_not_found")
}

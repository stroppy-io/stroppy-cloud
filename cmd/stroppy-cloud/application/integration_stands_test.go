//go:build integration

package application

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/graphene-ci/pipeline/pkg/pipelinetest"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// standWire is a stand as the door sends it.
type standWire struct {
	ID       uuid.UUID         `json:"id"`
	Name     string            `json:"name"`
	Origin   string            `json:"origin"`
	State    string            `json:"state"`
	Labels   map[string]string `json:"labels"`
	Machines *[]map[string]any `json:"machines"`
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
	// The listing does not ask Graphene for machines, so it names none; one
	// stand's answer does, and an empty stand is an empty list.
	require.Nil(t, page.Data[0].Machines)

	var one standWire
	e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/stands/"+page.Data[0].ID.String(), nil, viewer), http.StatusOK, &one)
	require.NotNil(t, one.Machines)
	require.Empty(t, *one.Machines)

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

	// A data directory inside the system is refused by name.
	e.problem(postJSON(t, e, "/api/v1/t/"+slug+"/stands/"+stand.ID.String()+"/machines", member,
		map[string]any{"machines": []map[string]any{{"name": "px-1", "address": "10.0.0.5:22", "user": "ubuntu", "key_secret": "px-key", "trust_first_host_key": true, "data_dir": "/etc/x"}}}),
		http.StatusUnprocessableEntity, "invalid", "stand_data_dir_invalid")

	// Delete is a member's; afterwards the stand is gone.
	e.problem(e.req(http.MethodDelete, "/api/v1/t/"+slug+"/stands/"+stand.ID.String(), nil, viewer),
		http.StatusForbidden, "forbidden", "viewers_cannot_change_stands")
	res := e.req(http.MethodDelete, "/api/v1/t/"+slug+"/stands/"+stand.ID.String(), nil, member)
	require.Equal(t, http.StatusNoContent, res.Status, string(res.Body))
	e.problem(e.req(http.MethodGet, "/api/v1/t/"+slug+"/stands/"+stand.ID.String(), nil, member), http.StatusNotFound, "not_found", "stand_not_found")

	// A valid enrollment is an ordinary run of the tenant: it is listed with
	// its stand operation and no package, holds the stand while it runs and
	// frees it when it ends.
	e.graphene.packImage = "registry.test/interpreter:published"

	var lab standWire
	e.want(postJSON(t, e, "/api/v1/t/"+slug+"/stands", member, map[string]any{"name": "ssh-lab"}), http.StatusCreated, &lab)

	var enrolled struct {
		RunID string `json:"run_id"`
	}
	e.want(postJSON(t, e, "/api/v1/t/"+slug+"/stands/"+lab.ID.String()+"/machines", member,
		map[string]any{"machines": []map[string]any{{"name": "px-1", "address": "10.0.0.5:22", "user": "ubuntu", "key_secret": "px-key", "trust_first_host_key": true, "data_dir": "/srv/stroppy"}}}),
		http.StatusAccepted, &enrolled)

	var enrollRun struct {
		Status  string          `json:"status"`
		Pack    json.RawMessage `json:"pack"`
		StandOp struct {
			Stand    string   `json:"stand"`
			Kind     string   `json:"kind"`
			Machines []string `json:"machines"`
		} `json:"stand_op"`
	}
	e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/runs/"+enrolled.RunID, nil, member), http.StatusOK, &enrollRun)
	require.Equal(t, "ssh-lab", enrollRun.StandOp.Stand)
	require.Equal(t, "enroll", enrollRun.StandOp.Kind)
	require.Equal(t, []string{"px-1"}, enrollRun.StandOp.Machines)
	require.Empty(t, enrollRun.Pack, "an enrollment pins no test")

	status := finishRunWithin(t, e, "/api/v1/t/"+slug, member, enrolled.RunID, 30*time.Second).Status
	require.Equal(t, "completed", status, "the enrollment run ends")

	e.want(e.req(http.MethodGet, "/api/v1/t/"+slug+"/stands/"+lab.ID.String(), nil, member), http.StatusOK, &got)
	require.Equal(t, "free", got.State, "the ended enrollment frees the stand")
}

// seedMatrixOnStand provides an enrolled agent record without opening an SSH
// connection, and checks a matrix of a preset whose role runs on it and of
// one that orders its machines: the stand's role previews as it is, the
// machine axis gives every ordered role each machine in turn.
func seedMatrixOnStand(t *testing.T, e *e2e, slug, token, profile, test, role string) {
	t.Helper()

	const stand = "matrix-lab"
	base := "/api/v1/t/" + slug
	e.want(e.req(http.MethodPost, base+"/stands", map[string]string{"name": stand}, token), http.StatusCreated, nil)

	now := time.Now()
	e.graphene.mu.Lock()
	e.graphene.runs[slug+"/matrix-lab-fixture"] = &doorRun{
		namespace: "t-" + slug, wall0: now, hold: -1,
		rec: &simRecord{Start: now, Resources: []simResource{{
			Resource: pipelinetest.Resource{
				Ref: "agent/matrix-lab-agent", Owner: "stand/matrix-lab",
				State: []byte(`{"agentConnected":true,"addresses":["192.0.2.1:42"],"facts":{"cpus":1}}`),
			},
			Origin: "stand/matrix-lab", Transferred: -1, Deleted: -1,
		}}},
	}
	e.graphene.mu.Unlock()

	var preset, ordered, matrix struct{ ID uuid.UUID }
	e.want(e.req(http.MethodPost, base+"/presets", map[string]any{
		"name": "Borrowed CPU fixture", "test": test, "provider_profile_id": profile,
		"bind": map[string]any{"stands": map[string]any{
			role: map[string]any{"stand": stand, "machines": []string{"matrix-lab-agent"}},
		}},
	}, token), http.StatusCreated, &preset)
	e.want(e.req(http.MethodPost, base+"/presets", map[string]any{
		"name": "Ordered machine fixture", "test": test, "provider_profile_id": profile,
		"bind": map[string]any{"machines": map[string]any{role: map[string]any{"vcpu": 2, "ram_gb": 8}}},
	}, token), http.StatusCreated, &ordered)
	e.want(e.req(http.MethodPost, base+"/matrices", map[string]any{
		"name": "Borrowed CPU fixture", "presets": []uuid.UUID{preset.ID, ordered.ID},
		"axes": []map[string]any{{"machine": true, "values": []map[string]any{
			{"vcpu": 4, "ram_gb": 16}, {"vcpu": 8, "ram_gb": 32, "platform": "standard-v3"},
		}}},
	}, token), http.StatusCreated, &matrix)

	var preview oas.PreviewMatrixOK
	e.want(e.req(http.MethodPost, base+"/matrices/"+matrix.ID.String()+":preview", nil, token), http.StatusOK, &preview)
	require.Len(t, preview.Cells, 4)

	for _, cell := range preview.Cells {
		require.False(t, cell.Refusal.IsSet(), "%+v", cell)
	}

	machine, ok := preview.Cells[3].Machine.Get()
	require.True(t, ok)
	require.Equal(t, 8, machine.Vcpu)
	require.Equal(t, "standard-v3", machine.Platform.Or(""))
}

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/shell"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/tenant"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// Streams is the WebSocket source over the same mappers the REST
// endpoints use: run.overview/{id}, run.events/{id}, suite_run/{id},
// tenant.runs/{slug}, run.logs/{id}, run.metrics/{id}, and the terminal
// agent.pty/{run}/{machine}.
type Streams struct{ h *Handler }

// NewStreams builds the source.
func NewStreams(h *Handler) *Streams { return &Streams{h: h} }

// IsEvents reports the cursor-based topics.
func (s *Streams) IsEvents(topic string) bool {
	return strings.HasPrefix(topic, "run.events/") || strings.HasPrefix(topic, "run.logs/")
}

func splitTopic(topic string) (kind, arg string, err error) {
	kind, arg, ok := strings.Cut(topic, "/")
	if !ok || arg == "" {
		return "", "", errs.Invalid("topic must be <kind>/<id>").Because("topic_must_be_kind_id")
	}
	if i := strings.IndexByte(arg, '?'); i >= 0 {
		arg = arg[:i]
	}
	return kind, arg, nil
}

// IsShell reports the terminal topic.
func (s *Streams) IsShell(topic string) bool { return strings.HasPrefix(topic, "agent.pty/") }

// OpenShell opens a terminal on agent.pty/{run}/{machine}: a member or
// above of the run's tenant (viewers read, they do not operate machines).
func (s *Streams) OpenShell(ctx context.Context, actor auth.Actor, topic string, cols, rows uint32) (shell.Session, error) {
	r, machine, err := s.shellTarget(ctx, actor, topic)
	if err != nil {
		return shell.Session{}, err
	}
	if s.h.deps.Shell == nil {
		return shell.Session{}, errs.New(errs.CodeUnavailable, "machine shells are not connected").Because("pty_streams_are_not_connected_yet")
	}
	return s.h.deps.Shell.Open(ctx, r, machine, cols, rows)
}

// MayShell answers whether the actor may still hold the terminal: the
// role and the stand, checked again while it is open.
func (s *Streams) MayShell(ctx context.Context, actor auth.Actor, topic string) error {
	r, _, err := s.shellTarget(ctx, actor, topic)
	if err != nil {
		return err
	}
	if r.Status.Terminal() && !r.StandKept {
		return errs.Conflict("the run's machines are gone").Because("shell_stand_gone")
	}
	return nil
}

// shellTarget resolves agent.pty/{run}/{machine} for a member or above.
func (s *Streams) shellTarget(ctx context.Context, actor auth.Actor, topic string) (run.Run, string, error) {
	_, arg, err := splitTopic(topic)
	if err != nil {
		return run.Run{}, "", err
	}
	runID, machine, ok := strings.Cut(arg, "/")
	if !ok || machine == "" {
		return run.Run{}, "", errs.Invalid("topic must be agent.pty/<run>/<machine>").Because("topic_must_be_kind_id")
	}
	r, err := s.runOf(ctx, actor, runID)
	if err != nil {
		return run.Run{}, "", err
	}
	_, role, err := s.h.deps.Tenants.RoleIn(ctx, actor, r.TenantID)
	if err != nil {
		return run.Run{}, "", errs.NotFound("run")
	}
	if !tenant.Role(role).AtLeast(tenant.RoleMember) {
		return run.Run{}, "", errs.Forbidden("requires role member").Because("requires_role", "role", string(tenant.RoleMember))
	}
	return r, machine, nil
}

// runOf resolves a run the actor may read (its tenant membership).
func (s *Streams) runOf(ctx context.Context, actor auth.Actor, id string) (run.Run, error) {
	rid, err := uuid.Parse(id)
	if err != nil {
		return run.Run{}, errs.Invalid("run id is not a uuid").Because("run_id_is_not_a_uuid")
	}
	r, err := s.h.deps.Runs.Peek(ctx, rid)
	if err != nil {
		return run.Run{}, err
	}
	if _, _, err := s.h.deps.Tenants.RoleIn(ctx, actor, r.TenantID); err != nil {
		return run.Run{}, errs.NotFound("run")
	}
	return r, nil
}

// Snapshot answers a state topic; UserRefs in the payload are filled the
// same way the REST middleware fills them.
func (s *Streams) Snapshot(ctx context.Context, actor auth.Actor, topic string) (payload any, version string, err error) {
	payload, version, err = s.snapshot(ctx, actor, topic)
	if err != nil {
		return nil, "", err
	}
	return s.h.fillUsers(auth.WithActor(ctx, actor), payload), version, nil
}

func (s *Streams) snapshot(ctx context.Context, actor auth.Actor, topic string) (payload any, version string, err error) {
	kind, arg, err := splitTopic(topic)
	if err != nil {
		return nil, "", err
	}
	switch kind {
	case "run.overview":
		r, err := s.runOf(ctx, actor, arg)
		if err != nil {
			return nil, "", err
		}
		live := s.h.live(r.ID)
		one := []run.Run{r}
		s.h.staged(ctx, one)
		st := one[0].Stage
		return overviewOf(one[0], live), fmt.Sprintf("%d/%s/%s/%t/%s/%s/%s", r.LastEventID, r.Status, r.UpdatedAt.Format("20060102150405.000"), live, st.Kind, st.Step, progressVersion(r)), nil
	case "run":
		r, err := s.runOf(ctx, actor, arg)
		if err != nil {
			return nil, "", err
		}
		// The stage is read-time (stroppy's log), not stored: it versions the
		// payload too, so a step change reaches subscribers.
		one := []run.Run{r}
		s.h.staged(ctx, one)
		st := one[0].Stage
		return s.h.runOf(one[0], nil), fmt.Sprintf("%s/%s/%s/%s", r.UpdatedAt.Format("20060102150405.000"), st.Kind, st.Step, progressVersion(r)), nil
	case "suite_run":
		id, err := uuid.Parse(arg)
		if err != nil {
			return nil, "", errs.Invalid("suite run id is not a uuid").Because("suite_run_id_is_not_a_uuid")
		}
		sr, err := s.h.deps.Suites.Peek(ctx, id)
		if err != nil {
			return nil, "", err
		}
		if _, _, err := s.h.deps.Tenants.RoleIn(ctx, actor, sr.TenantID); err != nil {
			return nil, "", errs.NotFound("suite run")
		}
		view := s.h.suiteRunOf(sr)
		raw, _ := json.Marshal(view) //nolint:errcheck // struct
		return view, strconv.Itoa(len(raw)) + "/" + string(sr.Status) + "/" + fmt.Sprint(view.Progress), nil
	case "tenant.runs":
		t, err := s.h.deps.Tenants.Get(ctx, actor, arg)
		if err != nil {
			return nil, "", err
		}
		list, err := s.h.deps.Runs.List(ctx, actor, t.ID, run.ListQuery{Statuses: []string{"pending", "running", "cancelling"}, Sort: "created_at", Desc: true, Limit: 100})
		if err != nil {
			return nil, "", err
		}
		out := make([]any, 0, len(list))
		version := strings.Builder{}
		for _, r := range list {
			out = append(out, s.h.runOf(r, nil))
			version.WriteString(r.ID.String()[:8] + ":" + string(r.Status) + ":" + string(r.Phase) + ";")
		}
		return map[string]any{"data": out}, version.String(), nil
	case "run.metrics":
		r, err := s.runOf(ctx, actor, arg)
		if err != nil {
			return nil, "", err
		}
		series, failures, w, err := s.h.deps.Observe.Metrics(ctx, actor, r.TenantID, r.ID, nil, "", time.Time{}, time.Time{}, 0)
		if err != nil {
			return nil, "", err
		}
		out := &oas.RunMetrics{Window: oas.RunMetricsWindow{Start: w.Start, End: w.End}, Series: seriesOf(series), Errors: []oas.RunMetricsErrorsItem{}}
		for _, f := range failures {
			out.Errors = append(out.Errors, oas.RunMetricsErrorsItem{Error: oas.NewOptString(f.Error())})
		}
		return out, w.End.Format(time.RFC3339), nil
	default:
		return nil, "", errs.Invalid("unknown topic " + kind)
	}
}

// Events answers run.events/{id} after a cursor (event id) and
// run.logs/{id} after an opaque Graphene-backed cursor: the tail.
func (s *Streams) Events(ctx context.Context, actor auth.Actor, topic, cursor string) (events []any, next string, err error) {
	kind, arg, err := splitTopic(topic)
	if err != nil {
		return nil, "", err
	}
	r, err := s.runOf(ctx, actor, arg)
	if err != nil {
		return nil, "", err
	}
	if kind == "run.logs" {
		q := observe.LogQuery{RunID: r.ID, Cursor: cursor, Direction: "newer", Limit: 200}
		if cursor == "" {
			q.Start = time.Now().UTC().Add(-time.Minute)
		}
		page, _, err := s.h.deps.Observe.Logs(ctx, actor, r.TenantID, q)
		if err != nil {
			return nil, "", err
		}
		out := make([]any, 0, len(page.Lines))
		// Oldest first for a tail.
		for i := len(page.Lines) - 1; i >= 0; i-- {
			line := logLineOf(page.Lines[i])
			out = append(out, &line)
		}
		next = q.Cursor
		if page.Newer != "" {
			next = page.Newer
		}
		return out, next, nil
	}
	after := int64(0)
	if cursor != "" {
		if after, err = strconv.ParseInt(cursor, 10, 64); err != nil {
			return nil, "", errs.Invalid("cursor is not an event id").Because("cursor_is_not_an_event_id")
		}
	}
	list, err := s.h.deps.Runs.Events(ctx, actor, r.TenantID, r.ID, after, 500)
	if err != nil {
		return nil, "", err
	}
	out := make([]any, 0, len(list))
	next = cursor
	for _, e := range list {
		// Pointers: ogen's MarshalJSON has pointer receivers and the
		// optional fields do not survive encoding/json's fallback.
		next = strconv.FormatInt(e.ID, 10)
		if ev, ok := runEventOf(e); ok {
			out = append(out, &ev)
		}
	}
	return out, next, nil
}

// progressVersion versions a stream payload by the native progress sample,
// which is a derived field that does not bump the run's updated_at.
func progressVersion(r run.Run) string {
	if np := r.Summary.NativeProgress; np != nil {
		return np.At.Format("20060102150405.000")
	}
	return ""
}

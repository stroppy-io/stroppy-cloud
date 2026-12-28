package api

import (
	"context"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/settings"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// GetTenantSettings — defaults.
func (h *Handler) GetTenantSettings(ctx context.Context, params oas.GetTenantSettingsParams) (*oas.TenantSettings, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	st, err := h.deps.Settings.Get(ctx, a, t.ID)
	if err != nil {
		return nil, err
	}
	return settingsOf(st), nil
}

// PatchTenantSettings — update defaults.
func (h *Handler) PatchTenantSettings(ctx context.Context, req *oas.TenantSettingsPatch, params oas.PatchTenantSettingsParams) (*oas.TenantSettings, error) {
	a, t, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}
	p := settings.Patch{NotificationEmails: req.NotificationEmails}
	if v, ok := req.RunRetentionDays.Get(); ok {
		p.RunRetentionDays = &v
	}
	if v, ok := req.DefaultRating.Get(); ok {
		if b, ok := v.Tenant.Get(); ok {
			p.RatingTenant = &b
		}
		if b, ok := v.Global.Get(); ok {
			p.RatingGlobal = &b
		}
	}
	if v, ok := req.DefaultKeep.Get(); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, errs.Invalid("default_keep is not a duration").Because("default_keep_is_not_a_duration")
		}
		p.DefaultKeep = &d
	}

	if v, ok := req.Queue.Get(); ok {
		p.Queue = queuePatchOf(&v)
	}
	st, err := h.deps.Settings.Update(ctx, a, t.ID, p)
	if err != nil {
		return nil, err
	}
	return settingsOf(st), nil
}

func settingsOf(st settings.Settings) *oas.TenantSettings {
	emails := st.NotificationEmails
	if emails == nil {
		emails = []string{}
	}
	return &oas.TenantSettings{
		RunRetentionDays:   st.RunRetentionDays,
		DefaultRating:      oas.RatingFlags{Tenant: oas.NewOptBool(st.RatingTenant), Global: oas.NewOptBool(st.RatingGlobal)},
		DefaultKeep:        st.DefaultKeep.String(),
		NotificationEmails: emails,
		Queue:              queueSettingsOf(&st.Queue),
	}
}

func queuePatchOf(req *oas.QueueSettingsPatch) settings.QueuePatch {
	var patch settings.QueuePatch

	if v, ok := req.Paused.Get(); ok {
		patch.Paused = &v
	}

	if v, ok := req.SpareMachines.Get(); ok {
		patch.SpareMachines = new(int(v))
	}

	if v, ok := req.CreatingAtOnce.Get(); ok {
		patch.CreatingAtOnce = new(int(v))
	}

	if v, ok := req.StopAfterFailures.Get(); ok {
		patch.StopAfterFailures = new(int(v))
	}

	if req.AtOnce != nil {
		patch.AtOnce = make([]settings.AtOnce, 0, len(req.AtOnce))
		for _, limit := range req.AtOnce {
			patch.AtOnce = append(patch.AtOnce, settings.AtOnce{System: limit.System, Runs: limit.Runs})
		}
	}

	return patch
}

func queueSettingsOf(queue *settings.Queue) oas.QueueSettings {
	out := oas.QueueSettings{
		Paused: queue.Pause != settings.NotPaused, SpareMachines: oas.QueueSpareMachines(queue.SpareMachines),
		CreatingAtOnce:    oas.QueueCreatingAtOnce(queue.CreatingAtOnce),
		StopAfterFailures: oas.QueueStopAfterFailures(queue.StopAfterFailures),
		AtOnce:            make(oas.QueueAtOnce, 0, len(queue.AtOnce)),
	}

	if queue.Pause != settings.NotPaused {
		out.PauseReason = oas.NewOptQueuePauseReason(oas.QueuePauseReason(queue.Pause))
	}

	for _, limit := range queue.AtOnce {
		out.AtOnce = append(out.AtOnce, oas.QueueAtOnceItem{System: limit.System, Runs: limit.Runs})
	}

	return out
}

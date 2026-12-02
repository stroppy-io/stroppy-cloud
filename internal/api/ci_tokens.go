package api

import (
	"context"
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/token"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// The CI tokens: the shared package scope's key for our CI, minted and
// revoked by the platform admin through the admin door.

// isAdmin reports the platform admin flag of the caller.
func (h *Handler) isAdmin(ctx context.Context) (bool, error) {
	caller, err := actor(ctx)
	if err != nil {
		return false, err
	}

	return h.deps.Admin != nil && h.deps.Admin.IsAdmin(ctx, caller), nil
}

// requireSharedScope is the gate of the shared package area: the
// platform admin or a CI token, whose one right this is.
func (h *Handler) requireSharedScope(ctx context.Context, what string) error {
	caller, err := actor(ctx)
	if err != nil {
		return err
	}

	if token.IsCI(caller) {
		return nil
	}

	return h.requirePlatformAdmin(ctx, what+" (or a CI token)")
}

// AdminListCITokens — the live CI tokens.
func (h *Handler) AdminListCITokens(ctx context.Context) (*oas.AdminListCITokensOK, error) {
	if err := h.requirePlatformAdmin(ctx, "listing CI tokens"); err != nil {
		return nil, err
	}

	list, err := h.deps.Tokens.CIList(ctx, auth.ActorFrom(ctx))
	if err != nil {
		return nil, err
	}

	return &oas.AdminListCITokensOK{Data: ciTokensOf(list)}, nil
}

// AdminCreateCIToken — mint; the secret is shown once.
func (h *Handler) AdminCreateCIToken(ctx context.Context, req *oas.AdminCreateCITokenReq) (*oas.CITokenCreated, error) {
	if err := h.requirePlatformAdmin(ctx, "minting a CI token"); err != nil {
		return nil, err
	}

	var expires *time.Time
	if v, ok := req.ExpiresAt.Get(); ok {
		expires = &v
	}

	created, err := h.deps.Tokens.CreateCI(ctx, auth.ActorFrom(ctx), req.Name, expires)
	if err != nil {
		return nil, err
	}

	return &oas.CITokenCreated{
		ID: created.ID, Name: created.Name, Prefix: created.Prefix,
		Secret: created.Secret, CreatedAt: created.CreatedAt,
	}, nil
}

// AdminRevokeCIToken — stop it.
func (h *Handler) AdminRevokeCIToken(ctx context.Context, params oas.AdminRevokeCITokenParams) error {
	if err := h.requirePlatformAdmin(ctx, "revoking a CI token"); err != nil {
		return err
	}

	return h.deps.Tokens.RevokeCI(ctx, auth.ActorFrom(ctx), params.ID)
}

func (h *Handler) requirePlatformAdmin(ctx context.Context, what string) error {
	admin, err := h.isAdmin(ctx)
	if err != nil {
		return err
	}

	if !admin {
		return errs.Forbidden(what + " requires the platform admin").Because("platform_admin_required")
	}

	return nil
}

func ciTokensOf(list []token.Token) []oas.CIToken {
	out := make([]oas.CIToken, 0, len(list))
	for i := range list {
		item := &list[i]

		wire := oas.CIToken{ID: item.ID, Name: item.Name, Prefix: item.Prefix, CreatedAt: item.CreatedAt}
		if item.ExpiresAt != nil {
			wire.ExpiresAt = oas.NewOptDateTime(*item.ExpiresAt)
		}

		if item.LastUsedAt != nil {
			wire.LastUsedAt = oas.NewOptDateTime(*item.LastUsedAt)
		}

		out = append(out, wire)
	}

	return out
}

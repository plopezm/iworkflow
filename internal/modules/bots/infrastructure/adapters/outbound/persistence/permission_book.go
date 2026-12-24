package persistence

import (
	"context"
	"errors"
	"fmt"

	"iworkflow/internal/core/guard"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// PermissionBook is the outbound.PermissionBook of the bots. It reads the requests and grants of the store, and records the
// user's decisions and revocations through the guard, so each one is audited before it takes effect.
type PermissionBook struct {
	store *PermissionStore
	guard *guard.Guard
}

var _ outbound.PermissionBook = (*PermissionBook)(nil)

// NewPermissionBook builds the book on the store and the guard that writes to it. It fails when either is nil.
func NewPermissionBook(store *PermissionStore, g *guard.Guard) (*PermissionBook, error) {
	if store == nil || g == nil {
		return nil, errors.New("permission book needs a store and a guard")
	}
	return &PermissionBook{store: store, guard: g}, nil
}

// ListOpenRequests implements outbound.PermissionBook.
func (b *PermissionBook) ListOpenRequests(ctx context.Context, limit int) ([]outbound.PermissionRequest, error) {
	requests, err := b.store.ListOpen(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list open requests: %w", err)
	}
	return requestsOut(requests), nil
}

// ListDecidedRequests implements outbound.PermissionBook.
func (b *PermissionBook) ListDecidedRequests(ctx context.Context, limit int) ([]outbound.PermissionRequest, error) {
	requests, err := b.store.ListDecided(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list decided requests: %w", err)
	}
	return requestsOut(requests), nil
}

// ListGrants implements outbound.PermissionBook.
func (b *PermissionBook) ListGrants(ctx context.Context, limit int) ([]outbound.PermissionGrant, error) {
	grants, err := b.store.ListGrants(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	out := make([]outbound.PermissionGrant, 0, len(grants))
	for _, grant := range grants {
		out = append(out, outbound.PermissionGrant{
			ID: grant.ID, Actor: grant.Actor, Action: string(grant.Action), Target: grant.Target,
			Once: grant.Once, DecidedBy: grant.DecidedBy, CreatedAt: grant.CreatedAt,
		})
	}
	return out, nil
}

// Decide implements outbound.PermissionBook. The guard audits the decision before it is stored.
func (b *PermissionBook) Decide(ctx context.Context, requestID string, decision outbound.PermissionDecision, decidedBy string) error {
	err := b.guard.Resolve(ctx, guard.PendingID(requestID), guard.Decision(decision), decidedBy)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, guard.ErrPendingNotFound):
		return fmt.Errorf("%w: %w", berrors.ErrPermissionNotFound, err)
	case errors.Is(err, guard.ErrAlreadyDecided):
		return fmt.Errorf("%w: %w", berrors.ErrPermissionDecided, err)
	default:
		return fmt.Errorf("decide permission request: %w", err)
	}
}

// Revoke implements outbound.PermissionBook. The guard audits the revocation before the grant is removed.
func (b *PermissionBook) Revoke(ctx context.Context, grantID string, decidedBy string) error {
	err := b.guard.Revoke(ctx, grantID, decidedBy)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, guard.ErrGrantNotFound):
		return fmt.Errorf("%w: %w", berrors.ErrGrantNotFound, err)
	default:
		return fmt.Errorf("revoke permission grant: %w", err)
	}
}

func requestsOut(requests []guard.PendingRequest) []outbound.PermissionRequest {
	out := make([]outbound.PermissionRequest, 0, len(requests))
	for _, request := range requests {
		out = append(out, outbound.PermissionRequest{
			ID: string(request.ID), Actor: request.Request.Actor, Action: string(request.Request.Action),
			Target: request.Request.Target, Summary: request.Request.Summary, Detail: request.Request.Detail, Decision: outbound.PermissionDecision(request.Decision),
			DecidedBy: request.DecidedBy, CreatedAt: request.CreatedAt, DecidedAt: request.DecidedAt,
		})
	}
	return out
}

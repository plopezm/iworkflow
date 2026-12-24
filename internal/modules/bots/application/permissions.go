package application

import (
	"context"
	"fmt"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// DecidedByUser is who decides the requests of the screens: the user of the app, who is the only one that reaches them.
const DecidedByUser = "user"

// permissionListLimit bounds the open and the decided lists. The store keeps at most as many decided requests. The open list
// is oldest first, so past this bound the newest open requests wait behind the listed ones until one of them is answered.
const permissionListLimit = 50

// allGrants asks the book for every grant. An allowance that is not listed cannot be revoked, so the grants are never capped.
const allGrants = 0

// PermissionsView is the permissions screen: the open requests, the decided ones and the grants, with the names of the bots.
type PermissionsView struct {
	Open     []outbound.PermissionRequest
	Decided  []outbound.PermissionRequest
	Grants   []outbound.PermissionGrant
	BotNames map[string]string
}

// ListPermissions reads the permissions screen.
type ListPermissions struct {
	book outbound.PermissionBook
	bots outbound.BotRepository
}

// NewListPermissions builds the use case.
func NewListPermissions(book outbound.PermissionBook, bots outbound.BotRepository) *ListPermissions {
	return &ListPermissions{book: book, bots: bots}
}

// Execute returns the screen. A failure to read any part fails the whole screen, so no part is shown as if it were complete.
func (u *ListPermissions) Execute(ctx context.Context) (PermissionsView, error) {
	open, err := u.book.ListOpenRequests(ctx, permissionListLimit)
	if err != nil {
		return PermissionsView{}, fmt.Errorf("list open permission requests: %w", err)
	}
	decided, err := u.book.ListDecidedRequests(ctx, permissionListLimit)
	if err != nil {
		return PermissionsView{}, fmt.Errorf("list decided permission requests: %w", err)
	}
	grants, err := u.book.ListGrants(ctx, allGrants)
	if err != nil {
		return PermissionsView{}, fmt.Errorf("list permission grants: %w", err)
	}
	bots, err := u.bots.ListBots(ctx)
	if err != nil {
		return PermissionsView{}, fmt.Errorf("list bots: %w", err)
	}
	names := make(map[string]string, len(bots))
	for _, bot := range bots {
		names[bot.ID()] = bot.Name()
	}
	return PermissionsView{Open: open, Decided: decided, Grants: grants, BotNames: names}, nil
}

// DecidePermission records the user's answer to an open request.
type DecidePermission struct{ book outbound.PermissionBook }

// NewDecidePermission builds the use case.
func NewDecidePermission(book outbound.PermissionBook) *DecidePermission {
	return &DecidePermission{book: book}
}

// Execute decides the request. Only the three decisions of the screen are accepted, and the decision is the user's.
func (u *DecidePermission) Execute(ctx context.Context, requestID string, decision outbound.PermissionDecision) error {
	switch decision {
	case outbound.DecisionAllowOnce, outbound.DecisionAllowAlways, outbound.DecisionDeny:
	default:
		return fmt.Errorf("%w: %q", berrors.ErrInvalidPermissionDecision, decision)
	}
	if strings.TrimSpace(requestID) == "" {
		return fmt.Errorf("%w: the request id is empty", berrors.ErrInvalidID)
	}
	if err := u.book.Decide(ctx, requestID, decision, DecidedByUser); err != nil {
		return fmt.Errorf("decide permission request: %w", err)
	}
	return nil
}

// RevokePermission removes a grant the user gave.
type RevokePermission struct{ book outbound.PermissionBook }

// NewRevokePermission builds the use case.
func NewRevokePermission(book outbound.PermissionBook) *RevokePermission {
	return &RevokePermission{book: book}
}

// Execute removes the grant.
func (u *RevokePermission) Execute(ctx context.Context, grantID string) error {
	if strings.TrimSpace(grantID) == "" {
		return fmt.Errorf("%w: the grant id is empty", berrors.ErrInvalidID)
	}
	if err := u.book.Revoke(ctx, grantID, DecidedByUser); err != nil {
		return fmt.Errorf("revoke permission grant: %w", err)
	}
	return nil
}

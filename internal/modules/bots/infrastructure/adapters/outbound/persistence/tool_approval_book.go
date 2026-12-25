package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"iworkflow/internal/core/guard"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// ToolApprovalBook is the outbound.ToolApprovals of the bots. It asks the guard whether a tool call may run, so a call the user
// has not allowed becomes a pending request with its summary.
type ToolApprovalBook struct {
	guard *guard.Guard
}

var _ outbound.ToolApprovals = (*ToolApprovalBook)(nil)

// NewToolApprovalBook builds the book on the guard that decides the calls. The store is the one the guard keeps its requests in; the
// book needs it too, so it fails when either is nil.
func NewToolApprovalBook(store *PermissionStore, g *guard.Guard) (*ToolApprovalBook, error) {
	if store == nil || g == nil {
		return nil, errors.New("tool approvals need a store and a guard")
	}
	return &ToolApprovalBook{guard: g}, nil
}

// Authorize implements outbound.ToolApprovals. The call is described by its scope and the digest of its arguments (see
// guard.ToolRequestTarget): only the one-time answer for these exact arguments covers it, and only the always answer for its
// scope covers other arguments.
func (b *ToolApprovalBook) Authorize(ctx context.Context, call outbound.ToolCall) error {
	if strings.TrimSpace(call.BotID) == "" {
		return fmt.Errorf("%w: the bot is empty", berrors.ErrInvalidToolCall)
	}
	if strings.TrimSpace(call.Summary) == "" {
		return fmt.Errorf("%w: the summary is empty", berrors.ErrInvalidToolCall)
	}
	target, err := guard.ToolRequestTarget(call.Scope, call.Arguments)
	if err != nil {
		return fmt.Errorf("%w: %w", berrors.ErrInvalidToolCall, err)
	}
	err = b.guard.Authorize(ctx, guard.Request{Actor: call.BotID, Action: guard.ActionTool, Target: target, Summary: call.Summary, Detail: call.Detail})
	var required *guard.PermissionRequiredError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &required):
		return keepAuditFailure(&berrors.ApprovalPendingError{RequestID: string(required.PendingID)}, err)
	case errors.Is(err, guard.ErrDenied):
		return keepAuditFailure(berrors.ErrApprovalDenied, err)
	case errors.Is(err, guard.ErrInvalidRequest):
		return fmt.Errorf("%w: %w", berrors.ErrInvalidToolCall, err)
	default:
		return fmt.Errorf("authorize tool call: %w", err)
	}
}

// keepAuditFailure returns outcome with the audit failure of err, when there is one: an answer whose record was not written says so,
// so the caller does not take the record for written.
func keepAuditFailure(outcome error, err error) error {
	var audit *guard.AuditError
	if errors.As(err, &audit) {
		return errors.Join(outcome, audit)
	}
	return outcome
}

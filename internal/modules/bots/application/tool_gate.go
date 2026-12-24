package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// approvalTitle is the title of the notice that a tool action waits for the user.
const approvalTitle string = "Approval needed"

// ToolGate runs the actions of the bot tools that write outside the bot's profile only when the user allows them. A call
// that needs an answer is not run: its request is pending and the user is notified once.
type ToolGate struct {
	approvals outbound.ToolApprovals
	notify    *Notify
}

// NewToolGate builds the gate on the permission book of the tool actions and on the notifications.
func NewToolGate(approvals outbound.ToolApprovals, notify *Notify) *ToolGate {
	return &ToolGate{approvals: approvals, notify: notify}
}

// Run runs action when the user allows the call, and returns its result. Otherwise action does not run and Run returns the
// error the model reads: berrors.ErrApprovalPending (with the request id) or berrors.ErrApprovalDenied.
func (g *ToolGate) Run(ctx context.Context, call outbound.ToolCall, action func(ctx context.Context) (string, error)) (string, error) {
	if action == nil {
		return "", fmt.Errorf("%w: no action to run", berrors.ErrInvalidToolCall)
	}
	if err := g.approvals.Authorize(ctx, call); err != nil {
		var pending *berrors.ApprovalPendingError
		if errors.As(err, &pending) {
			return "", g.announce(ctx, call, pending)
		}
		return "", fmt.Errorf("authorize %s: %w", call.Scope, err)
	}
	return action(ctx)
}

// announce tells the user about a new pending request, once, and returns the error the model reads. A notice that cannot be
// saved releases its claim, so the next call tries again, and the error says so: nothing is silently dropped.
func (g *ToolGate) announce(ctx context.Context, call outbound.ToolCall, pending *berrors.ApprovalPendingError) error {
	claimed, err := g.approvals.ClaimNotice(ctx, pending.RequestID)
	if err != nil {
		return errors.Join(pending, fmt.Errorf("mark the notice of request %s: %w", pending.RequestID, err))
	}
	if !claimed {
		return pending
	}
	_, err = g.notify.Execute(ctx, call.BotID, approvalTitle, approvalBody(call.Summary, pending.RequestID))
	if err == nil {
		return pending
	}
	noticeErr := fmt.Errorf("notify the user about request %s: %w", pending.RequestID, err)
	// The claim is released even when the run was cancelled meanwhile: otherwise the request would stay marked as announced.
	if releaseErr := g.approvals.ReleaseNotice(context.WithoutCancel(ctx), pending.RequestID); releaseErr != nil {
		noticeErr = errors.Join(noticeErr, fmt.Errorf("release the notice of request %s: %w", pending.RequestID, releaseErr))
	}
	return errors.Join(pending, noticeErr)
}

// approvalBody is the text of the notice: what waits for the user, and where to decide it. Control characters of the summary
// become spaces, since a notice holds only printable text and line breaks.
func approvalBody(summary string, requestID string) string {
	clean := strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return ' '
		}
		return r
	}, summary)
	return clean + "\n\nRequest " + requestID + " waits for your decision in the Permissions screen. The action does not run until you allow it."
}

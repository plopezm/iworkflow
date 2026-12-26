package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
			return "", g.announce(ctx, call, err, pending)
		}
		return "", fmt.Errorf("authorize %s: %w", call.Scope, err)
	}
	return action(ctx)
}

// announce stores the notice of a pending request and returns the error the model reads: cause, which says the action did not run.
// The notice is stored under an id that depends on the request only, so it is stored once however many calls wait for it, and a
// notice that was not stored is stored by the next call. Nothing is marked before the notice is stored, so a crash never loses it.
// A notice that cannot be stored is reported beside cause.
func (g *ToolGate) announce(ctx context.Context, call outbound.ToolCall, cause error, pending *berrors.ApprovalPendingError) error {
	err := g.notify.Announce(ctx, call.BotID, noticeID(pending.RequestID), approvalTitle, approvalBody(call.Summary, pending.RequestID))
	if err != nil {
		return errors.Join(cause, fmt.Errorf("notify the user about request %s: %w", pending.RequestID, err))
	}
	return cause
}

// noticeID is the id of the notice of a request. It is a digest of the request id, so it is safe as an id and the same for every call
// that waits for the request.
func noticeID(requestID string) string {
	sum := sha256.Sum256([]byte(requestID))
	return "approval-" + hex.EncodeToString(sum[:16])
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

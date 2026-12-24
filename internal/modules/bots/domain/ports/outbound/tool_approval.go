package outbound

import "context"

// ToolCall is one action a bot tool wants to run outside the bot's own profile: a write to an integration, a workspace or a
// task. Scope names what it touches ("integrations:github.create_issue:owner/repo"); Summary is the human-readable text the
// user reads before deciding; Arguments are the JSON arguments exactly as the model sent them.
type ToolCall struct {
	BotID     string
	Scope     string
	Summary   string
	Arguments []byte
	// Detail is the full text of the arguments as the user reads them before deciding; it is not part of the match.
	Detail string
}

// ToolApprovals decides whether a tool call may run now, through the permission book. A call that is not allowed is stored as
// a pending request for the user, so it appears on the permissions screen with its summary.
type ToolApprovals interface {
	// Authorize returns nil when the call may run now: a one-time answer it uses is spent by this call. Otherwise it returns
	// an *ApprovalPendingError carrying the pending request, berrors.ErrApprovalDenied when the user refused the call, or
	// berrors.ErrInvalidToolCall when the call cannot be described.
	Authorize(ctx context.Context, call ToolCall) error
	// ClaimNotice marks the pending request as announced, and reports true only to the one caller that marked it, so each
	// request is announced once however many calls wait for it.
	ClaimNotice(ctx context.Context, requestID string) (bool, error)
	// ReleaseNotice clears the announcement of a request, so the next call announces it again. It is used when the
	// announcement could not be saved.
	ReleaseNotice(ctx context.Context, requestID string) error
}

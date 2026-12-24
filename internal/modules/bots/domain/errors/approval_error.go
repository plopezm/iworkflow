package errors

import (
	"errors"
	"fmt"
)

// Approval errors of the tool actions. The messages are read by the model: a tool action that did not run says so.
// Callers test them with errors.Is.
var (
	// ErrApprovalPending means a tool action needs the user's approval first, so it did not run. The request is pending
	// (see ApprovalPendingError), the user is told about it, and the app does not run the action later.
	ErrApprovalPending = errors.New("the action was not run: the user must allow it first")
	// ErrApprovalDenied means the user refused the tool action, so it did not run and is not asked again.
	ErrApprovalDenied = errors.New("the action was not run: the user refused it; do not retry it")
	// ErrInvalidToolCall means a tool call breaks an invariant: its bot, its scope, its summary or its arguments. Nothing is
	// stored and nothing is asked.
	ErrInvalidToolCall = errors.New("invalid tool call")
)

// ApprovalPendingError reports the pending request of a tool action that did not run. It unwraps to ErrApprovalPending.
type ApprovalPendingError struct {
	RequestID string
}

// Error tells the model that the action did not run, which request is pending, and what to do next.
func (e *ApprovalPendingError) Error() string {
	return fmt.Sprintf("%s; pending request %s; the user has been notified. Continue with other work and repeat this call later, once they have decided; the app does not repeat it for you", ErrApprovalPending.Error(), e.RequestID)
}

// Unwrap returns ErrApprovalPending so errors.Is matches it.
func (e *ApprovalPendingError) Unwrap() error {
	return ErrApprovalPending
}

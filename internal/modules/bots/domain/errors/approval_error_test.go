package errors

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The pending message is also joined with a failed notification, so it must not claim that the user was told.
func TestApprovalPendingErrorDoesNotClaimANotification(t *testing.T) {
	message := (&ApprovalPendingError{RequestID: "r1"}).Error()

	assert.NotContains(t, message, "notified")
	assert.Contains(t, message, "pending request r1")
	assert.Contains(t, message, "Permissions screen")
}

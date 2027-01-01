package cursor

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A queued message is not spent against an exhausted limit: it is dropped and the run settles.
func TestAUsageLimitDropsTheQueuedMessages(t *testing.T) {
	p := newReadyProtocol(t, acpSessionConfig{})
	command(t, p, prompt("uno"))
	command(t, p, models.FollowUpCommand{Message: "dos"})

	events, out := feed(t, p, respondError(4, -1, "You've hit your usage limit"))

	assert.Empty(t, out)
	assert.Contains(t, events, models.RunSettled{})
}

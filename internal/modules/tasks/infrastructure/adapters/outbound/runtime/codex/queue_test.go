package codex

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A message sent while a turn runs waits for it, and the run settles only after the last queued one.
func TestAMessageQueuedDuringATurnKeepsTheRunOpen(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "uno"})
	feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`, `{"method":"turn/started","params":{}}`)
	assert.Empty(t, send(t, p, models.FollowUpCommand{Message: "dos"}))
	assert.Empty(t, send(t, p, models.SteerCommand{Message: "tres"}))

	for _, turn := range []string{"dos", "tres"} {
		events, out := feed(p, `{"method":"turn/completed","params":{"turn":{"status":"completed"}}}`)
		assert.NotContains(t, events, models.RunSettled{})
		require.Len(t, out, 1)
		assert.Contains(t, out[0], turn)
		feed(p, `{"method":"turn/started","params":{}}`)
	}
	events, out := feed(p, `{"method":"turn/completed","params":{"turn":{"status":"completed"}}}`)
	assert.Contains(t, events, models.RunSettled{})
	assert.Empty(t, out)
}

// A queued message is not spent against an exhausted limit: it is dropped, the user is told and the run settles.
func TestAUsageLimitDropsTheQueuedMessages(t *testing.T) {
	p, _ := ready(t, appServerConfig{cwd: "/wt"}, "thr-1")
	send(t, p, models.PromptCommand{Message: "uno"})
	feed(p, `{"id":3,"result":{"turn":{"id":"t1"}}}`, `{"method":"turn/started","params":{}}`)
	send(t, p, models.FollowUpCommand{Message: "dos"})

	events, out := feed(p, `{"method":"turn/completed","params":{"turn":{"status":"failed","error":{"message":"You've hit your usage limit"}}}}`)

	assert.Empty(t, out)
	assert.Contains(t, events, models.RunSettled{})
	assert.Contains(t, events, models.Notice{Level: models.NoticeWarning, Message: "1 mensaje en cola no se envió por el límite de uso: vuelve a enviarlo cuando se renueve."})
}

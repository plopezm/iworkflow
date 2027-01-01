package agy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// agy has no steering: a message sent during a turn waits for it, and the run settles after the last one.
func TestAMessageSentDuringATurnIsQueued(t *testing.T) {
	p := newReadyProtocol(t, acpSessionConfig{})
	_, _, err := p.Encode(models.PromptCommand{Message: "uno"}, "r")
	require.NoError(t, err)
	first := sent(t, p)[0]
	_, _, err = p.Encode(models.SteerCommand{Message: "dos"}, "r")
	require.NoError(t, err)
	assert.Empty(t, sent(t, p))

	events, out := feed(t, p, respond(uint64(first["id"].(float64)), map[string]any{"stopReason": "end_turn"}))

	assert.NotContains(t, events, models.RunSettled{})
	require.Len(t, out, 1)
	events, _ = feed(t, p, respond(uint64(out[0]["id"].(float64)), map[string]any{"stopReason": "end_turn"}))
	assert.Contains(t, events, models.RunSettled{})
}

func TestAbortDropsTheQueuedMessages(t *testing.T) {
	p := newReadyProtocol(t, acpSessionConfig{})
	for _, command := range []models.AgentCommand{
		models.PromptCommand{Message: "uno"},
		models.FollowUpCommand{Message: "dos"},
		models.AbortCommand{},
	} {
		_, _, err := p.Encode(command, "r")
		require.NoError(t, err)
	}

	assert.Empty(t, p.queued)
}

func TestAUsageLimitDropsTheQueuedMessages(t *testing.T) {
	p := newReadyProtocol(t, acpSessionConfig{})
	_, _, err := p.Encode(models.PromptCommand{Message: "uno"}, "r")
	require.NoError(t, err)
	first := sent(t, p)[0]
	_, _, err = p.Encode(models.FollowUpCommand{Message: "dos"}, "r")
	require.NoError(t, err)

	events, out := feed(t, p, respondError(uint64(first["id"].(float64)), -1, "You've hit your usage limit"))

	assert.Empty(t, out)
	assert.Contains(t, events, models.RunSettled{})
}

package claude

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/models"
)

// sessionsOf returns the session ids the protocol announced in events, in order.
func sessionsOf(events []models.AgentEvent) []string {
	var ids []string
	for _, event := range events {
		if changed, ok := event.(models.AgentSessionChanged); ok {
			ids = append(ids, changed.SessionRef)
		}
	}
	return ids
}

// The main conversation announces its session when the id first appears and whenever it changes. The records of the
// same session announce nothing, and neither do the records of a subagent.
func TestStreamProtocolAnnouncesTheSessionOfTheMainConversationWhenItChanges(t *testing.T) {
	t.Parallel()
	p := newStreamProtocol()

	initial := decodeLines(t, p, map[string]any{"type": "system", "subtype": "init", "session_id": "s-1"})
	same := decodeLines(t, p, map[string]any{"type": "assistant", "session_id": "s-1", "message": map[string]any{"content": []any{}}})
	subagent := decodeLines(t, p, map[string]any{"type": "assistant", "session_id": "s-sub", "parent_tool_use_id": "t-9", "message": map[string]any{"content": []any{}}})
	changed := decodeLines(t, p, map[string]any{"type": "result", "subtype": "success", "is_error": false, "session_id": "s-2"})

	assert.Equal(t, []string{"s-1"}, sessionsOf(initial))
	assert.Empty(t, sessionsOf(same))
	assert.Empty(t, sessionsOf(subagent))
	assert.Equal(t, []string{"s-2"}, sessionsOf(changed))
}

// A new agent process announces its session even when the id is the one the previous process had.
func TestStreamProtocolAnnouncesTheSessionAgainForANewProcess(t *testing.T) {
	t.Parallel()
	first := decodeLines(t, newStreamProtocol(), map[string]any{"type": "system", "subtype": "init", "session_id": "s-1"})
	second := decodeLines(t, newStreamProtocol(), map[string]any{"type": "system", "subtype": "init", "session_id": "s-1"})

	assert.Equal(t, []string{"s-1"}, sessionsOf(first))
	assert.Equal(t, []string{"s-1"}, sessionsOf(second))
}

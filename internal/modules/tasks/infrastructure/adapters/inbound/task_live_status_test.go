package inbound

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/domain/models"
)

// The status endpoint answers the badge of the task as stored now: the server is the truth the refresh asks for.
func TestTaskStatusAnswersTheStoredStatusOfATerminalTask(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, models.AgentViewModeTerminal, models.StatusIdle, "sess-9")

	recorder := serveTabs(t, h, i18n.En, "/tasks/"+task.ID.String()+"/status?scope=s1")

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, "Waiting", "the idle task shows its waiting badge")
	assert.NotContains(t, body, "Starting")
}

// The actions endpoint answers the actions of the task as stored now: an idle task offers its finish and a new session.
func TestTaskActionsAnswerTheActionsOfAnIdleTerminalTask(t *testing.T) {
	t.Parallel()
	h, task := newAgentAreaHandlers(t, models.AgentViewModeTerminal, models.StatusIdle, "sess-9")

	recorder := serveTabs(t, h, i18n.En, "/tasks/"+task.ID.String()+"/actions?scope=s1")

	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, "Finish and review")
	assert.NotContains(t, body, "New session", "a terminal task has no new session")
	assert.NotContains(t, body, "xterm of", "the terminal is not part of the actions")
}

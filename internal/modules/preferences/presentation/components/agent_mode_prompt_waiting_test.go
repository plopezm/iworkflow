package components_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/preferences/presentation/components"
)

// While the agent is still to be chosen, the slot keeps the placeholder alive and asks for the dialog only when the
// agent prompt announces its choice, so the dialog comes without a reload.
func TestAgentModePromptWaitingListensForTheAgentChosenEvent(t *testing.T) {
	body := renderInLocale(t, i18n.En, components.AgentModePromptWaiting())

	require.Contains(t, body, `id="agent-mode-prompt-slot"`)
	require.Contains(t, body, `hx-get="/preferences/agent-mode/prompt"`)
	require.Contains(t, body, `hx-trigger="agent-chosen from:body"`)
	require.Contains(t, body, `hx-swap="outerHTML"`)
	require.NotContains(t, body, `role="dialog"`, "nothing is shown while the agent is open")
}

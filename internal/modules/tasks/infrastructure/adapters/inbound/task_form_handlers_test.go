package inbound_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// The poll of a pending model list answers the agent options with the loading slot until the list arrives, and the
// options it answers with carry the poll for the same runtime.
func TestAgentOptionsPollAnswersThePendingSlotUntilTheListArrives(t *testing.T) {
	t.Parallel()
	catalog := lazyCatalog{info: outbound.AgentCatalogInfo{
		SelectedRuntime: "pi", ModelsPending: true, SupportsThinking: true, ThinkingLevels: []string{"low"},
	}}

	html := lazyGet(t, lazyTask(t), lazyWorktree{}, catalog, "/board/tasks/agent-options?agent_runtime=pi&scope=abc123")

	assert.Contains(t, html, "Loading models")
	assert.Contains(t, html, `hx-get="/board/tasks/agent-options?agent_runtime=pi&amp;scope=abc123"`)
	assert.Contains(t, html, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, html, `hx-trigger="every 3s [!document.hidden]"`)
}

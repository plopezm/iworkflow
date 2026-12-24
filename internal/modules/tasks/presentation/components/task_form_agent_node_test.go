package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The agent section refreshes when the run-on selector changes, so the runtimes it offers follow the chosen node. The
// refresh is a fragment that refreshes itself on a body event, so it morphs in place and keeps the focus (AGENTS.md 3.5).
func TestAgentSectionRefreshesWhenTheNodeChanges(t *testing.T) {
	t.Parallel()
	agent := state.AgentFormState{Catalog: outbound.AgentCatalogInfo{Runtimes: []string{"claude"}}}

	body := renderRelatedIn(t, i18n.En, components.AgentSection("s1", agent))

	assert.Contains(t, body, `hx-get="/board/tasks/agent-section?scope=s1"`)
	assert.Contains(t, body, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, body, `hx-sync="this:replace"`)
	assert.Contains(t, body, `node_id`, "the trigger watches the run-on selector")
	assert.Contains(t, body, `from:body`)
	assert.Contains(t, body, `hx-include="#board-run-on-s1"`, "the request carries the chosen node")
}

// The create page loads its agent section with the node it has, so a page reloaded with a node offers that node's agents.
func TestCreateAgentSectionLoadsWithTheChosenNode(t *testing.T) {
	t.Parallel()
	agent := state.AgentFormState{}

	body := renderRelatedIn(t, i18n.En, components.AgentSectionLazy("s1", agent, state.CreateAgentSectionPath("s1", agent, "node-ana")))

	assert.Contains(t, body, "node_id=node-ana")
}

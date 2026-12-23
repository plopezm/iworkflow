package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// While the first listing of the agent runs, the model selector is a loading text that polls the agent options of the
// runtime, morphing them in place, and keeps the stored model as a hidden field so a save before the list keeps it.
func TestPendingModelsShowALoadingSlotThatPollsTheOptionsWithAMorphSwap(t *testing.T) {
	agent := state.AgentFormState{
		SelectedRuntime: "pi",
		SelectedModel:   "anthropic/claude-5",
		Catalog:         outbound.AgentCatalogInfo{SelectedRuntime: "pi", ModelsPending: true},
	}

	body := renderRelatedIn(t, i18n.En, components.AgentOptionsFields("s1", agent))

	assert.Contains(t, body, "Loading models…")
	assert.Contains(t, body, `hx-get="/board/tasks/agent-options?agent_runtime=pi&amp;scope=s1"`)
	assert.Contains(t, body, `hx-trigger="every 3s [!document.hidden]"`)
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, body, `hx-sync="this:replace"`)
	assert.Contains(t, body, `hx-disinherit="hx-swap"`)
	assert.Contains(t, body, `hx-target="#task-agent-options-s1"`)
	assert.Contains(t, body, `hx-disabled-elt="unset"`, "polling must not disable the save button of the form")
	assert.Contains(t, body, `<input type="hidden" name="agent_model" value="anthropic/claude-5"`)
	assert.NotContains(t, body, "<select", "no model selector until the list arrives")
}

// Without a pending list the options render as before: the model selector, and no loading slot or poll.
func TestOptionsWithoutPendingModelsKeepTheSelectorAndDoNotPoll(t *testing.T) {
	agent := state.AgentFormState{
		SelectedRuntime: "pi",
		Catalog: outbound.AgentCatalogInfo{
			SelectedRuntime: "pi",
			SupportsModels:  true,
			Models:          []outbound.AgentModelOption{{Provider: "anthropic", Model: "claude-5"}},
		},
	}

	body := renderRelatedIn(t, i18n.En, components.AgentOptionsFields("s1", agent))

	require.Contains(t, body, `name="agent_model"`)
	assert.Equal(t, 1, strings.Count(body, `name="agent_model"`), "only the selector carries the model")
	assert.NotContains(t, body, `type="hidden" name="agent_model"`)
	assert.NotContains(t, body, "Loading models")
	assert.NotContains(t, body, "every 3s")
	assert.NotContains(t, body, "morph:innerHTML")
}

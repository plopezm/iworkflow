package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	agentsettingsapp "iworkflow/internal/modules/agent_settings/application"
	agentsettingserrors "iworkflow/internal/modules/agent_settings/domain/errors"
	agentsettingsmodels "iworkflow/internal/modules/agent_settings/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// Spec no-default-agent S1/S3: the agent is null until the user picks it, and nothing in the app launches a run with
// an agent nobody chose.

// noDefaultSettingsRepository serves the settings the test stores, as the SQLite row would.
type noDefaultSettingsRepository struct {
	settings agentsettingsmodels.AgentSettings
}

func (r *noDefaultSettingsRepository) Get(context.Context) (agentsettingsmodels.AgentSettings, error) {
	return r.settings, nil
}

func (r *noDefaultSettingsRepository) Save(context.Context, agentsettingsmodels.AgentSettings) error {
	return nil
}

// countingModelCatalog records how many times the models of a runtime were asked for.
type countingModelCatalog struct {
	calls int
}

func (c *countingModelCatalog) List(context.Context, agentsettingsmodels.AgentRuntime) ([]agentsettingsmodels.ModelRef, error) {
	c.calls++
	return nil, nil
}

// noProfileCatalog lists no profiles.
type noProfileCatalog struct{}

func (noProfileCatalog) List(context.Context) (agentsettingsmodels.ProfileCatalog, error) {
	return agentsettingsmodels.ProfileCatalog{}, nil
}

// agentCatalogOver builds the catalog bridge of the app over the saved settings and the installed runtimes.
func agentCatalogOver(settings agentsettingsmodels.AgentSettings, installed ...agentsettingsmodels.AgentRuntime) (*agentCatalogBridge, *countingModelCatalog) {
	catalog := &countingModelCatalog{}
	return &agentCatalogBridge{
		getSettings:  agentsettingsapp.NewGetAgentSettings(&noDefaultSettingsRepository{settings: settings}),
		modelCatalog: catalog,
		listProfiles: agentsettingsapp.NewListProfiles(noProfileCatalog{}),
		listRuntimes: listRuntimesWith(installed...),
		resolve:      agentsettingsapp.NewResolveRuntime(listRuntimesWith(installed...)),
	}, catalog
}

func TestNoDefaultAgentResolverRefusesALaunchWithoutAChosenAgent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		resolver func(context.Context, string) (string, error)
	}{
		{name: "agents installed", resolver: resolverWith(agentsettingsmodels.RuntimePi, agentsettingsmodels.RuntimeClaude)},
		{name: "no agent installed", resolver: resolverWith()},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := tc.resolver(context.Background(), "")

			require.Error(t, err, "a launch that asks for no agent must not start one")
			require.ErrorIs(t, err, agentsettingserrors.ErrNoAgentChosen)
			assert.EqualError(t, err, agentsettingserrors.NoAgentChosen().Error())
			assert.Contains(t, err.Error(), "no hay ningún agente elegido")
			assert.Empty(t, got, "no runtime is returned for the launch")
		})
	}
}

func TestNoDefaultAgentCatalogOffersOnlyTheRuntimesWhenNothingIsChosen(t *testing.T) {
	t.Parallel()
	bridge, catalog := agentCatalogOver(
		agentsettingsmodels.AgentSettings{},
		agentsettingsmodels.RuntimePi, agentsettingsmodels.RuntimeClaude,
	)

	info, err := bridge.CatalogForRuntime(context.Background(), "")

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"pi", "claude"}, info.Runtimes, "the installed agents are the choice")
	info.Runtimes = nil
	assert.Equal(t, tasksoutbound.AgentCatalogInfo{}, info, "nothing is preselected, so every other field stays empty")
	assert.Zero(t, catalog.calls, "no model list is read for an agent nobody chose")
}

func TestNoDefaultAgentCatalogOffersNoRuntimeWhenNoneIsInstalled(t *testing.T) {
	t.Parallel()
	bridge, _ := agentCatalogOver(agentsettingsmodels.AgentSettings{})

	info, err := bridge.CatalogForRuntime(context.Background(), "")

	require.NoError(t, err)
	assert.Empty(t, info.Runtimes)
	assert.Empty(t, info.ChosenRuntime)
	assert.Empty(t, info.SelectedRuntime)
}

func TestNoDefaultAgentCatalogKeepsTheChosenAgentAsTheSelection(t *testing.T) {
	t.Parallel()
	pi := agentsettingsmodels.RuntimePi
	bridge, _ := agentCatalogOver(
		agentsettingsmodels.AgentSettings{Runtime: &pi},
		agentsettingsmodels.RuntimePi, agentsettingsmodels.RuntimeClaude,
	)

	info, err := bridge.CatalogForRuntime(context.Background(), "")

	require.NoError(t, err)
	assert.Equal(t, "pi", info.ChosenRuntime)
	assert.Equal(t, "pi", info.SelectedRuntime)
}

func TestNoDefaultAgentCatalogRequestedAgentIsSelectedWithoutBecomingChosen(t *testing.T) {
	t.Parallel()
	bridge, _ := agentCatalogOver(
		agentsettingsmodels.AgentSettings{},
		agentsettingsmodels.RuntimePi, agentsettingsmodels.RuntimeClaude,
	)

	info, err := bridge.CatalogForRuntime(context.Background(), "claude")

	require.NoError(t, err)
	assert.Equal(t, "claude", info.SelectedRuntime, "the agent the form asks for is the one it shows")
	assert.Empty(t, info.ChosenRuntime, "asking for an agent does not save it as the chosen one")
}

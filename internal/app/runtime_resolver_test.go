package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	agentsettingsapp "iworkflow/internal/modules/agent_settings/application"
	agentsettingsmodels "iworkflow/internal/modules/agent_settings/domain/models"
)

func resolverWith(installed ...agentsettingsmodels.AgentRuntime) func(context.Context, string) (string, error) {
	return installedRuntimeResolver(agentsettingsapp.NewResolveRuntime(listRuntimesWith(installed...)))
}

func TestInstalledRuntimeResolverKeepsAnInstalledAgent(t *testing.T) {
	got, err := resolverWith(agentsettingsmodels.RuntimeGentleShell, agentsettingsmodels.RuntimePi)(context.Background(), "pi")

	require.NoError(t, err)
	assert.Equal(t, "pi", got)
}

func TestInstalledRuntimeResolverReplacesAnUninstalledAgentWithTheFirstInstalledOne(t *testing.T) {
	got, err := resolverWith(agentsettingsmodels.RuntimePi)(context.Background(), "gentle-shell")

	require.NoError(t, err)
	assert.Equal(t, "pi", got)
}

func TestInstalledRuntimeResolverLeavesAnUnknownIdentifierToTheRouter(t *testing.T) {
	got, err := resolverWith(agentsettingsmodels.RuntimePi)(context.Background(), "mystery")

	require.NoError(t, err)
	assert.Equal(t, "mystery", got)
}

func TestInstalledRuntimeResolverExplainsWhenNoAgentIsInstalled(t *testing.T) {
	_, err := resolverWith()(context.Background(), "gentle-shell")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "no hay ningún agente instalado")
}

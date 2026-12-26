package app

import (
	"fmt"

	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	codehostingdi "iworkflow/internal/modules/code_hosting/infrastructure/di"
	jiradi "iworkflow/internal/modules/jira/infrastructure/di"
)

// botIntegrations lists the external integrations the bots can act on through the integrations tool. Adding one means adding
// its adapter here and nowhere else: the tool itself does not change. The bots module reaches each feature only through this
// list, never by importing it.
func botIntegrations(codeHosting *codehostingdi.Module, jira *jiradi.Module) ([]botsoutbound.Integration, error) {
	services := codeHostServicesOf(codeHosting)
	gitHub, err := newGitHubIntegration(services)
	if err != nil {
		return nil, fmt.Errorf("github integration: %w", err)
	}
	gitLab, err := newGitLabIntegration(services)
	if err != nil {
		return nil, fmt.Errorf("gitlab integration: %w", err)
	}
	return []botsoutbound.Integration{gitHub, gitLab, newJiraBotIntegration(jira)}, nil
}

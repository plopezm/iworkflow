package app

import (
	codehostmodels "iworkflow/internal/modules/code_hosting/domain/models"

	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
)

// newGitHubIntegration is the GitHub integration of the bots: repositories, issues and pull requests, with the write actions
// that open an issue or a pull request and comment. The composition root registers it in botIntegrations.
func newGitHubIntegration(services codeHostServices) (botsoutbound.Integration, error) {
	return newCodeHostIntegration("github", "GitHub", codehostmodels.GitHub, "pull_request", services)
}

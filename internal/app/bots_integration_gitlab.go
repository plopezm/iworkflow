package app

import (
	codehostmodels "iworkflow/internal/modules/code_hosting/domain/models"

	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
)

// newGitLabIntegration is the GitLab integration of the bots: projects, issues and merge requests, with the write actions
// that open an issue or a merge request and comment. The composition root registers it in botIntegrations.
func newGitLabIntegration(services codeHostServices) (botsoutbound.Integration, error) {
	return newCodeHostIntegration("gitlab", "GitLab", codehostmodels.GitLab, "merge_request", services)
}

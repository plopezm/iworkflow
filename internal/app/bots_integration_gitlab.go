//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and is named by Execute.
package app

import (
	"strings"
	"unicode"

	codeerrors "iworkflow/internal/modules/code_hosting/domain/errors"
	codehostmodels "iworkflow/internal/modules/code_hosting/domain/models"

	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
)

// newGitLabIntegration is the GitLab integration of the bots: projects, issues and merge requests, with the write actions
// that open an issue or a merge request and comment. The composition root registers it in botIntegrations.
func newGitLabIntegration(services codeHostServices) (botsoutbound.Integration, error) {
	return newCodeHostIntegration("gitlab", "GitLab", codehostmodels.GitLab, "merge_request", services)
}

// refuseGitLabQuickActions refuses the text of a write that GitLab would run as quick actions. GitLab runs a line that starts
// with "/" (after blanks), such as /merge or /close, in a note or in a description, so the bot never sends one. Titles are
// not run by GitLab and are left as they are.
func refuseGitLabQuickActions(verb string, args codeHostArgs) error {
	var text string
	switch verb {
	case "comment":
		text = args.Body
	case "create_issue", "create_change":
		text = args.Description
	default:
		return nil
	}
	lineBreak := func(r rune) bool { return r == '\n' || r == '\r' }
	for _, line := range strings.FieldsFunc(text, lineBreak) {
		if strings.HasPrefix(strings.TrimLeftFunc(line, unicode.IsSpace), "/") {
			return codeerrors.InvalidInput("GitLab would run a line that starts with / as a quick action (such as /merge or /close): remove the slash or reword the line")
		}
	}
	return nil
}

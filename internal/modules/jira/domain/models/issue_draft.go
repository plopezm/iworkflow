//nolint:wrapcheck // Domain errors are returned unwrapped: their text is shown to the user.
package models

import (
	"regexp"
	"strings"
	"unicode/utf8"

	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
)

// Limits of a new issue, following what Jira Server accepts for these fields.
const (
	maxDraftSummaryRunes     int = 255
	maxDraftIssueTypeRunes   int = 60
	maxDraftDescriptionRunes int = 20000
)

// projectKeyPattern is a Jira project key: a letter, then letters, digits or underscores.
var projectKeyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,31}$`)

// IssueDraft is an issue to create in Jira. Its project key is upper-case, and every field is trimmed and checked before
// it can reach the server.
type IssueDraft struct {
	projectKey  string
	issueType   string
	summary     string
	description string
}

// NewIssueDraft validates the fields of a new issue. The project key is upper-cased; the summary and the issue type are
// trimmed; the description is kept as written.
func NewIssueDraft(projectKey string, issueType string, summary string, description string) (IssueDraft, error) {
	key := strings.ToUpper(strings.TrimSpace(projectKey))
	if !projectKeyPattern.MatchString(key) {
		return IssueDraft{}, jiraerrors.InvalidInput("la clave del proyecto debe tener letras, cifras o _ y empezar por una letra")
	}
	trimmedType := strings.TrimSpace(issueType)
	if trimmedType == "" || utf8.RuneCountInString(trimmedType) > maxDraftIssueTypeRunes {
		return IssueDraft{}, jiraerrors.InvalidInput("el tipo de incidencia es obligatorio y no puede superar 60 caracteres")
	}
	trimmedSummary := strings.TrimSpace(summary)
	if trimmedSummary == "" || utf8.RuneCountInString(trimmedSummary) > maxDraftSummaryRunes {
		return IssueDraft{}, jiraerrors.InvalidInput("el resumen es obligatorio y no puede superar 255 caracteres")
	}
	if utf8.RuneCountInString(description) > maxDraftDescriptionRunes {
		return IssueDraft{}, jiraerrors.InvalidInput("la descripción no puede superar 20000 caracteres")
	}
	return IssueDraft{projectKey: key, issueType: trimmedType, summary: trimmedSummary, description: description}, nil
}

// ProjectKey is the upper-case key of the project the issue is created in.
func (d IssueDraft) ProjectKey() string { return d.projectKey }

// IssueType is the name of the issue type, for example "Task".
func (d IssueDraft) IssueType() string { return d.issueType }

// Summary is the title of the issue.
func (d IssueDraft) Summary() string { return d.summary }

// Description is the body of the issue; it may be empty.
func (d IssueDraft) Description() string { return d.description }
